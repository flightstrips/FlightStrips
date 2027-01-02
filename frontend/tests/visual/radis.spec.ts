import {expect, test, type BrowserContext, type WebSocketRoute} from "@playwright/test";

function strip(airport: string) {
  return {id: airport === "EKBI" ? 11 : 21, version: 1, callsign: "SAME123", origin: "EKBI", destination: "EKYT", alternate: "", route: "DCT SYNTH", remarks: "", runway: "09", squawk: "2401", assigned_squawk: "2401", sid: "", star: "", cleared_altitude: 2300, requested_altitude: 7000, heading: 0, aircraft_type: "C172", aircraft_category: "L", stand: "", capabilities: "", communication_type: "V", eobt: "1200", tobt: "1200", tsat: "1210", ctot: "", eldt: "1230", bay: airport === "EKBI" ? "PASSIVE_TOP" : "PASSIVE_BOTTOM", sequence: 1000, version_label: "synthetic", next_controllers: [], previous_controllers: [], owner: "", pdc_state: "NONE", start_req: false, marked: false, runway_cleared: false, runway_confirmed: false, registration: "SYNTH", has_fp: true, board_state: {local: false, removed_at: null as string|null, removal_reason: "", annotations: {notes: "", deicing: false, rea: null, ata: null, atd: "", endurance_pob: "", qnh: "", rnav: "", vfr: false}}};
}

async function setup(context: BrowserContext, annotationsAvailable = true, transitionAltitude = 5000) {
  const boards = new Map([[1, strip("EKBI")], [2, strip("EKYT")]]);
  const actions: Record<string, unknown>[] = [];
  const controllers: Record<string, unknown>[] = [];
  const vacs: {state: Record<string, unknown>; actions: Record<string, unknown>[]} = {state: {status: "disabled"}, actions: []};
  let vacsSequence = 0;
  const sockets: Array<{ws: WebSocketRoute; board: Record<string, unknown>}> = [];
  const capabilities = {cdm: true, stands: true, text_pilot: true, pdc: false, aman: false};
  const members = ["EKBI", "EKYT"].map((airport, i) => ({session_id: i + 1, airport, environment: "LIVE", instance_id: "own", membership_id: `m-${i}`, transport_generation: "1", generation: "1", master_epoch: "1", view: "radis", definition_revision: `synthetic-${airport}`, actions: ["strip.move", "strip.annotate","strip.create-local","flight.find-connected","strip.admit-connected","strip.remove","strip.restore"], capabilities, role: "slave", ready: true, read_only: false, callsign: `${airport}_TWR`, position: "118.000"}));
  if (!annotationsAvailable) for (const member of members) member.actions = member.actions.filter(action => action !== "strip.annotate");
  await context.route("**/api/plugin-memberships", route => route.fulfill({json: {transports: [{instance_id: "own", transport_generation: "1", memberships: members}]}}));
  await context.route("**/*vatsim*", () => {throw new Error("RADIS must consume shared backend sources");});
  const emit = (session: number) => {
    for (const s of sockets) if (s.board.session_id === session) s.ws.send(JSON.stringify({type: "strip_update", ...boards.get(session), board: s.board}));
  };
  await context.routeWebSocket("**/frontEndEvents", ws => {
    let board: Record<string, unknown>;
    ws.onMessage(raw => {
      const event = JSON.parse(String(raw));
      if (event.type === "token") {
        board = event.board;
        sockets.push({ws, board});
        const member = members.find(m => m.session_id === board.session_id)!;
        ws.send(JSON.stringify({type: "initial", board, definition: {view: "radis", definition_revision: member.definition_revision, actions: member.actions, capabilities, runways: ["09", "27"], board_state: {revisioned:true,recovery_seconds: 123}}, session_id: member.session_id, airport: member.airport, callsign: member.callsign, layout: "RADIS", reset_layout: "RADIS", read_only: false, own_plugin_ready: true, observer: false, position_available: true, controllers, strips: [boards.get(member.session_id)], tactical_strips: [], me: {callsign: member.callsign, position: member.position, identifier: "T", section: "TWR", owned_sectors: []}, runway_setup: {departure: ["09"], arrival: ["27"], runway_status: {}}, coordinations: [], messages: [], available_sids: [], initial_cfl_by_runway: {}, transition_altitude: transitionAltitude, stand_assignment_enabled: true, stand_assignments: [], stand_blocks: []}));
        return;
      }
      if (event.type === "vacs_request") {
        if (event.action !== "status") vacs.actions.push(event);
        ws.send(JSON.stringify({type: "vacs_result", board, request_id: event.request_id, state: {...vacs.state, sequence: ++vacsSequence}}));
        return;
      }
      actions.push(event);
      if(event.type === "flight.find-connected") {ws.send(JSON.stringify({type:"flight.connected-results",board,request_id:event.request_id,flights:Array.from({length:24},(_,i)=>({callsign:`FIND${String(i).padStart(2,"0")}`,cid:String(i+100),logon_time:"2026-01-01T00:00:00Z",source_revision:"1",origin:"EKBI",destination:"EKYT",aircraft_type:"C172"}))}));return;}
      if(event.type === "strip.create-local" || event.type === "strip.admit-connected") {
       const added={...strip(String(board.airport)),id:event.type === "strip.create-local"?33:34,version:1,callsign:event.callsign ?? event.flight.callsign,origin:event.origin ?? event.flight.origin,destination:event.destination ?? event.flight.destination,has_fp:false,board_state:{...strip(String(board.airport)).board_state,local:event.type === "strip.create-local"}};
       for(const s of sockets) if(s.board.session_id===board.session_id)s.ws.send(JSON.stringify({type:"strip_update",...added,board:s.board}));return;
      }

      const current = boards.get(Number(board.session_id))!;
      if (event.type === "strip.annotate") {
        Object.assign(current.board_state.annotations, {[event.field]: ["deicing", "vfr"].includes(event.field) ? event.enabled : event.value});
      } else if (event.type === "update_strip_data") {
        if (event.altitude !== undefined) current.cleared_altitude = event.altitude;
        if (event.assigned_squawk !== undefined) current.assigned_squawk = event.assigned_squawk;
      } else if (event.type === "move") current.bay = event.bay;
      else if(event.type === "strip.remove"){current.board_state.removed_at=new Date().toISOString();current.board_state.removal_reason="manual";}
      else if(event.type === "strip.restore"){current.bay=event.target_bay ?? current.bay;current.board_state.removed_at=null;current.board_state.removal_reason="";}
      current.version++;
      emit(Number(board.session_id));
    });
  });
  return {actions, sockets, boards, emit, controllers, vacs};
}

test("heading and point edits stay open when the board cannot queue annotations", async ({context, page}) => {
  const server = await setup(context, false);
  server.boards.get(1)!.board_state.annotations.atd = "1215";
  await page.goto("/visual-tests/airport-session-preview.html");
  await page.getByRole("button", {name: /EKBI/}).click();
  await page.getByRole("button", {name: "HDG SAME123"}).click();
  await page.getByRole("button", {name: "VA", exact: true}).click();
  await page.getByRole("button", {name: "POINT", exact: true}).click();
  await page.getByRole("button", {name: "GELBA"}).click();
  await expect(page.getByRole("button", {name: "GELBA"})).toBeVisible();
  expect(server.actions.filter(a => a.type === "strip.annotate")).toHaveLength(0);
});

test("POINT can clear a selection and shows keyboard focus", async ({context, page}, info) => {
  const server = await setup(context);
  Object.assign(server.boards.get(1)!.board_state.annotations, {atd: "1215", point: "GELBA"});
  await page.goto("/visual-tests/airport-session-preview.html");
  await page.getByRole("button", {name: /EKBI/}).click();
  await page.getByRole("button", {name: "HDG SAME123"}).click();
  await page.getByRole("button", {name: "POINT", exact: true}).click();
  const erase = page.getByRole("button", {name: "ERASE", exact: true});
  await erase.focus();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Shift+Tab");
  await expect(erase).toBeFocused();
  await expect(erase).toHaveCSS("outline-style", "solid");
  await page.getByRole("dialog").screenshot({path: info.outputPath("point-erase.png")});
  await page.keyboard.press("Enter");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect(server.actions.at(-1)).toMatchObject({type: "strip.annotate", field: "point", value: ""});
});

test("RADIS host views share annotations and field results while retaining airport isolation", async ({context}, info) => {
  const server = await setup(context);
  Object.assign(server.boards.get(1)!.board_state.annotations, {atd: "1205"});
  const a = await context.newPage(), b = await context.newPage(), other = await context.newPage();
  await Promise.all([a, b, other].map(p => p.goto("/visual-tests/airport-session-preview.html")));
  await a.getByRole("button", {name: /EKBI/}).click();
  await b.getByRole("button", {name: /EKBI/}).click();
  await other.getByRole("button", {name: /EKYT/}).click();
  await expect(a.getByRole("main", {name: "RADIS board"})).toBeVisible();
  await a.getByRole("button", {name: "Notes SAME123", exact: true}).click();
  await a.getByRole("textbox", {name: "RADIS notes", exact: true}).fill("CHECK SHARED NOTE");
  await a.getByRole("button", {name: "OK", exact: true}).click();
  await expect(b.getByRole("button", {name: "Notes SAME123", exact: true})).toHaveText("CHECK SHARED NOTE");
  await expect(other.getByRole("button", {name: "Notes SAME123", exact: true})).toHaveText("");
  await a.getByRole("button", {name: "ALT FT SAME123", exact: true}).click();
  await a.getByRole("textbox", {name: "Cleared altitude (feet)", exact: true}).fill("3400");
  await a.getByRole("button", {name: "OK", exact: true}).click();
  await expect(b.getByRole("button", {name: "ALT FT SAME123", exact: true})).toContainText("A034");
  expect(server.actions).toEqual(expect.arrayContaining([expect.objectContaining({type: "update_strip_data", altitude: 3400, revision: {strip_id: 11, version: 2, definition_revision: "synthetic-EKBI"}, board: expect.objectContaining({session_id: 1})})]));
  await a.screenshot({path: info.outputPath("radis-shared-board.png")});
  await a.getByRole("button", {name: "Flight plan SAME123", exact: true}).click();
  await expect(a.getByRole("dialog", {name: "Flight plan · SAME123"})).toBeVisible();
  await a.getByText("DE-ICE", {exact: true}).click();
  await expect(b.getByRole("button", {name: "Notes SAME123", exact: true})).toContainText("DE-ICE");
  await a.screenshot({path: info.outputPath("radis-flight-plan.png")});
});

test("own-plugin disconnect leaves the retained RADIS board read-only while peer updates continue", async ({context}, info) => {
  const server = await setup(context);
  const page = await context.newPage();
  await page.goto("/visual-tests/airport-session-preview.html");
  await page.getByRole("button", {name: /EKBI/}).click();
  const own = server.sockets[0];
  own.ws.send(JSON.stringify({type: "disconnect", board: own.board, read_only: true}));
  await expect(page.getByRole("button", {name: "Notes SAME123", exact: true})).toBeDisabled();
  await expect(page.getByRole("button", {name: "ALT FT SAME123", exact: true})).toBeDisabled();
  await expect(page.getByRole("button", {name: "Remove SAME123", exact: true})).toHaveAttribute("aria-disabled", "true");
  server.boards.get(1)!.board_state.annotations.notes = "PEER UPDATE";
  server.boards.get(1)!.version++;
  server.emit(1);
  await expect(page.getByRole("button", {name: "Notes SAME123", exact: true})).toHaveText("PEER UPDATE");
  await expect(page.getByRole("button",{name:"New flight plan",exact:true}).first()).toBeDisabled();
  expect(server.actions).toHaveLength(0);
  await page.screenshot({path: info.outputPath("radis-read-only.png")});
});

test("NEW shares a local strip and FIND presents uncapped connected airport candidates",async({context})=>{
 const server=await setup(context);const page=await context.newPage();await page.goto("/visual-tests/airport-session-preview.html");await page.getByRole("button",{name:/EKBI/}).click();
 await page.getByRole("button",{name:"New flight plan",exact:true}).first().click();await page.getByRole("textbox",{name:"C/S",exact:true}).fill("LOCAL77");await page.getByRole("button",{name:"OK",exact:true}).click();
 await expect(page.getByTestId("radis-strip-LOCAL77")).toBeVisible();await expect(page.getByRole("button",{name:"Squawk LOCAL77",exact:true})).toBeDisabled();
 await page.getByRole("button",{name:"Flight list",exact:true}).last().click();await expect(page.getByRole("button",{name:"Add FIND23",exact:true})).toBeVisible();await page.getByRole("button",{name:"Add FIND23",exact:true}).click();await expect(page.getByTestId("radis-strip-FIND23")).toBeVisible();
 expect(server.actions.map(a=>a.type)).toEqual(["strip.create-local","flight.find-connected","strip.admit-connected"]);
 expect(server.actions[0]).toMatchObject({definition_revision:"synthetic-EKBI",callsign:"LOCAL77",board:expect.objectContaining({session_id:1})});
});

test("manual removal is shared and restores the same identity",async({context})=>{
 const server=await setup(context);const a=await context.newPage(),b=await context.newPage();await Promise.all([a,b].map(p=>p.goto("/visual-tests/airport-session-preview.html")));await a.getByRole("button",{name:/EKBI/}).click();await b.getByRole("button",{name:/EKBI/}).click();
 await a.getByRole("button",{name:"Remove SAME123",exact:true}).click();await expect(a.getByTestId("radis-strip-SAME123")).toHaveCount(0);await expect(b.getByTestId("radis-strip-SAME123")).toHaveCount(0);
 await b.getByRole("button",{name:"Flight list",exact:true}).last().click();await b.getByRole("button",{name:"Restore SAME123",exact:true}).click();await expect(a.getByTestId("radis-strip-SAME123")).toHaveCount(1);await expect(b.getByTestId("radis-strip-SAME123")).toHaveCount(1);
 expect(server.actions.map(a=>a.type)).toEqual(["strip.remove","flight.find-connected","strip.restore"]);expect(server.actions[2]).toMatchObject({strip_id:11,version:2});
});
test("the flight list moves a flight to its passive bay, after restoring a removed one",async({context})=>{
 const server=await setup(context);const page=await context.newPage();await page.goto("/visual-tests/airport-session-preview.html");await page.getByRole("button",{name:/EKBI/}).click();
 const current=server.boards.get(1)!;current.bay="ACTIVE";current.version++;server.emit(1);
 await expect(page.getByRole("region",{name:"ACTIVE",exact:true}).getByTestId("radis-strip-SAME123")).toBeVisible();
 await page.getByRole("button",{name:"Flight list",exact:true}).last().click();await page.getByRole("button",{name:"Move SAME123 to passive",exact:true}).click();
 await expect(page.getByRole("region",{name:"PASSIVE TOP",exact:true}).getByTestId("radis-strip-SAME123")).toBeVisible();
 await expect(page.getByRole("dialog",{name:"Flight list"})).toBeHidden();
 current.bay="ACTIVE";current.version++;server.emit(1);
 await page.getByRole("button",{name:"Remove SAME123",exact:true}).click();await expect(page.getByTestId("radis-strip-SAME123")).toHaveCount(0);
 await page.getByRole("button",{name:"Flight list",exact:true}).last().click();await page.getByRole("button",{name:"Restore SAME123",exact:true}).click();
 await expect(page.getByRole("region",{name:"PASSIVE TOP",exact:true}).getByTestId("radis-strip-SAME123")).toBeVisible();
 expect(server.actions.filter(a=>a.type!=="flight.find-connected").map(a=>[a.type,a.bay??a.target_bay??""])).toEqual([["move","PASSIVE_TOP"],["strip.remove",""],["strip.restore","PASSIVE_TOP"]]);
});
test("the flight list puts an arrival at the very top of the passive bay",async({context})=>{
 const server=await setup(context);const page=await context.newPage();await page.goto("/visual-tests/airport-session-preview.html");await page.getByRole("button",{name:/EKYT/}).click();
 const current=server.boards.get(2)!;current.bay="ACTIVE";current.version++;server.emit(2);
 await expect(page.getByRole("region",{name:"ACTIVE",exact:true}).getByTestId("radis-strip-SAME123")).toBeVisible();
 await page.getByRole("button",{name:"Flight list",exact:true}).last().click();await page.getByRole("button",{name:"Move SAME123 to passive",exact:true}).click();
 await expect(page.getByRole("region",{name:"PASSIVE TOP",exact:true}).getByTestId("radis-strip-SAME123")).toBeVisible();
 expect(server.actions.filter(a=>a.type==="move")).toEqual([expect.objectContaining({callsign:"SAME123",bay:"PASSIVE_TOP",insert_after:null})]);
});
test("the ACTIVE flight list lists arrivals only",async({context})=>{
 await setup(context);const page=await context.newPage();await page.goto("/visual-tests/airport-session-preview.html");
 // SAME123 departs EKBI, so the EKBI ACTIVE list leaves it out while the PASSIVE list keeps it.
 await page.getByRole("button",{name:/EKBI/}).click();
 await page.getByRole("button",{name:"Flight list",exact:true}).first().click();await expect(page.getByRole("dialog",{name:"Flight list"})).toBeVisible();
 await expect(page.getByRole("dialog",{name:"Flight list"}).getByRole("button",{name:/SAME123/})).toHaveCount(0);
 await page.getByRole("button",{name:"DISMISS",exact:true}).click();
 await page.getByRole("button",{name:"Flight list",exact:true}).last().click();await expect(page.getByRole("button",{name:"Move SAME123 to passive",exact:true})).toBeVisible();
});
test("the ACTIVE flight list puts an arrival at the very top of ACTIVE",async({context})=>{
 // At EKYT SAME123 is an arrival.
 const server=await setup(context);const page=await context.newPage();await page.goto("/visual-tests/airport-session-preview.html");await page.getByRole("button",{name:/EKYT/}).click();
 await page.getByRole("button",{name:"Flight list",exact:true}).first().click();await page.getByRole("button",{name:"Move SAME123 to active",exact:true}).click();
 await expect(page.getByRole("region",{name:"ACTIVE",exact:true}).getByTestId("radis-strip-SAME123")).toBeVisible();
 expect(server.actions.filter(a=>a.type==="move")).toEqual([expect.objectContaining({callsign:"SAME123",bay:"ACTIVE",insert_after:null})]);
});
test("a dialog keeps its observed strip revision when another participant edits",async({context})=>{
 const server=await setup(context);const page=await context.newPage();await page.goto("/visual-tests/airport-session-preview.html");await page.getByRole("button",{name:/EKBI/}).click();await page.getByRole("button",{name:"Notes SAME123",exact:true}).click();
 server.boards.get(1)!.board_state.annotations.notes="PEER NOTE";server.boards.get(1)!.version=8;server.emit(1);
 await page.getByRole("textbox",{name:"RADIS notes",exact:true}).fill("MY DRAFT");await page.getByRole("button",{name:"OK",exact:true}).click();expect(server.actions[0]).toMatchObject({type:"strip.annotate",strip_id:11,version:1,value:"MY DRAFT"});
});

test("an altitude entered while unrelated strip data changes is accepted, and a peer's altitude is not overwritten",async({context},info)=>{
 const server=await setup(context);Object.assign(server.boards.get(1)!.board_state.annotations,{atd:"1205"});const page=await context.newPage();await page.goto("/visual-tests/airport-session-preview.html");await page.getByRole("button",{name:/EKBI/}).click();
 const current=server.boards.get(1)!;
 await page.getByRole("button",{name:"ALT FT SAME123"}).click();
 current.squawk="7000";current.version=8;server.emit(1);
 await expect(page.getByTestId("radis-strip-SAME123")).toHaveAttribute("data-strip-version","8");
 await page.screenshot({path:info.outputPath("radis-altitude-open.png")});
 await page.getByRole("button",{name:"2000",exact:true}).click();
 await expect.poll(()=>server.actions.length).toBe(1);expect(server.actions[0]).toMatchObject({type:"update_strip_data",altitude:2000,revision:{strip_id:11,version:8}});
 await expect(page.getByTestId("radis-strip-SAME123")).toHaveAttribute("data-strip-version","9");
 await page.getByRole("button",{name:"ALT FT SAME123"}).click();
 current.cleared_altitude=5000;current.version=10;server.emit(1);
 await expect(page.getByTestId("radis-strip-SAME123")).toHaveAttribute("data-strip-version","10");
 await page.getByRole("button",{name:"3000",exact:true}).click();
 await expect.poll(()=>server.actions.length).toBe(2);expect(server.actions[1]).toMatchObject({altitude:3000,revision:{version:9}});
});

test("adjacent downward and upward drags use the intended insertion position",async({context})=>{
 const server=await setup(context);const page=await context.newPage();await page.goto("/visual-tests/airport-session-preview.html");await page.getByRole("button",{name:/EKBI/}).click();
 const next={...strip("EKBI"),id:12,callsign:"NEXT123",sequence:2000};
 for(const socket of server.sockets)if(socket.board.session_id===1)socket.ws.send(JSON.stringify({type:"strip_update",...next,board:socket.board}));
 await expect(page.getByTestId("radis-strip-NEXT123")).toBeVisible();
 const drag=async(fromCallsign:string,toCallsign:string)=>{
  await page.getByTestId(`radis-strip-${toCallsign}`).hover();await page.getByRole("button",{name:`Remove ${fromCallsign}`,exact:true}).hover();
  const from=await page.getByRole("button",{name:`Remove ${fromCallsign}`,exact:true}).boundingBox(),to=await page.getByTestId(`radis-strip-${toCallsign}`).boundingBox();if(!from||!to)throw new Error("missing drag geometry");
  await page.mouse.move(from.x+from.width/2,from.y+from.height/2);await page.mouse.down();await page.mouse.move(from.x+from.width/2+10,from.y+from.height/2,{steps:3});await page.mouse.move(to.x+to.width/2,to.y+to.height/2,{steps:20});await page.mouse.up();
 };
 await drag("SAME123","NEXT123");await expect.poll(()=>server.actions.length).toBe(1);expect(server.actions[0]).toMatchObject({type:"move",callsign:"SAME123",insert_after:{kind:"flight",callsign:"NEXT123"},revision:{strip_id:11,version:1}});
 await drag("NEXT123","SAME123");await expect.poll(()=>server.actions.length).toBe(2);expect(server.actions[1]).toMatchObject({type:"move",callsign:"NEXT123",insert_after:null});
});

test("dragged paper remains visible between Passive and Active", async ({context}) => {
  const server = await setup(context);
  const page = await context.newPage();
  await page.goto("/visual-tests/airport-session-preview.html");
  await page.getByRole("button", {name: "EKBI", exact: true}).click();
  const strip = page.getByTestId("radis-strip-SAME123");
  const handle = page.getByRole("button", {name: "Remove SAME123", exact: true});
  const preview = page.locator(".radis-drag-preview > article");

  for (const bay of ["ACTIVE", "PASSIVE TOP"]) {
    const target = page.getByRole("region", {name: bay, exact: true});
    const [from, to, paper] = await Promise.all([handle.boundingBox(), target.boundingBox(), strip.boundingBox()]);
    if (!from || !to || !paper) throw new Error("missing drag geometry");
    await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2);
    await page.mouse.down();
    await page.mouse.move(to.x + to.width - 16, to.y + to.height / 2, {steps: 12});

    await expect(preview).toContainText("SAME123");
    const overlay = (await preview.boundingBox())!;
    expect(overlay.width).toBeCloseTo(paper.width);
    expect(overlay.x + overlay.width / 2).toBeGreaterThan(to.x);
    expect(overlay.x + overlay.width / 2).toBeLessThan(to.x + to.width);
    expect(await preview.evaluate(node => node.closest(".radis-bay"))).toBeNull();

    await page.mouse.up();
    await expect(target.getByTestId("radis-strip-SAME123")).toBeVisible();
    await expect(preview).toHaveCount(0);
  }
  expect(server.actions.map(action => action.bay)).toEqual(["ACTIVE", "PASSIVE_TOP"]);
});

test("a strip picked up by its paper opens a landing gap in another bay", async ({context}) => {
  const server = await setup(context);
  const page = await context.newPage();
  await page.goto("/visual-tests/airport-session-preview.html");
  await page.getByRole("button", {name: "EKBI", exact: true}).click();
  const other = {...strip("EKBI"), id: 12, callsign: "ACTV123", bay: "ACTIVE", sequence: 1000};
  for (const socket of server.sockets) if (socket.board.session_id === 1) socket.ws.send(JSON.stringify({type: "strip_update", ...other, board: socket.board}));
  const active = page.getByRole("region", {name: "ACTIVE", exact: true});
  const target = active.getByTestId("radis-strip-ACTV123");
  await expect(target).toBeVisible();
  const source = page.getByTestId("radis-strip-SAME123");
  const order = () => active.locator(":scope > *").evaluateAll(nodes => nodes.map(n => n.classList.contains("radis-drop-gap") ? "GAP" : n.getAttribute("data-testid")));

  for (const [fraction, expected, insertAfter] of [[0.2, ["GAP", "radis-strip-ACTV123"], null], [0.8, ["radis-strip-ACTV123", "GAP"], {kind: "flight", callsign: "ACTV123"}]] as const) {
    await expect.poll(() => page.evaluate(() => document.getAnimations().length)).toBe(0);
    const before = server.actions.length;
    // Grab the strip by its paper, not the bin handle.
    const [from, to] = await Promise.all([source.locator(".radis-strip-view").boundingBox(), target.boundingBox()]);
    if (!from || !to) throw new Error("missing drag geometry");
    await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2);
    await page.mouse.down();
    await page.mouse.move(from.x + from.width / 2 + 10, from.y + from.height / 2, {steps: 3});
    // Enter the strip from the side being tested, as a controller would.
    const approach = fraction < 0.5 ? to.y - to.height / 4 : to.y + to.height * 1.5;
    await page.mouse.move(from.x + from.width / 2 + 10, approach, {steps: 8});
    await page.mouse.move(to.x + from.width / 2, approach, {steps: 15});
    await page.mouse.move(to.x + from.width / 2, to.y + to.height * fraction, {steps: 5});
    await expect(source).toHaveCSS("opacity", "0");
    await expect.poll(order).toEqual(expected);
    await expect(active).toHaveClass(/is-over/);
    await page.mouse.up();
    await expect.poll(() => server.actions.length).toBe(before + 1);
    expect(server.actions.at(-1)).toMatchObject({type: "move", callsign: "SAME123", bay: "ACTIVE", insert_after: insertAfter});
    await expect(page.locator(".radis-drop-gap")).toHaveCount(0);
    // Return the strip to Passive for the next pass.
    if (fraction === 0.2) {
      server.boards.get(1)!.bay = "PASSIVE_TOP"; server.boards.get(1)!.version++; server.emit(1);
      await expect(page.getByRole("region", {name: "PASSIVE TOP", exact: true}).getByTestId("radis-strip-SAME123")).toBeVisible();
    }
  }
});

test("the document icon opens the ATC clearance window", async ({context}) => {
  await setup(context);
  const page = await context.newPage();
  await page.setViewportSize({width: 1920, height: 1080});
  await page.goto("/visual-tests/airport-session-preview.html");
  await page.getByRole("button", {name: "EKBI", exact: true}).click();
  await page.getByRole("button", {name: "ATC clearance SAME123", exact: true}).click();
  const dialog = page.getByRole("dialog", {name: /ATC clearance/});
  await expect(dialog.getByText("FLIGHT PLAN", {exact: true})).toBeVisible();
  await expect(dialog.getByText("ARRIVAL", {exact: true})).toHaveCount(0);
  await expect(dialog.getByRole("button", {name: "ESC", exact: true})).toBeVisible();
  // EKCH clearance dialogue size: 1000px wide at 1920x1080.
  expect((await dialog.boundingBox())!.width).toBeCloseTo(1000, -1);
  for (const label of ["EXTERNAL REMARKS", "INTERNAL REMARKS"]) await expect(dialog.getByText(label, {exact: true})).toBeVisible();
  await dialog.screenshot({path: test.info().outputPath("radis-clearance.png")});
  await dialog.getByRole("button", {name: "CLD", exact: true}).click();
  await expect(dialog).toHaveCount(0);
});

test("SID and RNAV use the EKCH picker with the runway's SIDs only", async ({context}) => {
  const server = await setup(context);
  const page = await context.newPage();
  await page.goto("/visual-tests/airport-session-preview.html");
  await page.getByRole("button", {name: "EKBI", exact: true}).click();
  await expect(page.getByTestId("radis-strip-SAME123")).toBeVisible();
  const sids = [{name: "BILAN1A", runway: "09"}, {name: "VEDAR1A", runway: "09"}, {name: "BILAN1B", runway: "27"}];
  for (const socket of server.sockets) if (socket.board.session_id === 1) socket.ws.send(JSON.stringify({type: "available_sids", sids, board: socket.board}));
  await page.getByRole("button", {name: "Flight plan SAME123", exact: true}).click();
  const sheet = page.getByRole("dialog", {name: /Flight plan/});
  await expect(sheet.locator(".radis-fpl-field", {has: page.getByText("RNAV", {exact: true})}).getByRole("button")).toHaveText("NON");
  await sheet.locator(".radis-fpl-field", {has: page.getByText("SID", {exact: true})}).getByRole("button").click();
  const picker = page.getByRole("dialog", {name: "Select SID or RNAV"});
  await expect(picker.getByRole("button", {name: "BILAN1A", exact: true})).toBeVisible();
  await expect(picker.getByRole("button", {name: "VEDAR1A", exact: true})).toBeVisible();
  await expect(picker.getByRole("button", {name: "BILAN1B", exact: true})).toHaveCount(0);
  await picker.getByRole("button", {name: "VEDAR1A", exact: true}).click();
  await picker.screenshot({path: test.info().outputPath("radis-sid-picker.png")});
  await expect(picker.getByRole("button", {name: "ESC", exact: true})).toHaveCount(0);
  await picker.getByRole("button", {name: "OK", exact: true}).click();
  await expect.poll(() => server.actions.length).toBe(1);
  expect(server.actions[0]).toMatchObject({type: "update_strip_data", sid: "VEDAR1A", heading: 0});
});

test("the flight plan SSR field requests a generated squawk that every client sees, while the strip keeps the keypad", async ({context}) => {
  const server = await setup(context);
  const pages = [await context.newPage(), await context.newPage()];
  for (const page of pages) {
    await page.goto("/visual-tests/airport-session-preview.html");
    await page.getByRole("button", {name: "EKBI", exact: true}).click();
    await expect(page.getByTestId("radis-strip-SAME123")).toBeVisible();
  }
  const [page, peer] = pages;
  await page.getByRole("button", {name: "Flight plan SAME123", exact: true}).click();
  const sheet = page.getByRole("dialog", {name: /Flight plan/});
  const ssr = sheet.locator(".radis-fpl-field", {has: page.getByText("SSR", {exact: true})}).getByRole("button");
  await expect(ssr).toHaveText("2401");
  await sheet.screenshot({path: test.info().outputPath("radis-ssr-before.png")});
  await ssr.click();
  await expect.poll(() => server.actions.map(a => a.type)).toEqual(["generate_squawk"]);
  expect(server.actions[0]).toMatchObject({callsign: "SAME123"});
  await expect(page.getByRole("dialog", {name: "Squawk"})).toHaveCount(0);
  await expect(ssr).toBeDisabled();
  await expect(ssr).toHaveCSS("opacity", "0.5");
  await sheet.screenshot({path: test.info().outputPath("radis-ssr-pending.png")});
  for (const socket of server.sockets) if (socket.board.session_id === 1) socket.ws.send(JSON.stringify({type: "assigned_squawk", callsign: "SAME123", squawk: "2417", board: socket.board}));
  await expect(ssr).toHaveText("2417");
  await expect(ssr).toBeEnabled();
  await expect(ssr).toHaveCSS("opacity", "1");
  await sheet.screenshot({path: test.info().outputPath("radis-ssr-assigned.png")});
  await expect(peer.getByRole("button", {name: "Squawk SAME123", exact: true})).toHaveText("2417");
  await sheet.getByRole("button", {name: "OK", exact: true}).click();
  await page.getByRole("button", {name: "Squawk SAME123", exact: true}).click();
  await expect(page.getByRole("dialog", {name: "Squawk"})).toBeVisible();
  await page.getByRole("dialog", {name: "Squawk"}).screenshot({path: test.info().outputPath("radis-strip-squawk-keypad.png")});
});

test("on the ground in ACTIVE the HDG box opens the taxi map and carries the routing", async ({context}) => {
  const server = await setup(context);
  const departure = server.boards.get(1)!;
  departure.bay = "ACTIVE";
  const page = await context.newPage();
  await page.goto("/visual-tests/airport-session-preview.html");
  await page.getByRole("button", {name: "EKBI", exact: true}).click();
  const hdg = page.getByRole("button", {name: "HDG SAME123", exact: true});
  await hdg.click();
  const map = page.getByRole("dialog", {name: "Taxi · SAME123"});
  await map.getByRole("button", {name: "F", exact: true}).click();
  await expect(map).toHaveCount(0);
  // A holding point holds short of the active departure runway.
  await expect(hdg).toHaveText(/F HS 09/);
  await page.getByTestId("radis-strip-SAME123").screenshot({path: test.info().outputPath("radis-taxi-holding.png")});
  await hdg.click();
  await expect(map.getByRole("button", {name: "F", exact: true})).toHaveAttribute("aria-pressed", "true");
  await map.screenshot({path: test.info().outputPath("radis-taxi-map.png")});
  await map.getByRole("button", {name: "K/N", exact: true}).click();
  await expect(hdg).toHaveText(/K\/N/);
  await page.getByTestId("radis-strip-SAME123").screenshot({path: test.info().outputPath("radis-taxi-routing.png")});
  // Airborne (ATD stamped): the routing no longer shows and the box edits the heading.
  departure.board_state.annotations.atd = "1234";
  departure.version++;
  server.emit(1);
  await expect(hdg).not.toHaveText(/K\/N/);
  await hdg.click();
  await expect(page.getByRole("dialog", {name: "Route / heading"})).toBeVisible();
});

test("in ACTIVE the ALT box edits the cleared altitude on the ground and in the air", async ({context}) => {
  const server = await setup(context);
  const departure = server.boards.get(1)!;
  departure.bay = "ACTIVE";
  const page = await context.newPage(), peer = await context.newPage();
  await Promise.all([page, peer].map(p => p.goto("/visual-tests/airport-session-preview.html")));
  for (const p of [page, peer]) await p.getByRole("button", {name: "EKBI", exact: true}).click();
  const alt = page.getByRole("button", {name: "ALT FT SAME123", exact: true});
  await alt.click();
  await page.getByRole("textbox", {name: "Cleared altitude (feet)", exact: true}).fill("3400");
  await expect(page.getByRole("dialog", {name: "Taxi · SAME123"})).toHaveCount(0);
  await page.getByRole("button", {name: "OK", exact: true}).click();
  await expect(peer.getByRole("button", {name: "ALT FT SAME123", exact: true})).toContainText("A034");
  expect(server.actions).toEqual(expect.arrayContaining([expect.objectContaining({type: "update_strip_data", altitude: 3400})]));
  await page.getByTestId("radis-strip-SAME123").screenshot({path: test.info().outputPath("radis-ground-altitude.png")});
  // The lateral box keeps the taxi map on the ground.
  await page.getByRole("button", {name: "HDG SAME123", exact: true}).click();
  await expect(page.getByRole("dialog", {name: "Taxi · SAME123"})).toBeVisible();
  await page.keyboard.press("Escape");
  departure.board_state.annotations.atd = "1234";
  departure.version++;
  server.emit(1);
  await expect(page.getByTestId("radis-strip-SAME123")).toHaveAttribute("data-strip-version", String(departure.version));
  await alt.click();
  await expect(page.getByRole("textbox", {name: "Cleared altitude (feet)", exact: true})).toBeVisible();
});

for (const [name, flight] of [
  ["arrival", {origin: "EHAM", destination: "EKBI"}],
  ["departure without an RFL", {requested_altitude: 0}],
  ["departure with an RFL", {}],
  ["local flight", {destination: "EKBI", requested_altitude: 0}],
] as const) test(`the cleared altitude is written on the bottom row: ${name}`, async ({context}, info) => {
  const server = await setup(context, true, 3000);
  const board = server.boards.get(1)!;
  Object.assign(board, {bay: "ACTIVE", cleared_altitude: 0, flight_rules: "I", ...flight});
  board.board_state.annotations.vfr = true; // V is the wider flight-rules mark.
  const page = await context.newPage(), peer = await context.newPage();
  const open = async (p: typeof page) => {
    await p.goto("/visual-tests/airport-session-preview.html");
    await p.getByRole("button", {name: "EKBI", exact: true}).click();
  };
  await Promise.all([page, peer].map(open));
  await page.getByRole("button", {name: "ALT FT SAME123", exact: true}).click();
  await page.getByRole("button", {name: "3000", exact: true}).click();
  const onBottomRow = async (p: typeof page) => {
    const cell = p.getByRole("button", {name: "ALT FT SAME123", exact: true});
    const cleared = cell.getByText("A030", {exact: true});
    await expect(cleared).toBeVisible();
    const [box, text, mark] = await Promise.all([cell, cleared, p.getByRole("button", {name: "VFR mark SAME123", exact: true})].map(async l => (await l.boundingBox())!));
    expect(text.y).toBeGreaterThan(box.y + box.height / 2);
    expect(text.y + text.height).toBeLessThanOrEqual(box.y + box.height);
    expect(text.x).toBeGreaterThanOrEqual(mark.x + mark.width - 0.5);
    expect(text.x + text.width).toBeLessThanOrEqual(box.x + box.width);
    if (name === "departure with an RFL") {
      const rfl = (await cell.getByText("F070", {exact: true}).boundingBox())!;
      expect(rfl.y + rfl.height).toBeLessThanOrEqual(text.y);
    }
  };
  await onBottomRow(page);
  await onBottomRow(peer);
  await peer.reload();
  await onBottomRow(peer);
  await page.getByTestId("radis-strip-SAME123").screenshot({path: info.outputPath("radis-cleared-altitude.png")});
});

test("in ACTIVE the ALT box stays disabled on the ground without a EuroScope flight plan", async ({context}) => {
  const server = await setup(context);
  Object.assign(server.boards.get(1)!, {bay: "ACTIVE", has_fp: false});
  const page = await context.newPage();
  await page.goto("/visual-tests/airport-session-preview.html");
  await page.getByRole("button", {name: "EKBI", exact: true}).click();
  await expect(page.getByRole("button", {name: "ALT FT SAME123", exact: true})).toBeDisabled();
});

test("in a passive bay the ALT box opens the flight plan on the ground", async ({context}) => {
  await setup(context);
  const page = await context.newPage();
  await page.goto("/visual-tests/airport-session-preview.html");
  await page.getByRole("button", {name: "EKBI", exact: true}).click();
  await expect(page.getByRole("region", {name: "PASSIVE TOP", exact: true}).getByTestId("radis-strip-SAME123")).toBeVisible();
  await page.getByRole("button", {name: "ALT FT SAME123", exact: true}).click();
  await expect(page.getByRole("dialog", {name: "Flight plan · SAME123"})).toBeVisible();
  await expect(page.getByRole("textbox", {name: "Cleared altitude (feet)", exact: true})).toHaveCount(0);
});

test("paper proportions and bay icons survive resizing", async ({context}, info) => {
  await setup(context);
  const page = await context.newPage();
  await page.goto("/visual-tests/airport-session-preview.html");
  await page.getByRole("button", {name: "EKBI", exact: true}).click();
  for (const [width, height] of [[1920,1080], [1280,1024]]) {
    await page.setViewportSize({width, height});
    const paper = page.getByTestId("radis-strip-SAME123");
    await expect(paper).toBeVisible();
    const box = (await paper.boundingBox())!;
    expect(box.height).toBeLessThanOrEqual(height * .079 + 1);
    expect(box.width / box.height).toBeCloseTo(9, 1);
    await expect(page.locator(".radis-heading-icons img")).toHaveCount(4);
    await page.screenshot({path: info.outputPath(`radis-paper-${width}.png`)});
  }
});

test("bay dialogs retain invalid levels and support keyboard removal and dismissal", async ({context}, info) => {
  const server = await setup(context);
  const page = await context.newPage();
  await page.goto("/visual-tests/airport-session-preview.html");
  await page.getByRole("button", {name: "EKBI", exact: true}).click();
  await page.getByRole("button", {name: "New flight plan", exact: true}).first().click();
  await page.getByRole("textbox", {name: "C/S", exact: true}).fill("TEST1");
  await page.getByRole("textbox", {name: "FL", exact: true}).fill("700");
  await expect(page.getByRole("button", {name: "OK", exact: true})).toBeDisabled();
  await page.screenshot({path: info.outputPath("new.png")});
  await page.keyboard.press("Escape");
  await page.getByRole("button", {name: "Remove SAME123"}).press("Enter");
  await expect(page.getByTestId("radis-strip-SAME123")).toHaveCount(0);
  expect(server.actions[0].type).toBe("strip.remove");
  await page.getByRole("button", {name: "Flight list", exact: true}).last().press("Enter");
  const list = page.getByRole("dialog", {name: "Flight list"});
  await expect(list.locator(":focus")).toHaveCount(1);
  await page.screenshot({path: info.outputPath("list.png")});
  await page.keyboard.press("Escape");
  await expect(list).toBeHidden();
});

test("END/POB fits endurance and persons on board inside its paper cell", async ({context}, info) => {
  const server = await setup(context);
  (server.boards.get(1) as {board_state: {annotations: {endurance_pob: string}}}).board_state.annotations.endurance_pob = "0430/144";
  const page = await context.newPage();
  await page.goto("/visual-tests/airport-session-preview.html");
  await page.getByRole("button", {name: /EKBI/}).click();
  const cell = page.getByRole("button", {name: "END/POB SAME123", exact: true});
  await expect(cell).not.toContainText("0430/144");
  await cell.click();
  await expect(cell).toContainText("0430/144");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  // Measure the rendered text itself: an ellipsis keeps the element's own box inside the cell.
  const fit = await cell.locator("strong").evaluate(el => {
    const range = document.createRange();
    range.selectNodeContents(el);
    return {text: range.getBoundingClientRect().width, box: el.getBoundingClientRect().width};
  });
  expect(fit.text).toBeLessThanOrEqual(fit.box + 0.5);
  await cell.screenshot({path: info.outputPath("radis-end-pob.png")});
  await page.locator("article.radis-strip").first().screenshot({path: info.outputPath("radis-end-pob-strip.png")});
  await cell.click();
  await expect(page.getByRole("dialog")).toBeVisible();
});

test("EKYT arrival point and approach are shared and survive a reload", async ({context}, info) => {
  await setup(context);
  const page = await context.newPage(), peer = await context.newPage();
  const join = async (p: typeof page) => {
    await p.goto("/visual-tests/airport-session-preview.html");
    await p.getByRole("button", {name: /EKYT/}).click();
    await expect(p.getByTestId("radis-strip-SAME123")).toBeVisible();
  };
  await Promise.all([join(page), join(peer)]);
  await page.getByRole("button", {name: "SID/POINT SAME123"}).click();
  const point = page.getByRole("dialog", {name: "Point", exact: true});
  await point.getByLabel("Custom point").fill("TOSVO");
  await expect(point.getByRole("button", {name: "OK"})).toBeDisabled();
  await point.getByLabel("Custom point").fill("VEJLE");
  await point.screenshot({path: info.outputPath("arrival-point.png")});
  await point.getByRole("button", {name: "OK"}).click();
  await expect(peer.getByRole("button", {name: "SID/POINT SAME123"})).toContainText("VEJLE");
  const plan = async (p: typeof page) => {
    await p.getByRole("button", {name: "Arrival flight plan SAME123"}).click();
    return p.getByRole("dialog", {name: /Flight plan/});
  };
  const sheet = await plan(page);
  await expect(sheet.getByRole("button", {name: "OK"})).toBeVisible();
  await expect(sheet.getByRole("button", {name: "STAR", exact: true})).toHaveText("ILS");
  await sheet.getByRole("button", {name: "STAR", exact: true}).click();
  await page.getByRole("button", {name: "RNP", exact: true}).click();
  const other = await plan(peer);
  await expect(other.getByRole("button", {name: "STAR", exact: true})).toHaveText("RNP");
  await other.screenshot({path: info.outputPath("arrival-plan.png")});
  await other.getByRole("button", {name: "OK", exact: true}).click();
  await expect(other).toHaveCount(0);
  await peer.reload();
  const chooser = peer.getByRole("button", {name: /EKYT/});
  const restored = peer.getByTestId("radis-strip-SAME123");
  await expect(chooser.or(restored).first()).toBeVisible();
  if (!await restored.isVisible()) await chooser.click();
  await expect(peer.getByRole("button", {name: "SID/POINT SAME123"})).toContainText("VEJLE");
  await expect((await plan(peer)).getByRole("button", {name: "STAR", exact: true})).toHaveText("RNP");
});

test("the passive split lines up with the runway bay and follows the strips", async ({context, page}) => {
  const server = await setup(context);
  await page.goto("/visual-tests/airport-session-preview.html");
  await page.getByRole("button", {name: "EKBI", exact: true}).click();
  const top = page.getByRole("region", {name: "PASSIVE TOP", exact: true});
  const bottom = page.getByRole("region", {name: "PASSIVE BOTTOM", exact: true});
  const runwayTitle = page.locator(".radis-runway-title");
  await expect(top.getByTestId("radis-strip-SAME123")).toBeVisible();
  const box = async (locator: typeof top) => (await locator.boundingBox())!;
  const overflow = (locator: typeof top) => locator.evaluate(el => el.scrollHeight > el.clientHeight + 1);
  // Default: PASSIVE_BOTTOM starts where the RUNWAY heading starts.
  await expect.poll(async () => Math.abs((await box(bottom)).y - (await box(runwayTitle)).y)).toBeLessThan(2);
  const base = (await box(bottom)).height;
  await page.screenshot({path: test.info().outputPath("radis-passive-default.png")});

  // Dragging the runway separator moves the default split with it.
  const handle = page.getByRole("separator", {name: "Runway area height"});
  await handle.focus();
  for (let i = 0; i < 5; i++) await page.keyboard.press("ArrowUp");
  await expect.poll(async () => Math.abs((await box(bottom)).y - (await box(runwayTitle)).y)).toBeLessThan(2);
  await page.keyboard.press("Home");
  await expect.poll(async () => Math.abs((await box(bottom)).y - (await box(runwayTitle)).y)).toBeLessThan(2);
  for (let i = 0; i < 11; i++) await page.keyboard.press("ArrowUp");
  await expect.poll(async () => Math.abs((await box(bottom)).height - base)).toBeLessThan(2);

  const send = (callsign: string, bay: string, sequence: number) => {
    for (const s of server.sockets) if (s.board.session_id === 1) s.ws.send(JSON.stringify({type: "strip_update", ...strip("EKBI"), id: 100 + sequence, callsign, bay, sequence, board: s.board}));
  };
  // A full PASSIVE_BOTTOM grows into the free space above it, and every strip fits.
  for (let i = 0; i < 6; i++) send(`BOT${i}`, "PASSIVE_BOTTOM", 1000 + i);
  await expect(bottom.getByTestId("radis-strip-BOT5")).toBeVisible();
  await expect.poll(async () => (await box(bottom)).height).toBeGreaterThan(base + 50);
  await expect.poll(() => overflow(bottom)).toBe(false);
  expect(await overflow(top)).toBe(false);
  await page.screenshot({path: test.info().outputPath("radis-passive-bottom-grown.png")});
  const gapInside = async () => {
    const [gap, bay] = await Promise.all([box(bottom.locator(".radis-drop-gap")), box(bottom)]);
    return gap.height > 20 && gap.y >= bay.y - 1 && gap.y + gap.height <= bay.y + bay.height + 1;
  };
  const dragOnto = async (paper: {x: number; y: number; width: number; height: number}) => {
    await expect.poll(() => page.evaluate(() => document.getAnimations().length)).toBe(0);
    const from = await box(top.getByTestId("radis-strip-SAME123").locator(".radis-strip-view"));
    await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2);
    await page.mouse.down();
    await page.mouse.move(from.x + from.width / 2 + 10, from.y + from.height / 2, {steps: 3});
    const approach = paper.y + paper.height * 1.5;
    await page.mouse.move(from.x + from.width / 2 + 10, approach, {steps: 10});
    await page.mouse.move(paper.x + paper.width / 2, approach, {steps: 10});
    await page.mouse.move(paper.x + paper.width / 2, paper.y + paper.height * 0.8, {steps: 5});
    await expect(bottom.locator(".radis-drop-gap")).toHaveCount(1);
    await expect.poll(() => page.evaluate(() => document.getAnimations().length)).toBe(0);
  };
  // A drop after the last strip of the grown PASSIVE_BOTTOM opens its gap in view, and it stays there.
  await dragOnto(await box(bottom.getByTestId("radis-strip-BOT5")));
  expect(await gapInside()).toBe(true);
  await page.waitForTimeout(500);
  expect(await gapInside()).toBe(true);
  const beforeCancel = server.actions.length;
  await page.keyboard.press("Escape");
  await page.mouse.up();
  await expect(bottom.locator(".radis-drop-gap")).toHaveCount(0);
  expect(server.actions.length).toBe(beforeCancel);

  // After the window gets shorter than the grown PASSIVE_BOTTOM, the sections fill the column again.
  const column = page.locator(".radis-right");
  const fill = async () => {
    const heading = await box(page.locator(".radis-right > .radis-bay-title"));
    return Math.abs((await box(top)).height + (await box(bottom)).height - ((await box(column)).height - heading.height));
  };
  await page.setViewportSize({width: 1920, height: 560});
  await expect.poll(fill).toBeLessThan(2);
  expect(await column.evaluate(el => el.scrollHeight <= el.clientHeight + 1)).toBe(true);
  await page.setViewportSize({width: 1920, height: 1080});
  await expect.poll(fill).toBeLessThan(2);
  await expect.poll(() => overflow(bottom)).toBe(false);

  // A full PASSIVE_TOP takes the space PASSIVE_BOTTOM does not need.
  for (let i = 1; i < 6; i++) send(`BOT${i}`, "PASSIVE_TOP", 2000 + i);
  for (let i = 0; i < 6; i++) send(`TOP${i}`, "PASSIVE_TOP", 3000 + i);
  await expect(top.getByTestId("radis-strip-TOP5")).toBeAttached();
  await expect.poll(async () => (await box(bottom)).height).toBeLessThan(base - 50);
  expect(await overflow(bottom)).toBe(false);
  await expect(bottom.getByTestId("radis-strip-BOT0")).toBeVisible();
  await page.screenshot({path: test.info().outputPath("radis-passive-top-grown.png")});
  // PASSIVE_BOTTOM still stacks from the bottom and keeps a spare strip slot.
  const paper = await box(bottom.getByTestId("radis-strip-BOT0"));
  const shrunk = await box(bottom);
  expect(shrunk.y + shrunk.height - (paper.y + paper.height)).toBeLessThan(20);
  expect(shrunk.height).toBeGreaterThan(paper.height * 2);

  // A drop into the shrunk PASSIVE_BOTTOM shows its gap inside the bay.
  await dragOnto(paper);
  expect(await gapInside()).toBe(true);
  const before = server.actions.length;
  await page.mouse.up();
  await expect.poll(() => server.actions.length).toBe(before + 1);
  expect(server.actions.at(-1)).toMatchObject({type: "move", callsign: "SAME123", bay: "PASSIVE_BOTTOM"});
  await expect(bottom.getByTestId("radis-strip-SAME123")).toBeVisible();

  // When both sections overflow, the split goes back to the default.
  for (let i = 6; i < 12; i++) send(`BOT${i}`, "PASSIVE_BOTTOM", 4000 + i);
  await expect(bottom.getByTestId("radis-strip-BOT11")).toBeAttached();
  await expect.poll(async () => Math.abs((await box(bottom)).height - base)).toBeLessThan(2);
  expect(await overflow(top)).toBe(true);
  expect(await overflow(bottom)).toBe(true);
});

test("ACTIVE splits in the middle, stacks its lower section from the bottom and follows the strips", async ({context}) => {
  const server = await setup(context);
  const [a, b] = [await context.newPage(), await context.newPage()];
  for (const page of [a, b]) {
    await page.goto("/visual-tests/airport-session-preview.html");
    await page.getByRole("button", {name: "EKBI", exact: true}).click();
  }
  const top = a.getByRole("region", {name: "ACTIVE", exact: true});
  const bottom = a.getByRole("region", {name: "ACTIVE BOTTOM", exact: true});
  await expect(a.getByTestId("radis-strip-SAME123")).toBeVisible();
  const box = async (locator: typeof top) => (await locator.boundingBox())!;
  const overflow = (locator: typeof top) => locator.evaluate(el => el.scrollHeight > el.clientHeight + 1);
  // Default: the two sections share the ACTIVE area equally, ACTIVE_BOTTOM
  // directly above the RUNWAY heading.
  await expect.poll(async () => Math.abs((await box(top)).height - (await box(bottom)).height)).toBeLessThan(2);
  const half = (await box(bottom)).height;
  const runwayTitle = await box(a.locator(".radis-runway-title"));
  expect(Math.abs((await box(bottom)).y + half - runwayTitle.y)).toBeLessThan(2);
  await a.screenshot({path: test.info().outputPath("radis-active-default.png")});

  // A drop in ACTIVE_BOTTOM lands at its bottom, and the second client and a reload agree.
  const handle = a.getByRole("button", {name: "Remove SAME123", exact: true});
  const [from, to] = [await box(handle), await box(bottom)];
  await a.mouse.move(from.x + from.width / 2, from.y + from.height / 2);
  await a.mouse.down();
  await a.mouse.move(to.x + to.width - 16, to.y + to.height / 2, {steps: 12});
  await expect(bottom).toHaveClass(/is-over/);
  await expect(top).not.toHaveClass(/is-over/);
  await a.mouse.up();
  await expect.poll(() => server.actions.at(-1)).toMatchObject({type: "move", callsign: "SAME123", bay: "ACTIVE_BOTTOM"});
  for (const page of [a, b]) await expect(page.getByRole("region", {name: "ACTIVE BOTTOM", exact: true}).getByTestId("radis-strip-SAME123")).toBeVisible();
  await a.reload();
  const chooser = a.getByRole("button", {name: "EKBI", exact: true});
  const paper = bottom.getByTestId("radis-strip-SAME123");
  await expect(chooser.or(paper).first()).toBeVisible();
  if (await chooser.isVisible()) await chooser.click();
  await expect(paper).toBeVisible();
  await expect.poll(async () => (await box(bottom)).y + (await box(bottom)).height - ((await box(paper)).y + (await box(paper)).height)).toBeLessThan(20);
  await a.screenshot({path: test.info().outputPath("radis-active-bottom-stacked.png")});

  const send = (callsign: string, bay: string, sequence: number) => {
    for (const s of server.sockets) if (s.board.session_id === 1) s.ws.send(JSON.stringify({type: "strip_update", ...strip("EKBI"), id: 100 + sequence, callsign, bay, sequence, board: s.board}));
  };
  // A full ACTIVE_BOTTOM grows into the free space above it, and every strip fits.
  for (let i = 0; i < 5; i++) send(`LOW${i}`, "ACTIVE_BOTTOM", 1000 + i);
  await expect(bottom.getByTestId("radis-strip-LOW4")).toBeVisible();
  await expect.poll(async () => (await box(bottom)).height).toBeGreaterThan(half + 50);
  await expect.poll(() => overflow(bottom)).toBe(false);
  expect(await overflow(top)).toBe(false);
  await a.screenshot({path: test.info().outputPath("radis-active-bottom-grown.png")});

  // A full ACTIVE takes the space ACTIVE_BOTTOM does not need.
  for (let i = 0; i < 5; i++) send(`LOW${i}`, "ACTIVE", 2000 + i);
  for (let i = 0; i < 4; i++) send(`UPP${i}`, "ACTIVE", 3000 + i);
  await expect(top.getByTestId("radis-strip-UPP3")).toBeAttached();
  await expect.poll(async () => (await box(bottom)).height).toBeLessThan(half - 50);
  expect(await overflow(bottom)).toBe(false);
  await expect(paper).toBeVisible();
  await a.screenshot({path: test.info().outputPath("radis-active-top-grown.png")});

  // When both overflow, the split returns to the middle and each section scrolls.
  for (let i = 0; i < 10; i++) send(`OVR${i}`, "ACTIVE_BOTTOM", 4000 + i);
  await expect(bottom.getByTestId("radis-strip-OVR9")).toBeAttached();
  await expect.poll(async () => Math.abs((await box(bottom)).height - half)).toBeLessThan(2);
  expect(await overflow(top)).toBe(true);
  expect(await overflow(bottom)).toBe(true);
});

test("the altitude window offers each airport's levels and shares the pick", async ({context}, info) => {
  const server = await setup(context, true, 3000);
  for (const board of server.boards.values()) Object.assign(board, {cleared_altitude: 5000});
  for (const board of server.boards.values()) Object.assign(board.board_state.annotations, {atd: "1205"});
  const a = await context.newPage(), b = await context.newPage(), other = await context.newPage();
  for (const [page, airport] of [[a, /EKBI/], [b, /EKBI/], [other, /EKYT/]] as const) {
    await page.goto("/visual-tests/airport-session-preview.html");
    await page.getByRole("button", {name: airport}).click();
  }
  const altitude = (page: typeof a) => page.getByRole("button", {name: "ALT FT SAME123", exact: true});
  for (const [page, airport, msa] of [[a, "EKBI", "2300"], [other, "EKYT", "2200"]] as const) {
    await altitude(page).click();
    const dialog = page.getByRole("dialog");
    await expect(dialog.getByRole("button", {name: msa, exact: true})).toBeVisible();
    await expect(dialog.getByRole("button", {name: "FL50", exact: true})).toHaveCSS("background-color", "rgb(27, 255, 22)");
    await expect(dialog.getByRole("button", {name: "FL50", exact: true})).toHaveCSS("font-weight", "600");
    await expect(dialog.getByRole("textbox")).toHaveCSS("border-top-width", "0px");
    // Positions on the 385x407 ALTITUDE SELECTION sheet.
    const sheet = (await dialog.boundingBox())!;
    for (const [name, x, y] of [["FL120", 35, 76], [msa, 146, 217], ["ERASE", 35, 300], ["OK", 255, 300]] as const) {
      const box = (await dialog.getByRole("button", {name, exact: true}).boundingBox())!;
      expect(Math.abs(box.x - sheet.x - x)).toBeLessThan(2.5);
      expect(Math.abs(box.y - sheet.y - y)).toBeLessThan(2.5);
    }
    await dialog.screenshot({path: info.outputPath(`radis-altitude-${airport}.png`)});
  }
  await other.mouse.click(5, 5); // Outside the window.
  await expect(other.getByRole("dialog")).toHaveCount(0);
  await expect(altitude(other)).toContainText("F050");
  await a.getByRole("button", {name: "2300", exact: true}).click();
  await expect(a.getByRole("dialog")).toHaveCount(0);
  await expect(altitude(b)).toContainText("A023");
  await expect(altitude(other)).not.toContainText("A023");
  await b.reload();
  await expect(altitude(b)).toContainText("A023");

  await altitude(a).click();
  await a.getByRole("textbox", {name: "Cleared altitude (feet)", exact: true}).fill("5050");
  await a.getByRole("button", {name: "OK", exact: true}).click();
  await expect(a.getByRole("alert")).toBeVisible();
  await a.getByRole("dialog").screenshot({path: info.outputPath("radis-altitude-refused.png")});
  await a.keyboard.press("Escape");
  await expect(a.getByRole("dialog")).toHaveCount(0);
  await altitude(a).click();
  await a.getByRole("button", {name: "ERASE", exact: true}).click();
  await expect(altitude(b)).not.toContainText("A023");
});

test("the command bar offers settings and VACS calls with their state colours", async ({context}, info) => {
  const server = await setup(context);
  server.controllers.push({callsign: "EKBI_APP", position: "119.250", identifier: "A", section: "APP", owned_sectors: []});
  const idle = {status: "idle", actionable: true, own_client_id: "own", own_position_id: "EKBI_TWR", clients: [{id: "peer", display_name: "EKBI_APP", frequency: "119.250", position_id: "EKBI_APP"}]};
  server.vacs.state = idle;
  const page = await context.newPage();
  await page.goto("/visual-tests/airport-session-preview.html");
  await page.getByRole("button", {name: "EKBI", exact: true}).click();
  const bar = page.getByRole("contentinfo", {name: "RADIS command bar"});
  const settings = bar.getByRole("button", {name: "Settings"});
  const phone = bar.getByRole("button", {name: "VACS voice"});
  await expect(settings).toBeVisible();
  await expect(phone).toHaveCount(0);

  await settings.click();
  const dialog = page.getByRole("dialog", {name: "Settings"});
  await dialog.getByLabel("Mute strip sounds").check();
  await dialog.getByLabel("Enable VACS voice integration").check();
  await page.screenshot({path: info.outputPath("radis-settings.png")});
  await dialog.getByRole("button", {name: "ESC"}).click();
  await expect(settings).toHaveCSS("background-color", "rgb(255, 68, 68)");

  await expect(phone).toBeEnabled();
  await phone.click();
  await page.getByRole("button", {name: "Dial", exact: true}).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect.poll(() => server.vacs.actions).toMatchObject([{action: "dial", client_id: "peer"}]);

  server.vacs.state = {status: "outgoing", actionable: true, call_id: "call-1", label: "EKBI_APP"};
  await expect(phone).toHaveCSS("background-color", "rgb(255, 140, 0)");
  await phone.click();
  await expect.poll(() => server.vacs.actions.at(-1)).toMatchObject({action: "cancel", call_id: "call-1"});

  server.vacs.state = {status: "incoming", actionable: true, call_id: "call-2", label: "EKBI_APP", waiting: 2};
  await expect(phone).toHaveText("2");
  await expect(phone).toHaveCSS("background-color", "rgb(255, 140, 0)");
  await bar.screenshot({path: info.outputPath("radis-vacs-incoming.png")});
  await phone.click({button: "right"});
  await expect.poll(() => server.vacs.actions.at(-1)).toMatchObject({action: "reject", call_id: "call-2"});
  await expect(phone).toBeEnabled();
  await phone.click();
  await expect.poll(() => server.vacs.actions.at(-1)).toMatchObject({action: "answer", call_id: "call-2"});

  server.vacs.state = {status: "connected", actionable: true, call_id: "call-2", label: "EKBI_APP"};
  await expect(phone).toHaveCSS("background-color", "rgb(27, 255, 22)");
  await phone.click();
  await expect.poll(() => server.vacs.actions.at(-1)).toMatchObject({action: "end", call_id: "call-2"});

  // With READ ONLY and both buttons showing, the bar stays on one line and on screen.
  const own = server.sockets.at(-1)!;
  own.ws.send(JSON.stringify({type: "disconnect", board: own.board, read_only: true}));
  await expect(bar.getByText("READ ONLY")).toBeVisible();
  await expect(phone).toBeDisabled();
  for (const [width, height] of [[1920, 1080], [1280, 1024], [1280, 720], [1024, 768]]) {
    await page.setViewportSize({width, height});
    await bar.screenshot({path: info.outputPath(`radis-command-bar-${width}x${height}.png`)});
    const outer = (await bar.boundingBox())!;
    expect(await bar.evaluate(e => e.scrollWidth <= e.clientWidth)).toBe(true);
    expect(await bar.getByText("READ ONLY").evaluate(e => {const range = document.createRange(); range.selectNodeContents(e); return range.getClientRects().length;})).toBe(1);
    for (const control of [phone, settings, bar.locator(".radis-clock")]) {
      const box = (await control.boundingBox())!;
      expect(box.y).toBeGreaterThanOrEqual(outer.y);
      expect(box.y + box.height).toBeLessThanOrEqual(outer.y + outer.height);
      expect(box.x + box.width).toBeLessThanOrEqual(width);
    }
  }

  await settings.click();
  await dialog.getByLabel("Enable VACS voice integration").uncheck();
  await dialog.getByRole("button", {name: "ESC"}).click();
  await expect(phone).toHaveCount(0);
  await expect(settings).toBeVisible();
});
