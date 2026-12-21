import {expect, type APIRequestContext, type Page, type WebSocketRoute} from "@playwright/test";
import {test} from "./fixtures";
import {identity} from "./identity";
import {execFileSync} from "node:child_process";
import {writeFileSync} from "node:fs";
import {resolve} from "node:path";
import type {AMANState} from "../../src/api/aman";

const backend = "http://127.0.0.1:4180";
const epoch = "2026-11-26T18:00:00.000Z";
interface NativeMessage {generated_at: string; values: Array<{callsign: string; data_status: string; gain_loss_seconds?: number}>}
const hasNativeGuidance = (event: NativeMessage, callsign: string) => event.values?.some(value => value.callsign === callsign && value.data_status === "fresh" && value.gain_loss_seconds !== undefined);


async function nativeFrame(request: APIRequestContext, accepts: (event: NativeMessage) => boolean) {
  let selected = "";
  await expect.poll(async () => {
    const capture: {events: NativeMessage[]; frames: string[]} = await (await request.get(`${backend}/e2e/euroscope`)).json();
    const index = capture.events.findLastIndex(accepts);
    selected = capture.frames[index] ?? "";
    return selected !== "";
  }).toBe(true);
  return selected;
}

// A source transition can produce several real reconciliation commits. Wait
// until those commits are visible on both sides before testing a new command.
async function settledRevision(request: APIRequestContext, received: () => number | undefined) {
  let last = -1;
  let stable = 0;
  await expect.poll(async () => {
    const persisted = await (await request.get(`${backend}/e2e/persisted`)).json();
    stable = persisted.Revision === last ? stable + 1 : 0;
    last = persisted.Revision;
    return stable >= 3 && received() === last;
  }).toBe(true);
}

async function openAMAN(page: Page) {
  await page.goto("/app");
  const choose = page.getByRole("button", {name: "AMAN", exact: true});
  const workspace = page.getByRole("main", {name: "Arrival management workspace"});
  await expect(choose.or(workspace).first()).toBeVisible();
  if (await choose.isVisible()) await choose.click();
  await expect(page.getByRole("region", {name: "TMT traffic prediction", exact: true})).toBeVisible();
}

function target(page: Page, callsign: string) {
  return page.getByRole("button", {name: new RegExp(`^Select ${callsign};`)}).first();
}

async function rejectedCommand(page: Page, token: string, revision: number) {
  return page.evaluate(async ({token, revision}) => {
    const response = await fetch("http://127.0.0.1:4180/api/plugin-memberships", {headers: {Authorization: `Bearer ${token}`}});
    const discovery = await response.json();
    const members = discovery.transports.flatMap((t: {memberships: Array<Record<string, unknown>>}) => t.memberships);
    if (members.length !== 1) throw new Error("mutation probe requires exactly one own membership");
    const m = members[0];
    const board = {session_id:m.session_id, airport:m.airport, environment:m.environment, instance_id:m.instance_id, membership_id:m.membership_id, transport_generation:m.transport_generation, generation:m.generation, definition_revision:m.definition_revision, subscription_id:crypto.randomUUID()};
    return new Promise<{code: string}>((resolve, reject) => {
    const socket = new WebSocket("ws://127.0.0.1:4180/frontEndEvents");
    const deadline = setTimeout(() => {socket.close(); reject(new Error("no command rejection from backend"));}, 10_000);
    let sent = false;
    socket.onopen = () => socket.send(JSON.stringify({type: "token", token, version: "e2e", board}));
    socket.onerror = () => reject(new Error("command socket failed"));
    socket.onmessage = ({data}) => {
      const event = JSON.parse(data);
      if (event.type === "aman.state" && !sent) {
        sent = true;
        socket.send(JSON.stringify({type: "aman.set_holding_eat_writeback", version: 1, board, data: {command_id: crypto.randomUUID(), expected_revision: revision, enabled: true}}));
      }
      if (event.type === "aman.command_rejected") {clearTimeout(deadline); socket.close(); resolve(event.data);}
    };
  });
  }, {token, revision});
}

test("running AMAN preserves healthy targets, diagnoses degradation and persists authorized commands", async ({page, request, session}, testInfo) => {
  const frames: unknown[] = [];
  let state: AMANState | undefined;
  let healthyNative = "";
  let unreliableNative = "";
  page.on("websocket", socket => socket.on("framereceived", ({payload}) => {
    if (typeof payload !== "string") return;
    const event = JSON.parse(payload);
    frames.push(event);
    if (event.type === "aman.state") state = event.data;
  }));
  try {
    await identity(page, backend);
    await page.clock.setFixedTime(new Date(epoch));
    await test.step("healthy neighbours and real TMT buckets with supported weather fallback", async () => {
      await openAMAN(page);
      for (const callsign of ["SAS101", "SAS202", "CCA877Q"]) await expect(target(page, callsign)).toBeVisible();
      await expect.poll(() => state?.technical_health.ready).toBe(true);
      for (const callsign of ["SAS101", "SAS202"]) expect(state!.flights.find(f => f.callsign === callsign)?.slot).not.toBeNull();
      const traffic = page.getByRole("region", {name: "TMT traffic prediction", exact: true});
      await expect(traffic.getByRole("listitem")).toHaveCount(state!.traffic_prediction!.buckets.length);
      for (const callsign of ["SAS101", "SAS202"]) await expect(traffic.locator(`article[title*="${callsign}"]`).first()).toBeVisible();
      expect(state!.traffic_prediction!.buckets.reduce((count, bucket) => count + bucket.count, 0)).toBe(3);
      for (const bucket of state!.traffic_prediction!.buckets) {
        await expect(traffic.getByRole("listitem", {name: `${bucket.start.slice(11, 16)} to ${bucket.end.slice(11, 16)}: ${bucket.count} arrivals, load factor ${bucket.count * 4}`, exact: true})).toBeVisible();
      }
      await page.getByRole("button", {name: "RWY", exact: true}).click();
      for (const callsign of ["SAS101", "SAS202"]) await expect(page.getByTestId(`operational-marker-${callsign}`)).toBeVisible();
      await page.getByRole("button", {name: "ALL", exact: true}).click();
      await page.getByRole("tab", {name: /^Warnings/}).click();
      await expect(page.getByRole("tabpanel")).toContainText(/weather|wind/i);
      healthyNative = await nativeFrame(request, event => ["SAS101", "SAS202", "CCA877Q"].every(c => hasNativeGuidance(event, c)));
    });
    await test.step("a genuine prediction timeout retains visible healthy aircraft and runway slots", async () => {
      expect((await request.post(`${backend}/e2e/scenario`, {data: {name: "spike"}})).ok()).toBe(true);
      await expect.poll(async () => (await (await request.get(`${backend}/e2e/persisted`)).json()).Flights.find((f: {Callsign: string}) => f.Callsign === "CCA877Q").PredictionFilter?.Pending).toBeTruthy();
      expect((await request.post(`${backend}/e2e/scenario`, {data: {name: "unreliable"}})).ok()).toBe(true);
      await expect.poll(() => state?.warnings?.some(w => w.code === "prediction_unreliable" && w.callsign === "CCA877Q")).toBe(true);
      for (const callsign of ["SAS101", "SAS202"]) {
        await expect(target(page, callsign)).toBeVisible();
        expect(state!.flights.find(f => f.callsign === callsign)?.slot).not.toBeNull();
      }
      await page.getByRole("button", {name: "RWY", exact: true}).click();
      for (const callsign of ["SAS101", "SAS202"]) await expect(page.getByTestId(`operational-marker-${callsign}`)).toBeVisible();
      await page.getByRole("button", {name: "ALL", exact: true}).click();
      await expect(page.getByRole("tabpanel")).toContainText("CCA877Q");
      await expect.poll(() => state?.technical_health.ready).toBe(true);
      await page.getByRole("tab", {name: "Settings", exact: true}).click();
      await expect(page.getByRole("checkbox", {name: "Write holding EAT to EuroScope"})).toBeEnabled();
      unreliableNative = await nativeFrame(request, event => event.values?.some(v => v.callsign === "CCA877Q" && v.data_status === "fresh" && v.gain_loss_seconds === undefined) && ["SAS101", "SAS202"].every(c => hasNativeGuidance(event, c)));
    });
    await test.step("arrival-rate action resequences real slots and persists runway policy", async () => {
      await settledRevision(request, () => state?.revision);
      await page.getByRole("button", {name: /^22L: 40/}).click();
      const dialog = page.getByRole("dialog", {name: "Change rates", exact: true});
      const slider = dialog.getByRole("slider", {name: "Rate 22L", exact: true});
      await slider.focus();
      await slider.press("Home");
      for (let step = 0; step < 15; step += 1) await slider.press("ArrowRight");
      await expect(slider).toHaveValue("30");
      await dialog.getByRole("button", {name: "Set arrival rate", exact: true}).click();
      await expect.poll(() => state?.runway_groups.find(group => group.id === "ARRIVAL-22L")?.active_rate_per_hour).toBe(30);
      const persisted = await (await request.get(`${backend}/e2e/persisted`)).json();
      expect(persisted.RunwayGroups.find((group: {ID: string}) => group.ID === "ARRIVAL-22L").ActiveRatePerHour).toBe(30);
      // The policy commit precedes the asynchronous reconciliation of slots.
      await expect.poll(() => {
        const first = state?.flights.find(flight => flight.callsign === "SAS101")?.slot;
        const second = state?.flights.find(flight => flight.callsign === "SAS202")?.slot;
        return first && second ? Date.parse(second.time) - Date.parse(first.time) : 0;
      }).toBeGreaterThanOrEqual(120_000);
      await expect(page.getByRole("button", {name: /^22L: 30/})).toBeVisible();
    });
    await test.step("EAT setting travels through the server and PostgreSQL replacement", async () => {
      await settledRevision(request, () => state?.revision);
      const setting = page.getByRole("checkbox", {name: "Write holding EAT to EuroScope"});
      await setting.click();
      await expect.poll(() => state?.holding_eat_writeback_enabled).toBe(false);
      await expect.poll(async () => (await (await request.get(`${backend}/e2e/persisted`)).json()).HoldingEATWritebackEnabled).toBe(false);
      await expect(setting).not.toBeChecked();
    });
    await test.step("server rejects stale revisions and observer commands without persisted effects", async () => {
      expect((await rejectedCommand(page, "__TEST_TOKEN__", 0)).code).toBe("revision_conflict");
      expect((await request.post(`${backend}/e2e/observer`)).ok()).toBe(true);
      expect((await rejectedCommand(page, "__TEST_FRONTEND_TOKEN__", state!.revision)).code).toBe("unauthorized");
      // Different CIDs need separate Auth0 caches. Airport tabs for one CID
      // share authentication; this observer is a separately authenticated user.
      const observer = await session("__TEST_FRONTEND_TOKEN__");
      await observer.clock.setFixedTime(new Date(epoch));
      await openAMAN(observer);
      await expect(target(observer, "SAS101")).toBeVisible();
      await observer.getByRole("tab", {name: "Settings", exact: true}).click();
      await expect(observer.getByRole("checkbox", {name: "Write holding EAT to EuroScope"})).toBeDisabled();
      expect((await (await request.get(`${backend}/e2e/persisted`)).json()).HoldingEATWritebackEnabled).toBe(false);
      await observer.close();
    });
    await test.step("real shared-source failure restricts commands while retaining operational views", async () => {
      expect((await request.post(`${backend}/e2e/scenario`, {data: {name: "outage"}})).ok()).toBe(true);
      await expect.poll(() => state?.technical_health.ready).toBe(false);
      for (const callsign of ["SAS101", "SAS202"]) await expect(target(page, callsign)).toBeVisible();
      await expect(page.getByRole("checkbox", {name: "Write holding EAT to EuroScope"})).toBeDisabled();
      await expect(page.getByRole("region", {name: "TMT traffic prediction", exact: true}).locator('article[title*="SAS101"]').first()).toBeVisible();
      expect((await rejectedCommand(page, "__TEST_TOKEN__", state!.revision)).code).toBe("read_only");
      expect((await (await request.get(`${backend}/e2e/persisted`)).json()).HoldingEATWritebackEnabled).toBe(false);
    });
    await test.step("source and aircraft recover through new observations", async () => {
      expect((await request.post(`${backend}/e2e/scenario`, {data: {name: "recovery"}})).ok()).toBe(true);
      await expect.poll(() => state?.technical_health.ready).toBe(true);
      await expect.poll(() => state?.warnings?.some(w => w.code === "prediction_unreliable")).toBe(false);
      for (const callsign of ["SAS101", "SAS202", "CCA877Q"]) await expect(target(page, callsign)).toBeVisible();
      await expect(page.getByRole("checkbox", {name: "Write holding EAT to EuroScope"})).toBeEnabled();
      const recoveredNative = await nativeFrame(request, event => Date.parse(event.generated_at) >= Date.parse(state!.generated_at) && ["SAS101", "SAS202", "CCA877Q"].every(c => hasNativeGuidance(event, c)));
      const paths = [healthyNative, unreliableNative, recoveredNative].map((frame, index) => {
        expect(frame).toBeTruthy();
        const path = testInfo.outputPath(`live-euroscope-${index}.pb`);
        writeFileSync(path, Buffer.from(frame, "base64"));
        return path;
      });
      const decoder = resolve(`e2e-artifacts/native/aman-live-decoder${process.platform === "win32" ? ".exe" : ""}`);
      const output = execFileSync(decoder, paths, {encoding: "utf8"});
      await testInfo.attach("native-decoder", {body: output, contentType: "text/plain"});
    });
    let corruption: "unsupported" | "malformed" | null = null;
    let serverSocket: WebSocketRoute | undefined;
    let browserSocket: WebSocketRoute | undefined;
    let previous: string | undefined;
    let replayOlder = false;
    let replayCount = 0;
    let connections = 0;
    const corruptedDeliveries = {unsupported: 0, malformed: 0};
    await page.routeWebSocket("**/frontEndEvents", route => {
      connections++;
      browserSocket = route;
      const server = route.connectToServer();
      serverSocket = server;
      server.onMessage(message => {
        const event = JSON.parse(String(message));
        if (event.type !== "aman.state") {route.send(message); return;}
        if (corruption === "unsupported") event.data.warnings.push({id: "future-warning", source: "future_source", severity: "warning", code: "new_code", message: "Future warning"});
        if (corruption === "malformed") event.data.warnings = {unexpected: "object"};
        route.send(JSON.stringify(event));
        if (corruption !== null) corruptedDeliveries[corruption]++;
        if (replayOlder && previous) {route.send(previous); replayCount++;}
        if (!replayOlder && corruption === null) previous = String(message);
      });
    });
    await test.step("malformed and unsupported warning metadata retains real operational views", async () => {
      corruption = "unsupported";
      await page.reload();
      const choose = page.getByRole("button", {name: "AMAN", exact: true});
      await expect(choose.or(page.getByRole("main", {name: "Arrival management workspace"})).first()).toBeVisible();
      if (await choose.isVisible()) await choose.click();
      await page.getByRole("tab", {name: /^Warnings/}).click();
      for (const mode of ["unsupported", "malformed"] as const) {
        corruption = mode;
        const before = corruptedDeliveries[mode];
        expect((await request.post(`${backend}/e2e/scenario`, {data: {name: "recovery"}})).ok()).toBe(true);
        await expect.poll(() => corruptedDeliveries[mode]).toBeGreaterThan(before);
        await expect(page.getByRole("tabpanel")).toContainText("Some AMAN warnings are unavailable");
        if (mode === "unsupported") await expect(page.getByRole("tabpanel")).toContainText(/weather|wind/i);
        for (const callsign of ["SAS101", "SAS202"]) await expect(target(page, callsign)).toBeVisible();
        await expect(page.getByRole("region", {name: "TMT traffic prediction", exact: true}).locator('article[title*="SAS101"]').first()).toBeVisible();
      }
      corruption = null;
      expect((await request.post(`${backend}/e2e/scenario`, {data: {name: "recovery"}})).ok()).toBe(true);
      await expect(page.getByRole("tabpanel")).not.toContainText("Some AMAN warnings are unavailable");
    });
    await test.step("older replacements cannot undo confirmed UI commands", async () => {
      await expect.poll(() => previous).toBeTruthy();
      await page.getByRole("tab", {name: "Settings", exact: true}).click();
      const setting = page.getByRole("checkbox", {name: "Write holding EAT to EuroScope"});
      await expect(setting).toBeEnabled();
      await settledRevision(request, () => state?.revision);
      replayOlder = true;
      await setting.click();
      await expect(setting).toBeChecked();
      await expect.poll(() => replayCount).toBeGreaterThanOrEqual(2);
      await expect(setting).toBeChecked();
      expect((await (await request.get(`${backend}/e2e/persisted`)).json()).HoldingEATWritebackEnabled).toBe(true);
      replayOlder = false;
    });
    await test.step("real WebSocket reconnect reloads persisted state and restores targets", async () => {
      const before = connections;
      await serverSocket!.close({code: 1012, reason: "E2E reconnect"});
      await browserSocket!.close({code: 1012, reason: "E2E reconnect"});
      await expect.poll(() => connections).toBeGreaterThan(before);
      await expect(target(page, "SAS101")).toBeVisible();
      await expect(target(page, "SAS202")).toBeVisible();
      await page.getByRole("tab", {name: "Settings", exact: true}).click();
      await expect(page.getByRole("checkbox", {name: "Write holding EAT to EuroScope"})).toBeChecked();
    });
  } finally {
    await testInfo.attach("websocket-frames", {body: JSON.stringify(frames, null, 2), contentType: "application/json"});
  }
});

test("fallback prediction and insertion interleave another STAR and survive provider recovery", async ({page, request}) => {
  let state: AMANState | undefined;
  page.on("websocket", socket => socket.on("framereceived", ({payload}) => {
    if (typeof payload !== "string") return;
    const event = JSON.parse(payload);
    if (event.type === "aman.state") state = event.data;
  }));
  await identity(page, backend);
  expect((await request.post(`${backend}/e2e/scenario`, {data: {name: "provider-error"}})).ok()).toBe(true);
  await openAMAN(page);
  await page.getByRole("button", {name: "RWY", exact: true}).click();
  await expect.poll(() => ["SAS202", "CCA877Q"].every(callsign => state?.flights.some(flight => flight.callsign === callsign && flight.basic_estimate && flight.data_status === "fresh" && flight.slot))).toBe(true);
  await expect.poll(() => state?.technical_health.ready).toBe(true);
  // With the initial 40/h rate, SAS202's fallback slot is just beyond
  // the default horizon. Extend the visible timeline before selecting it.
  await page.getByRole("scrollbar", {name: "Timeline scroll position"}).press("PageDown");
  const insert = async (callsign: string, after: string) => {
    await settledRevision(request, () => state?.revision);
    await target(page, callsign).click();
    await page.getByRole("button", {name: "Insert behind…", exact: true}).click();
    const dialog = page.getByRole("dialog", {name: `Insert behind · ${callsign}`});
    await dialog.getByLabel("Behind aircraft").selectOption(after);
    await dialog.getByRole("button", {name: `Insert behind ${after}`, exact: true}).click();
    await expect(dialog.getByText("Server confirmed insertion and updated the sequence.")).toBeVisible();
    await dialog.getByRole("button", {name: "Close", exact: true}).click();
  };
  // The controller's relative instruction must leave the independent stream
  // free to use the runway capacity between these two TESPI arrivals.
  await insert("SAS202", "SAS101");
  // Verify timing after automatic reconciliation as well as command acceptance.
  await settledRevision(request, () => state?.revision);
  await expect.poll(() => state?.flights.filter(flight => flight.slot).sort((a, b) => a.slot!.sequence - b.slot!.sequence).map(flight => flight.callsign)).toEqual(["SAS101", "CCA877Q", "SAS202"]);
  const inserted = state!.flights.find(flight => flight.callsign === "SAS202")!;
  expect(inserted.feeder_fix_eta).toBeTruthy();
  expect(inserted.approach_release_time).toBeTruthy();
  const persisted = await (await request.get(`${backend}/e2e/persisted`)).json();
  expect(persisted.Flights.find((flight: {Callsign: string}) => flight.Callsign === "SAS202").ManualPosition.AfterCallsign).toBe("SAS101");
  expect((await request.post(`${backend}/e2e/scenario`, {data: {name: "provider-recovery"}})).ok()).toBe(true);
  await expect.poll(() => state?.flights.filter(flight => flight.basic_estimate).length).toBe(0);
  expect(state!.flights.find(flight => flight.callsign === "SAS202")!.slot!.sequence).toBeGreaterThan(state!.flights.find(flight => flight.callsign === "SAS101")!.slot!.sequence);
});

test("aircraft lookup and feeder ETA edits across clients", async ({page, request, session}, testInfo) => {
  let state: AMANState | undefined;
  page.on("websocket", socket => socket.on("framereceived", ({payload}) => {
    if (typeof payload !== "string") return;
    const event = JSON.parse(payload);
    if (event.type === "aman.state") state = event.data;
  }));
  await identity(page, backend);
  await openAMAN(page);
  await expect.poll(() => state?.technical_health.ready).toBe(true);
  await page.keyboard.press("/");
  const browser = page.getByRole("dialog", {name: "Aircraft browser"});
  const search = browser.getByRole("searchbox");
  await expect(search).toBeFocused();
  await search.fill("sas202");
  await search.press("Enter");
  await expect(browser.getByRole("button", {name:/SAS202/, pressed:true})).toBeVisible();
  await expect(browser.getByText(/Loading flight detail/)).toHaveCount(0);
  await expect(browser.getByRole("alert")).toHaveCount(0);
  await expect(browser.getByText("ROSBI", {exact:true})).toBeVisible();
  await expect(browser).not.toContainText("PRIMARY-LOW");
  await testInfo.attach("aircraft-browser", {body: await browser.screenshot(), contentType:"image/png"});
  await browser.getByRole("button", {name:"Diagnostics"}).click();
  await expect(browser.getByText("Operational TETA")).toBeVisible();
  await browser.getByRole("button", {name:"Sequence", exact:true}).click();
  await browser.getByRole("button", {name:"Insert behind…"}).click();
  const insertion = page.getByRole("dialog", {name:"Insert behind · SAS202"});
  await expect(insertion.getByLabel("Behind aircraft")).toBeEnabled();
  await insertion.getByRole("button", {name:"Close", exact:true}).click();
  await expect(browser).toBeVisible();
  await browser.getByRole("button", {name:"Edit ETA-FF…"}).click();
  await browser.getByLabel("TNO ETA (UTC)").fill("2026-11-26T18:17:00");
  await settledRevision(request, () => state?.revision);
  await browser.getByRole("button", {name:"Set feeder ETA"}).click();
  await expect(browser.getByText("18:17:00",{exact:true})).toBeVisible();
  await page.keyboard.press("Escape");

  expect((await request.post(backend+"/e2e/observer")).ok()).toBe(true);
  const observer = await session("__TEST_FRONTEND_TOKEN__");
  await openAMAN(observer);
  await observer.keyboard.press("/");
  const observerBrowser = observer.getByRole("dialog", {name:"Aircraft browser"});
  await observerBrowser.getByRole("button", {name:/SAS202/}).click();
  await expect(observerBrowser.getByText("18:17:00",{exact:true})).toBeVisible();
  await expect(observerBrowser.getByRole("button", {name:"Edit ETA-FF…"})).toBeDisabled();
  await openAMAN(observer);
  await observer.keyboard.press("/");
  await observerBrowser.getByRole("button", {name:/SAS202/}).click();
  await expect(observerBrowser.getByText("18:17:00",{exact:true})).toBeVisible();
  await page.keyboard.press("/");
  await browser.getByRole("button", {name:/SAS202/}).click();
  await browser.getByRole("button", {name:"Edit ETA-FF…"}).click();
  await settledRevision(request, () => state?.revision);
  await browser.getByRole("button", {name:"Reset to predicted"}).click();
  await expect.poll(() => state?.flights.find(f => f.callsign==="SAS202")?.feeder_fix_eta_source).not.toBe("manual");
  await expect(observerBrowser.getByText("18:17:00", {exact:true})).toHaveCount(0);
});

test("reviewed runway GAP across clients and reconnect", async ({page, request, session}, testInfo) => {
  let state: AMANState | undefined;
  page.on("websocket", socket => socket.on("framereceived", ({payload}) => {
    if (typeof payload !== "string") return;
    const event = JSON.parse(payload);
    if (event.type === "aman.state") state = event.data;
  }));
  await identity(page, backend);
  await openAMAN(page);
  await expect.poll(() => state?.technical_health.ready).toBe(true);
  const manage = async (client: Page) => {
    await client.getByRole("tab", {name:"Settings"}).click();
    await client.getByRole("button", {name:"Runway management"}).click();
    return client.getByRole("dialog", {name:"Runway management"});
  };
  expect((await request.post(backend+"/e2e/observer")).ok()).toBe(true);
  const observer = await session("__TEST_FRONTEND_TOKEN__");
  await openAMAN(observer);
  const readOnly = await manage(observer);
  const dialog = await manage(page);
  await dialog.getByLabel("Start (UTC)").fill("2026-11-26T19:00");
  await dialog.getByLabel("End (UTC)").fill("2026-11-26T19:04");
  await dialog.getByLabel("Operational reason").fill("Departure spacing");
  await settledRevision(request, () => state?.revision);
  await testInfo.attach("runway-management", {body: await dialog.screenshot(), contentType:"image/png"});
  await dialog.getByRole("button", {name:"Review GAP"}).click();
  await dialog.getByRole("button", {name:"Insert GAP", exact:true}).click();
  const remove = {name:"Remove GAP Departure spacing"};
  await expect(dialog.getByRole("button", remove)).toBeEnabled();
  await expect(readOnly.getByRole("button", remove)).toBeDisabled();
  await openAMAN(observer);
  await expect((await manage(observer)).getByRole("button", remove)).toBeDisabled();
  await settledRevision(request, () => state?.revision);
  await dialog.getByRole("button", remove).click();
  await dialog.getByRole("button", {name:"Confirm removal"}).click();
  await expect(readOnly.getByRole("button", remove)).toHaveCount(0);
});

function watchSequence(client: Page, history?: AMANState[]) {
  let state: AMANState | undefined;
  client.on("websocket", socket => socket.on("framereceived", ({payload}) => {
    if (typeof payload !== "string") return;
    const event = JSON.parse(payload);
    if (event.type === "aman.state") {
      state = event.data;
      history?.push(event.data);
    }
  }));
  return () => state;
}

const sequence = (state?: AMANState) => state?.flights.filter(f => f.slot).sort((a, b) => a.slot!.sequence - b.slot!.sequence)
  .map(f => ({callsign: f.callsign, time: f.slot!.time, release: f.approach_release_time}));

test("one-slot gap moves the arrival and reaches a second controller on reconnect and removal", async ({page, request, session}, testInfo) => {
  const current = watchSequence(page);
  await identity(page, backend);
  await page.clock.setFixedTime(new Date(epoch));
  await openAMAN(page);
  expect((await request.post(`${backend}/e2e/observer`)).ok()).toBe(true);
  const observer = await session("__TEST_FRONTEND_TOKEN__");
  const observed = watchSequence(observer);
  await observer.clock.setFixedTime(new Date(epoch));
  await openAMAN(observer);
  await page.getByRole("button", {name: "RWY", exact: true}).click();
  await expect(target(page, "SAS101")).toBeVisible();
  await settledRevision(request, () => current()?.revision);
  const before = sequence(current())!;
  const anchor = before.find(f => f.callsign === "SAS101")!;
  await expect.poll(() => sequence(observed())).toEqual(before);
  await target(page, "SAS101").click();
  await page.getByRole("button", {name: "Insert Gap"}).click();
  const dialog = page.getByRole("dialog", {name: "Insert GAP SAS101"});
  await dialog.getByLabel("GAP minutes").fill("1");
  await expect(dialog).toContainText("No landing in this interval");
  await dialog.screenshot({path: testInfo.outputPath("gap-empty.png")});
  await dialog.getByRole("button", {name: "One slot"}).click();
  await expect(dialog).toContainText("Moves later · SAS101");
  await dialog.screenshot({path: testInfo.outputPath("gap-preview.png")});
  await dialog.getByRole("button", {name: "Insert gap"}).click();
  await expect(dialog).toContainText("Gap confirmed");
  await settledRevision(request, () => current()?.revision);
  const gap = current()!.runway_groups.flatMap(group => group.gaps ?? []).find(item => item.start === anchor.time)!;
  const after = sequence(current())!;
  expect(after.map(f => f.callsign)).toEqual(before.map(f => f.callsign));
  const landing = after.find(f => f.callsign === "SAS101")!.time;
  expect(Date.parse(landing)).toBeGreaterThanOrEqual(Date.parse(gap.end));
  await expect(dialog).toContainText(`SAS101 landing · ${landing.slice(11, 19)} UTC`);
  await testInfo.attach("gap-sequence", {body: JSON.stringify({before, gap, after}, null, 2), contentType: "application/json"});
  await dialog.screenshot({path: testInfo.outputPath("gap-confirmed.png")});
  await dialog.getByRole("button", {name: "Close"}).click();
  const marker = (client: Page) => client.getByRole("button", {name: /GAP ARRIVAL-22L: 1 slot at SAS101/}).first();
  await expect(marker(observer)).toBeVisible();
  await expect.poll(() => sequence(observed())).toEqual(after);
  await openAMAN(observer);
  await expect(marker(observer)).toBeVisible();
  expect(sequence(observed())).toEqual(after);
  await settledRevision(request, () => current()?.revision);
  await marker(page).click();
  await page.getByRole("dialog", {name: "Remove GAP"}).getByRole("button", {name: "YES"}).click();
  await expect(marker(page)).toHaveCount(0);
  await expect(marker(observer)).toHaveCount(0);
  await expect.poll(() => sequence(observed())).toEqual(sequence(current()));
});

test("WTC spacing reaches observers and survives reconnect", async ({page, request, session}, testInfo) => {
  const current = watchSequence(page);
  await identity(page, backend);
  await openAMAN(page);
  await expect.poll(() => current()?.technical_health.ready).toBe(true);
  expect((await request.post(backend + "/e2e/observer")).ok()).toBe(true);
  const observer = await session("__TEST_FRONTEND_TOKEN__");
  const observed = watchSequence(observer);
  const matrix = async (client: Page) => {
    await client.getByRole("tab", {name: "Settings"}).click();
    await client.getByRole("button", {name: "WTC spacing"}).click();
    return client.getByRole("dialog", {name: "WTC spacing"});
  };
  await openAMAN(observer);
  const viewer = await matrix(observer);
  const editor = await matrix(page);
  const pair = "M leading M (seconds)";
  await expect(viewer.getByLabel(pair)).toBeDisabled();
  await expect(editor.getByLabel(pair)).toHaveValue("0");
  await editor.getByLabel(pair).fill("240");
  await settledRevision(request, () => current()?.revision);
  const before = sequence(current());
  await testInfo.attach("WTC edit", {body: await editor.screenshot(), contentType: "image/png"});
  await editor.getByRole("button", {name: "Apply spacing"}).click();
  await expect(viewer.getByLabel(pair)).toHaveValue("240");
  // The editor already displays the draft. Wait for its own server frame
  // before reading slots, even when the observer receives the update first.
  await expect.poll(() => current()?.wake_spacing?.seconds[1][1]).toBe(240);
  await expect(editor.getByLabel(pair)).toHaveValue("240");
  const after = sequence(current())!;
  expect(after).toHaveLength(3);
  for (let i = 1; i < after.length; i++) {
    expect(Date.parse(after[i].time) - Date.parse(after[i - 1].time)).toBeGreaterThanOrEqual(240_000);
  }
  expect(after).not.toEqual(before);
  await expect.poll(() => sequence(observed())).toEqual(after);
  await openAMAN(observer);
  const restored = await matrix(observer);
  await expect(restored.getByLabel(pair)).toHaveValue("240");
  await expect.poll(() => sequence(observed())).toEqual(after);
  await testInfo.attach("WTC read-only", {body: await restored.screenshot(), contentType: "image/png"});
  await editor.getByRole("button", {name: "Restore defaults"}).click();
  await settledRevision(request, () => current()?.revision);
  await editor.getByRole("button", {name: "Apply spacing"}).click();
  await expect(restored.getByLabel(pair)).toHaveValue("0");
  await expect.poll(() => current()?.wake_spacing?.seconds[1][1]).toBe(0);
  await expect.poll(() => sequence(current())).toEqual(before);
  await expect.poll(() => sequence(observed())).toEqual(before);
});

for (const batch of [false, true]) {
test(`timeline ${batch ? "move draft" : "move"} stays private until publish and survives reconnect`, async ({page, request, session}, testInfo) => {
  const current = watchSequence(page);
  const commands: unknown[] = [];
  page.on("websocket", socket => socket.on("framesent", ({payload}) => {
    if (typeof payload === "string" && payload.includes("aman.move_flight")) commands.push(JSON.parse(payload));
  }));
  await identity(page, backend);
  await page.clock.setFixedTime(new Date(epoch));
  await openAMAN(page);
  expect((await request.post(`${backend}/e2e/observer`)).ok()).toBe(true);
  const observer = await session("__TEST_FRONTEND_TOKEN__");
  const history: AMANState[] = [];
  const observed = watchSequence(observer, history);
  await observer.clock.setFixedTime(new Date(epoch));
  await openAMAN(observer);
  await settledRevision(request, () => current()?.revision);
  const order = (state?: AMANState) => state?.flights.filter(f => f.slot).sort((a, b) => a.slot!.sequence - b.slot!.sequence).map(f => f.callsign);
  const before = order(current())!;
  const [first, second, ...rest] = before;
  await expect.poll(() => order(observed())).toEqual(before);
  await expect(target(observer, first)).not.toHaveAttribute("draggable", "true");
  const preview = page.getByRole("dialog", {name: /Sequence preview/});
  const drag = () => target(page, first).dragTo(target(page, second));
  const edit = async () => {
    const row = (id: string) => preview.locator(`[data-draft-aircraft="${id}"]`);
    await row(rest[0]).dragTo(row(first));
    await expect(preview).toContainText(`2 moves · ${rest[0]} before ${first}`);
  };
  await drag();
  await expect(preview).toContainText(`${first} after ${second}`);
  if (batch) await edit();
  await preview.screenshot({path: testInfo.outputPath("move.png")});
  await preview.getByRole("button", {name: "Cancel"}).click();
  await expect(target(page, first)).toBeFocused();
  await page.keyboard.press("Alt+ArrowUp");
  await expect(preview).toContainText(`${first} after ${second}`);
  await page.keyboard.press("Escape");
  await expect(target(page, first)).toBeFocused();
  await drag();
  if (batch) {
    await edit();
    await preview.getByRole("button", {name: "Undo"}).click();
    await expect(preview).toContainText(`1 move · ${first} after ${second}`);
    await preview.getByRole("button", {name: `Move ${rest[0]} earlier`}).click();
    await expect(preview).toContainText("2 moves");
  }
  expect(commands).toHaveLength(0);
  expect(order(observed())).toEqual(before);
  await preview.getByRole("button", {name: "Publish"}).click();
  await expect(preview).toContainText("Live sequence matches");
  expect(commands).toHaveLength(1);
  const after = batch ? [second, rest[0], first, ...rest.slice(1)] : [second, first, ...rest];
  if (batch) expect(commands[0]).toMatchObject({data: {callsign: first, after_callsign: second, additional_moves: [{callsign: rest[0], before_callsign: first}]}});
  await settledRevision(request, () => current()?.revision);
  expect(order(current())).toEqual(after);
  await expect.poll(() => order(observed())).toEqual(after);
  if (batch) expect(history.map(order)).not.toContainEqual([second, first, ...rest]);
  const reconnected = watchSequence(observer);
  await openAMAN(observer);
  await expect.poll(() => order(reconnected())).toEqual(after);
});
}
