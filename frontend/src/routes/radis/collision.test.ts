import {describe, expect, it} from "vitest";
import type {CollisionDetection} from "@dnd-kit/core";
import {radisCollisionDetection, radisDropsBelow, radisDropsBelowPaper} from "./collision";

type Args = Parameters<CollisionDetection>[0];
function fixture(pointerCoordinates: Args["pointerCoordinates"] = {x: 100, y: 350}): Args {
  const rect = (top: number, height: number) => ({top, bottom: top + height, left: 0, right: 400, width: 400, height});
  const panels = [["ACTIVE", rect(0, 300)], ["RUNWAY", rect(300, 200)], ["RADIS_REMOVE", rect(500, 50)]] as const;
  const strips = [["HIDDEN_ACTIVE", rect(300, 100), "ACTIVE"], ["VISIBLE_RUNWAY", rect(300, 100), "RUNWAY"], ["SCROLLED_RUNWAY", rect(200, 100), "RUNWAY"]] as const;
  return {
    active: {id: "DRAGGED", data: {current: {}}, rect: {current: {initial: null, translated: null}}},
    collisionRect: rect(320, 80), pointerCoordinates,
    droppableRects: new Map([...panels.map(([id, r]) => [id, r] as const), ...strips.map(([id, r]) => [id, r] as const)]),
    droppableContainers: [...panels.map(([id, r]) => ({id, key: id, disabled: false, node: {current: null}, rect: {current: r}, data: {current: {}}})), ...strips.map(([id, r, bay]) => ({id, key: id, disabled: false, node: {current: null}, rect: {current: r}, data: {current: {radisBay: bay}}}))],
  };
}

describe("RADIS drops across independently scrolling bays", () => {
  it("ignores an ACTIVE strip clipped behind RUNWAY", () => {
    expect(radisCollisionDetection(fixture())[0]?.id).toBe("VISIBLE_RUNWAY");
  });
  it("targets the empty runway area without snapping into the active bay", () => {
    expect(radisCollisionDetection(fixture({x: 100, y: 450}))[0]?.id).toBe("RUNWAY");
  });
  it("ignores clipped strips when resolving a keyboard drop", () => {
    expect(radisCollisionDetection(fixture(null))[0]?.id).toBe("VISIBLE_RUNWAY");
  });
  it("keeps the delete target reachable", () => {
    expect(radisCollisionDetection(fixture({x: 100, y: 525}))[0]?.id).toBe("RADIS_REMOVE");
  });
});

function stackedBay(y: number): Args {
  const rect = (top: number, height: number) => ({top, bottom: top + height, left: 0, right: 400, width: 400, height});
  const container = (id: string, r: ReturnType<typeof rect>, radisBay?: string) => ({id, key: id, disabled: false, node: {current: null}, rect: {current: r}, data: {current: radisBay ? {radisBay} : {}}});
  const bay = rect(0, 300), upper = rect(10, 80), lower = rect(96, 80);
  return {
    active: {id: "DRAGGED", data: {current: {}}, rect: {current: {initial: null, translated: null}}},
    collisionRect: rect(y - 40, 80), pointerCoordinates: {x: 100, y},
    droppableRects: new Map([["ACTIVE", bay], ["UPPER", upper], ["LOWER", lower]]),
    droppableContainers: [container("ACTIVE", bay), container("UPPER", upper, "ACTIVE"), container("LOWER", lower, "ACTIVE")],
  } as unknown as Args;
}

describe("RADIS drops between strips", () => {
  it("snaps a pointer in the gap between two strips to the nearer one", () => {
    expect(radisCollisionDetection(stackedBay(94))[0]?.id).toBe("LOWER");
    expect(radisCollisionDetection(stackedBay(91))[0]?.id).toBe("UPPER");
  });
  it("still targets the bay below the last strip", () => {
    expect(radisCollisionDetection(stackedBay(250))[0]?.id).toBe("ACTIVE");
  });
  it("lands below a strip once the pointer passes its centre", () => {
    expect(radisDropsBelow({top: 20, height: 80}, {top: 0, height: 80})).toBe(true);
    expect(radisDropsBelow({top: -20, height: 80}, {top: 0, height: 80})).toBe(false);
  });
});

it.each(["radis-passive_bottom", "radis-active_bottom"])("keeps the landing side stable above and below bottom-anchored paper in %s", bay => {
  const gap = {classList: new Set<string>(), getBoundingClientRect: () => ({top: 230, bottom: 394})};
  const paper = {
    parentElement: {clientHeight: 450, scrollHeight: 450, classList: {contains: (name: string) => name === bay}},
    previousElementSibling: {...gap, classList: {contains: () => true}},
    getBoundingClientRect: () => ({top: 314, height: 80}),
  };
  expect(radisDropsBelowPaper(330, paper as unknown as Element)).toBe(false);
  const overflow = {...paper, parentElement: {...paper.parentElement, scrollHeight: 550}};
  expect(radisDropsBelowPaper(330, overflow as unknown as Element)).toBe(true);
  const shifted = {...paper, previousElementSibling: null, nextElementSibling: paper.previousElementSibling,
    getBoundingClientRect: () => ({top: 230, height: 80})};
  expect(radisDropsBelowPaper(330, shifted as unknown as Element)).toBe(false);
  expect(radisDropsBelowPaper(370, shifted as unknown as Element)).toBe(true);
});
