import {readFileSync} from "node:fs";
import {resolve} from "node:path";
import {describe, expect, it} from "vitest";

import type {AMANFlight, AMANStateEvent} from "@/api/aman";
import {
  buildAMANHoldingLanes,
  buildAMANLanes,
  buildRWYTimelineLanes,
  buildTimelineRange,
  formatAMANClearedAltitude,
  formatGainLoss,
  layoutTimelineMarkers,
  operationalMarkerTimestamp,
  orderAMANFlights,
} from "./presentation";

const golden = JSON.parse(readFileSync(
  resolve(process.cwd(), "../backend/pkg/events/frontend/testdata/aman-state-v1.json"),
  "utf8",
)) as AMANStateEvent;

function flight(id: string, order: number | null, minutes: number): AMANFlight {
  const value = structuredClone(golden.data.flights[0]);
  value.callsign = id;
  value.callsign = id.toUpperCase();
  value.order = order;
  value.slot = value.slot && {
    ...value.slot,
    sequence: order ?? 99,
    time: new Date(Date.UTC(2026, 6, 22, 10, minutes)).toISOString(),
  };
  return value;
}

describe("AMAN presentation model", () => {
  const availableGuidance = {authoritative: true, connected: true, fresh: true};

  it("excludes ground traffic from operational timelines even with a retained slot or forecast", () => {
    const ground = {...flight("ground", 1, 5), lifecycle_state: "planned" as const};
    const airborne = {...flight("airborne", 2, 6), lifecycle_state: "airborne" as const};
    const range = {startMs: Date.UTC(2026, 6, 22, 10), endMs: Date.UTC(2026, 6, 22, 11)};
    expect(operationalMarkerTimestamp(ground)).toBeNull();
    expect(operationalMarkerTimestamp({...ground, slot: null, operational_teta: ground.slot!.time})).toBeNull();
    expect(layoutTimelineMarkers([ground, airborne], range).map(marker => marker.flight.callsign)).toEqual(["AIRBORNE"]);
    expect(buildAMANHoldingLanes([ground, airborne]).flatMap(lane => lane.flights)).toEqual([airborne]);
    const state = {...golden.data, flights: [ground, airborne]};
    expect(buildAMANLanes(state).flatMap(lane => lane.flights)).toEqual([airborne]);
    expect(buildRWYTimelineLanes(state).lanes.flatMap(lane => lane.flights)).toEqual([airborne]);
  });

  it.each([
    [-6001, "L99+"],
    [-5970, "L99+"],
    [-31, "L01"],
    [-30, "L01"],
    [-29, "G00"],
    [-11, "G00"],
    [0, "G00"],
    [29, "G00"],
    [30, "G01"],
    [31, "G01"],
    [5970, "G99+"],
    [6001, "G99+"],
  ])("formats %i signed seconds as %s", (seconds, expected) => {
    expect(formatGainLoss(seconds, availableGuidance)).toBe(expected);
  });

  it.each([
    ["missing", null, availableGuidance],
    ["non-authoritative", 60, {...availableGuidance, authoritative: false}],
  ])("keeps %s guidance unavailable", (_condition, seconds, context) => {
    expect(formatGainLoss(seconds, context)).toBe("Unavailable");
  });

  it.each([
    {...availableGuidance, fresh: false},
    {...availableGuidance, connected: false},
  ])("retains the last known guidance during interruptions", (context) => {
    expect(formatGainLoss(-120, context)).toBe("L02");
  });

  it("uses only backend order/sequence and preserves wire order for ties", () => {
    const flights = [flight("third", 3, 3), flight("first-a", 1, 1), flight("first-b", 1, 2), flight("missing", null, 4)];
    flights[3].slot = null;

    expect(orderAMANFlights(flights).map((value) => value.callsign)).toEqual(["FIRST-A", "FIRST-B", "THIRD", "MISSING"]);
  });

  it("keeps declared, discovered, and unassigned runway groups deterministic", () => {
    const state = structuredClone(golden.data);
    state.runway_groups = [{id: "NORTH"}];
    state.flights = [
      {...flight("south-2", 2, 2), runway_group_id: "SOUTH"},
      {...flight("north", 1, 1), runway_group_id: "NORTH"},
      {...flight("south-1", 1, 1), runway_group_id: "SOUTH"},
      {...flight("none", null, 3), runway_group_id: null, slot: null},
    ];

    expect(buildAMANLanes(state).map((lane) => [lane.id, lane.flights.map((value) => value.callsign)])).toEqual([
      ["NORTH", ["NORTH"]],
      ["SOUTH", ["SOUTH-1", "SOUTH-2"]],
      ["unassigned", ["NONE"]],
    ]);
  });

  it("splits a selected runway timeline into assigned holding lanes without inferring a holding", () => {
    const flights = [
      {...flight("holding-a-2", 2, 2), holding_fix: "ROSBI"},
      {...flight("no-holding", 3, 3), holding_fix: null, route_fact: {...flight("route", 1, 1).route_fact!, fix: "LUGAS"}},
      {...flight("holding-a-1", 1, 1), holding_fix: "ROSBI"},
      {...flight("holding-b", 4, 4), holding_fix: "ERNOV"},
    ];

    expect(buildAMANHoldingLanes(flights)).toEqual([
      {id: "ROSBI", label: "ROSBI", flights: [flights[2], flights[0]]},
      {id: "unassigned", label: "No holding assigned", flights: [flights[1]]},
      {id: "ERNOV", label: "ERNOV", flights: [flights[3]]},
    ]);
  });

  it("uses slot then operational TETA for marker time and never raw TETA", () => {
    const value = flight("frozen", 1, 10);
    value.operational_teta = "2026-07-22T10:11:00.000Z";
    value.raw_teta = "2026-07-22T10:50:00.000Z";
    expect(operationalMarkerTimestamp(value)).toBe(value.slot?.time);
    value.slot = null;
    value.gain_loss_seconds = null;
    expect(operationalMarkerTimestamp(value)).toBe(value.operational_teta);
    value.operational_teta = null;
    expect(operationalMarkerTimestamp(value)).toBeNull();
  });

  it.each([
    {sequence_disposition: "desequenced" as const, expedited: true},
    {sequence_disposition: "desequenced" as const},
    {lifecycle_state: "landed" as const},
    {lifecycle_state: "removed" as const},
  ])("excludes former reservations from timeline lanes and markers: %j", (disposition) => {
    const active = {...flight("active", 1, 10), runway_group_id: "NORTH"};
    const excluded = {...flight("excluded", 1, 10), runway_group_id: "NORTH", ...disposition};
    const state = {...structuredClone(golden.data), runway_groups: [{id: "NORTH"}], active_runway_groups: ["NORTH"], flights: [excluded, active]};

    expect(buildAMANLanes(state)[0].flights).toEqual([active]);
    expect(buildRWYTimelineLanes(state).lanes[0].flights).toEqual([active]);
    expect(buildAMANHoldingLanes(state.flights).flatMap((lane) => lane.flights)).toEqual([active]);
    expect(operationalMarkerTimestamp(excluded)).toBeNull();
    expect(layoutTimelineMarkers(state.flights, buildTimelineRange(state.flights)!).map((marker) => marker.flight)).toEqual([active]);
  });

  it("allocates deterministic collision tracks without changing marker timestamps", () => {
    const flights = [flight("a", 1, 10), flight("b", 2, 10), flight("c", 3, 20)];
    const range = buildTimelineRange(flights)!;
    const markers = layoutTimelineMarkers(flights, range);

    expect(markers.map((marker) => marker.track)).toEqual([0, 1, 0]);
    expect(markers.map((marker) => marker.timestamp)).toEqual(flights.map((value) => value.slot!.time));
  });

  it("clips markers to the local horizon without changing authoritative reading order", () => {
    const range = {startMs: Date.UTC(2026, 6, 22, 10), endMs: Date.UTC(2026, 6, 22, 10, 30)};
    const laterFirst = flight("first", 1, 20);
    const earlierSecond = flight("second", 2, 10);
    const clipped = flight("clipped", 3, 31);

    const markers = layoutTimelineMarkers([earlierSecond, clipped, laterFirst], range);

    expect(markers.map((marker) => marker.flight.callsign)).toEqual(["FIRST", "SECOND"]);
    expect(markers.map((marker) => marker.timestamp)).toEqual([laterFirst.slot!.time, earlierSecond.slot!.time]);
  });

  it("builds a 200-flight replacement presentation without partial lanes", () => {
    const state = structuredClone(golden.data);
    state.runway_groups = [{id: "NORTH"}, {id: "SOUTH"}];
    state.flights = Array.from({length: 200}, (_, index) => ({
      ...flight(`flight-${index}`, index, index % 60),
      runway_group_id: index % 2 === 0 ? "NORTH" : "SOUTH",
    }));

    const lanes = buildAMANLanes(state);
    expect(lanes).toHaveLength(2);
    expect(lanes.flatMap((lane) => lane.flights)).toHaveLength(200);
    expect(new Set(lanes.flatMap((lane) => lane.flights.map((value) => value.callsign))).size).toBe(200);
  });
});

describe("AMAN cleared flight level", () => {
  it("formats the EuroScope CFL like the strips, with approach codes labelled", () => {
    expect(formatAMANClearedAltitude(9000, 5000)).toBe("FL90");
    expect(formatAMANClearedAltitude(5000, 5000)).toBe("5000");
    expect(formatAMANClearedAltitude(1, 5000)).toBe("ILS");
    expect(formatAMANClearedAltitude(2, 5000)).toBe("VIS");
    expect(formatAMANClearedAltitude(undefined, 5000)).toBe("");
    expect(formatAMANClearedAltitude(0, 5000)).toBe("");
  });
});
