import {expect, type APIRequestContext, type Page} from "@playwright/test";
import {chooseAirport, test} from "./fixtures";
import {identity} from "./identity";

const backend = "http://127.0.0.1:4184";
type Row = {ID: number; Version: number; Callsign: string; State: string; Bay: string; Sequence: number; FlightPlanEET: string; Route?: string; CdmData: {tobt?: string}; BoardState: {local?: boolean; annotations: {notes: string; cld?: boolean; cleared_point?: string}; removed_at?: string}};
const strip = (page: Page, callsign = "RADIS1") => page.getByTestId(`radis-strip-${callsign}`);
async function rows(request: APIRequestContext, airport = "EKBI", environment = "LIVE"): Promise<Row[]> {
  const response = await request.get(`${backend}/e2e/persisted?airport=${airport}&environment=${environment}`);
  expect(response.ok()).toBe(true); return response.json();
}
async function open(page: Page, airport: string, environment = "LIVE") {
  await chooseAirport(page, airport, environment);
  await expect(strip(page)).toBeVisible();
}
async function note(page: Page, value: string) {
  await page.getByRole("button", {name: "Notes RADIS1", exact: true}).click();
  await page.getByRole("textbox", {name: "RADIS notes", exact: true}).fill(value);
  await page.getByRole("button", {name: "OK", exact: true}).click();
}
async function fpl(page: Page) {await page.getByRole("button", {name: "Flight plan RADIS1", exact: true}).click();}

test("RADIS production sessions converge through database, own-plugin commands and airport services", async ({session, request}, info) => {
  test.setTimeout(210_000);
  const a = await session("__TEST_TOKEN__"), b = await session("__TEST_FRONTEND_TOKEN__"), other = await session("__TEST_TOKEN__");
  await Promise.all([open(a, "EKBI"), open(b, "EKBI"), open(other, "EKYT")]);
  const original = (await rows(request)).find(s => s.Callsign === "RADIS1")!;
  expect(original.FlightPlanEET).toBe("0130");
  await expect(strip(a).getByText("0130", {exact: true})).toBeVisible();
  await test.step("shared annotations and actual own-plugin altitude echo stay airport-scoped", async () => {
    await note(b, "PRODUCTION SHARED NOTE");
    await expect(a.getByRole("button", {name: "Notes RADIS1", exact: true})).toHaveText("PRODUCTION SHARED NOTE");
    await expect(other.getByRole("button", {name: "Notes RADIS1", exact: true})).toHaveText("");
    // On the ground in a passive bay the strip's ALT box opens the flight plan, so set
    // the cleared altitude from the ATC clearance window instead.
    await b.getByRole("button", {name: "ATC clearance RADIS1", exact: true}).click();
    const clearance = b.getByRole("dialog", {name: /ATC clearance/});
    await clearance.locator(".radis-fpl-field", {has: b.getByText("ALT", {exact: true})}).getByRole("button").click();
    await b.getByRole("textbox", {name: "ALT", exact: true}).fill("3400");
    await b.getByRole("button", {name: "OK", exact: true}).click();
    await clearance.getByRole("button", {name: "ESC", exact: true}).click();
    await expect(a.getByRole("button", {name: "ALT FT RADIS1", exact: true})).toContainText("F034");
    await expect(other.getByRole("button", {name: "ALT FT RADIS1", exact: true})).toContainText("A030");
    await expect.poll(async () => (await (await request.get(`${backend}/e2e/commands`)).json()).filter((c: {kind: string; token: string; airport: string}) => c.kind === "EVENT_CLEARED_ALTITUDE")).toEqual([expect.objectContaining({airport: "EKBI", token: "__TEST_FRONTEND_TOKEN__", callsign: "RADIS1"})]);
  });
  await test.step("same-profile tabs and LIVE, exercise and playback boards retain independent identities", async () => {
    const tab = await a.context().newPage(), sweat = await a.context().newPage(), playback = await a.context().newPage();
    for (const page of [tab, sweat, playback]) await identity(page, backend);
    await Promise.all([open(tab,"EKYT"), open(sweat,"EKBI","SWEATBOX_MA08"), open(playback,"EKBI","PLAYBACK_MA08")]);
    await expect(sweat.getByRole("button", {name: "Switch airport session"})).toHaveText("EKBI");
    await expect(playback.getByRole("button", {name: "Switch airport session"})).toHaveText("EKBI");
    const contexts = await Promise.all([rows(request),rows(request,"EKYT"),rows(request,"EKBI","SWEATBOX_MA08"),rows(request,"EKBI","PLAYBACK_MA08")]);
    expect(new Set(contexts.map(list=>list.find(row=>row.Callsign==="RADIS1")!.ID)).size).toBe(4);
    await note(sweat,"EXERCISE ONLY"); await note(playback,"PLAYBACK ONLY"); await note(tab,"SECOND TAB EKYT");
    await expect(a.getByRole("button",{name:"Notes RADIS1",exact:true})).toHaveText("PRODUCTION SHARED NOTE");
    await expect(other.getByRole("button",{name:"Notes RADIS1",exact:true})).toHaveText("SECOND TAB EKYT");
    // The fixture uses different physical connections for these airports.
    await tab.getByRole("button", {name: "Switch airport session"}).click();
    const chooser = tab.getByRole("dialog", {name: "Choose airport session"});
    await expect(chooser.getByRole("button", {name: "EKYT", exact: true})).toBeVisible();
    await expect(chooser.getByRole("button", {name: "EKBI", exact: true})).toHaveCount(0);
    await tab.keyboard.press("Escape");
    await expect(chooser).toBeHidden();
    for (const [page,value] of [[sweat,"EXERCISE ONLY"],[playback,"PLAYBACK ONLY"],[tab,"SECOND TAB EKYT"]] as const) {
      await page.reload(); await expect(page.getByRole("button",{name:"Notes RADIS1",exact:true})).toHaveText(value);
    }
    expect((await rows(request,"EKBI","SWEATBOX_MA08")).find(row=>row.Callsign==="RADIS1")!.BoardState.annotations.notes).toBe("EXERCISE ONLY");
    expect((await rows(request,"EKBI","PLAYBACK_MA08")).find(row=>row.Callsign==="RADIS1")!.BoardState.annotations.notes).toBe("PLAYBACK ONLY");
    await Promise.all([tab.close(),sweat.close(),playback.close()]);
  });
  await test.step("real stand resources are ready while deferred regional services remain disabled", async () => {
    await fpl(b);
    await expect(b.getByRole("textbox", {name: "CDM TOBT"})).toBeHidden();
    await expect(b.getByRole("button", {name: "TEXT PILOT", exact: true})).toBeHidden();
    await b.getByRole("button", {name: "OK", exact: true}).click();
    await strip(b).getByRole("button", {name: /Stand/}).click();
    // EKBI opens the drawn stand assignment dialog; it closes itself once the assignment lands.
    const standDialog = b.getByRole("dialog", {name: "STAND ASSIGNMENT"});
    await expect(standDialog).toBeVisible();
    await expect(standDialog.getByRole("button", {name: "AUTO ASSIGN", exact: true})).toBeEnabled();
    await standDialog.getByRole("button", {name: "35", exact: true}).click();
    await standDialog.getByRole("button", {name: "OK", exact: true}).click();
    await expect(strip(a).locator(".radis-stand")).toContainText("35");
    await expect(standDialog).toBeHidden();
    await expect(strip(other).locator(".radis-stand")).not.toContainText("35");
    await strip(other).getByRole("button", {name: /Stand/}).click();
    // EKYT opens its own drawn dialog too. With automatic assignment enabled AUTO
    // ASSIGN starts selected, so one press sends it and the dialog closes itself.
    const otherStandDialog = other.getByRole("dialog", {name: "STAND ASSIGNMENT"});
    await otherStandDialog.getByRole("button", {name: "AUTO ASSIGN", exact: true}).click();
    await expect(strip(other).locator(".radis-stand strong")).toHaveText(/^[4-8]$/);
    await expect(otherStandDialog).toBeHidden();
  });
  await test.step("NEW and shared FIND use production persistence and the shared connected source", async () => {
    await b.getByRole("button", {name: "New flight plan", exact: true, includeHidden:true}).first().click();
    await b.getByRole("textbox", {name: "C/S", exact: true}).fill("LOCAL7");
    await b.getByRole("button", {name: "OK", exact: true}).click();
    for (const page of [a,b]) await expect(strip(page,"LOCAL7")).toBeVisible();
    await expect(strip(other,"LOCAL7")).toBeHidden();
    expect((await rows(request)).find(s => s.Callsign === "LOCAL7")?.BoardState.local).toBe(true);
    await b.getByRole("button", {name: "Flight list", exact: true}).last().click();
    await expect(b.getByRole("button", {name: /^Add FIND/})).toHaveCount(24);
    await b.getByRole("button", {name: "Add FIND23", exact: true}).click();
    await expect(strip(a,"FIND23")).toBeVisible();
    // Without an associated EuroScope flight the cleared altitude cannot be edited.
    await a.getByRole("button", {name: "ATC clearance FIND23", exact: true}).click();
    const findClearance = a.getByRole("dialog", {name: /ATC clearance/});
    await expect(findClearance.locator(".radis-fpl-field", {has: a.getByText("ALT", {exact: true})}).getByRole("button")).toBeDisabled();
    await findClearance.getByRole("button", {name: "ESC", exact: true}).click();
    expect((await rows(request)).find(s => s.Callsign === "FIND23")?.FlightPlanEET).toBe("0130");
  });
  await test.step("pointer moves and reordering persist without ownership", async () => {
    const drag = async (callsign: string, target: ReturnType<Page["locator"]>, targetFraction = 0.5) => {
      await target.hover();
      const source = b.getByRole("button", {name:`Remove ${callsign}`,exact:true});
      await source.hover();
      const from = await source.boundingBox(), to = await target.boundingBox();
      if (!from || !to) throw new Error("missing drag bounds");
      await b.mouse.move(from.x+from.width/2, from.y+from.height/2);
      await b.mouse.down(); await b.mouse.move(from.x+from.width/2+10,from.y+from.height/2,{steps:3});
      await b.mouse.move(to.x+to.width/2,to.y+to.height*targetFraction,{steps:20}); await b.mouse.up();
    };
    for (const callsign of ["RADIS1","RADIS2"]) {
      // Append in the bay's empty lower area. Its center can overlap the
      // existing strip and insert the next strip before it instead.
      await drag(callsign,b.locator(".radis-runway"),0.9);
      await expect.poll(async () => (await rows(request)).find(s => s.Callsign === callsign)?.Bay).toBe("RUNWAY");
      for (const page of [a,b]) await expect(page.locator(".radis-runway").getByTestId(`radis-strip-${callsign}`)).toBeVisible();
      // The bay publication precedes the own-plugin ground-state echo. Wait for
      // that committed revision before starting the next optimistic write.
      let observedVersion: number | undefined;
      await expect.poll(async () => {
        const current = (await rows(request)).find(s => s.Callsign === callsign)!;
        const settled = current.State === "TKOFF" && observedVersion === current.Version &&
          await strip(b,callsign).getAttribute("data-strip-version") === String(current.Version);
        observedVersion = current.Version;
        return settled;
      }).toBe(true);
    }
    const runwayOrder = async () => (await rows(request)).filter(s => s.Bay === "RUNWAY").sort((a,b)=>a.Sequence-b.Sequence).map(s=>s.Callsign);
    const before = await runwayOrder();
    expect(before).toHaveLength(2);
    for (const page of [a,b]) await expect(page.locator(".radis-runway .radis-callsign-title")).toHaveText(before);
    // Drop placement can vary. Move the current last strip ahead of the first.
    await drag(before[1],strip(b,before[0]));
    const after = [...before].reverse();
    await expect.poll(runwayOrder).toEqual(after);
    for (const page of [a,b]) await expect(page.locator(".radis-runway .radis-callsign-title")).toHaveText(after);
    await expect(other.locator(".radis-runway").getByTestId("radis-strip-RADIS1")).toBeHidden();
  });
  await test.step("manual removal survives refresh and restore retains identity", async () => {
    // The DB reorder commits before its per-strip websocket publications. Wait
    // for this controller to observe that revision before issuing another write.
    await expect.poll(async () => {
      const current=(await rows(request)).find(s=>s.Callsign==="RADIS1")!;
      return await strip(b).getAttribute("data-strip-version")===String(current.Version);
    }).toBe(true);
    await strip(b).getByRole("button", {name: "Remove RADIS1", exact: true}).click();
    for (const page of [a,b]) await expect(strip(page)).toBeHidden();
    await b.reload(); await expect(b.getByRole("main", {name: "RADIS board"})).toBeVisible();
    await expect(strip(b)).toBeHidden();
    await expect(strip(other)).toBeVisible();
    await b.getByRole("button", {name: "Flight list", exact: true}).last().click();
    await b.getByRole("button", {name: "Restore RADIS1", exact: true}).click();
    await expect(strip(a)).toBeVisible();
    const restored = (await rows(request)).find(s => s.Callsign === "RADIS1")!;
    expect(restored.ID).toBe(original.ID);
    // Restoring from the flight list also sends the strip to its passive bay.
    await expect.poll(async () => (await rows(request)).find(s => s.Callsign === "RADIS1")!.Bay).toBe("PASSIVE_TOP");
    for (const page of [a, b]) await expect(page.getByRole("region", {name: "PASSIVE TOP"}).getByTestId("radis-strip-RADIS1")).toBeVisible();
    expect(restored.BoardState.annotations.notes).toBe("PRODUCTION SHARED NOTE");
  });
  await test.step("own disconnect blocks every edit while peer updates and independent airport remain live", async () => {
    await fpl(b);
    expect((await request.post(`${backend}/e2e/own-plugin/disconnect`)).ok()).toBe(true);
    await expect(b.getByRole("button", {name: "New flight plan", exact: true, includeHidden:true}).first()).toBeDisabled();
    await expect(b.getByRole("button", {name: "Notes RADIS1", exact: true, includeHidden:true})).toBeDisabled();
    await expect(b.getByRole("button", {name: "TEXT PILOT", exact: true})).toBeHidden();
    await note(a,"PEER WHILE DISCONNECTED");
    await expect(b.getByRole("button", {name: "Notes RADIS1", exact: true, includeHidden:true})).toHaveText("PEER WHILE DISCONNECTED");
    await expect(other.getByRole("button", {name: "New flight plan", exact: true}).first()).toBeEnabled();
    expect((await request.post(`${backend}/e2e/own-plugin/reconnect`)).ok()).toBe(true);
    await expect(b.getByRole("button", {name: "New flight plan", exact: true, includeHidden:true}).first()).toBeEnabled();
    await expect(b.getByRole("dialog",{name:"Flight plan · RADIS1"})).toBeHidden();
    await fpl(b);
    await b.getByRole("button",{name:"OK",exact:true}).click();
    await expect(b.getByRole("button", {name: "Notes RADIS1", exact: true, includeHidden:true})).toHaveText("PEER WHILE DISCONNECTED");
  });
  await test.step("backend weather and master runway observations reach only their airport", async () => {
    await expect(a.locator(".radis-commandbar")).toContainText("1001", {timeout:135_000});
    await expect(other.locator(".radis-commandbar")).toContainText("1002");
    expect((await request.post(`${backend}/e2e/runways`)).ok()).toBe(true);
    for (const [page, runway] of [[a, "27"], [b, "27"], [other, "08R"]] as const) {
      for (const name of ["Departure runways", "Arrival runways"]) {
        const readout = page.getByRole("group", {name});
        await expect(readout.getByText(runway, {exact: true})).toBeVisible();
        await expect(readout.getByRole("button")).toHaveCount(0);
      }
    }
  });
  await a.screenshot({path:info.outputPath("radis-production-board.png")});
});

test("EKYT CLD writes the first route waypoint for every controller and keeps it through route amendments", async ({session, request}, info) => {
  test.setTimeout(120_000);
  // Two separate boards on the EKYT session.
  const a = await session("__TEST_TOKEN__"), b = await session("__TEST_TOKEN__");
  await Promise.all([open(a, "EKYT"), open(b, "EKYT")]);
  const box = (page: Page) => page.getByRole("button", {name: "SID/POINT YTDEP1", exact: true, includeHidden: true});
  const persisted = async () => (await rows(request, "EKYT")).find(s => s.Callsign === "YTDEP1")!.BoardState.annotations;
  const amend = async (route: string, cleared: boolean) => expect((await request.post(`${backend}/e2e/ekyt/route?route=${encodeURIComponent(route)}&cleared=${cleared}`)).ok()).toBe(true);
  for (const page of [a, b]) await expect(strip(page, "YTDEP1")).toBeVisible();
  for (const page of [a, b]) await expect(box(page)).toHaveText("SID/POINT");

  // A route amended before the clearance changes what CLD writes.
  await amend("N0120F060 DCT GIPUG DCT ODN", false);
  await a.getByRole("button", {name: "ATC clearance YTDEP1", exact: true}).click();
  const dialog = a.getByRole("dialog", {name: /ATC clearance/});
  await dialog.getByRole("button", {name: "CLD", exact: true}).click();
  await expect(dialog).toHaveCount(0);
  for (const page of [a, b]) await expect(box(page)).toContainText("GIPUG");
  await expect.poll(persisted).toMatchObject({cld: true, cleared_point: "GIPUG"});

  // A route amended after the clearance leaves what was written, also after a reload.
  await amend("N0120F060 DCT BAKIT DCT ODN", true);
  await expect.poll(async () => (await rows(request, "EKYT")).find(s => s.Callsign === "YTDEP1")?.Route).toBe("N0120F060 DCT BAKIT DCT ODN");
  await b.reload();
  await expect(strip(b, "YTDEP1")).toBeVisible();
  for (const page of [a, b]) await expect(box(page)).toContainText("GIPUG");
  expect(await persisted()).toMatchObject({cld: true, cleared_point: "GIPUG"});
  await a.screenshot({path: info.outputPath("radis-ekyt-cld-waypoint.png")});
});
