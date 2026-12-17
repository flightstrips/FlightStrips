import {closestCenter, pointerWithin, rectIntersection, type ClientRect, type Collision, type CollisionDetection, type DroppableContainer, type UniqueIdentifier} from "@dnd-kit/core";
import {createContext} from "react";
import {RADIS_BAYS} from "./bays";

const isBay = (id: string | number) => RADIS_BAYS.some(bay => bay === id);

/**
 * Whether a strip dropped onto another lands below it: true when the dragged
 * rect's vertical centre (a point, for a zero height) is past the strip's centre.
 */
export function radisDropsBelow(dragged: Pick<ClientRect, "top" | "height">, over: Pick<ClientRect, "top" | "height">) {
  return dragged.top + dragged.height / 2 > over.top + over.height / 2;
}

/**
 * Whether a strip dragged in lands below the strip under the pointer at
 * `pointerY`. The strip is measured where it sits without a landing gap above
 * it, so the gap does not flip sides as the strip shifts down to make room.
 */
export function radisDropsBelowPaper(pointerY: number, paper: Element) {
  const {top, height} = paper.getBoundingClientRect();
  const before = paper.previousElementSibling;
  // In a bottom-anchored bay (PASSIVE_BOTTOM or ACTIVE_BOTTOM) only a gap
  // *after* this paper moves it.
  const panel = paper.parentElement;
  const anchored = panel?.classList.contains("radis-passive_bottom") || panel?.classList.contains("radis-active_bottom");
  const bottom = anchored && panel!.scrollHeight <= panel!.clientHeight;
  const after = paper.nextElementSibling;
  let home = top;
  if (bottom && after?.classList.contains("radis-drop-gap")) home = after.getBoundingClientRect().bottom - height;
  if (!bottom && before?.classList.contains("radis-drop-gap")) home = before.getBoundingClientRect().top;
  return radisDropsBelow({top: pointerY, height: 0}, {top: home, height});
}

/** The strip a dragged strip is over, and whether it will land below it. */
export type RADISDropSide = {over: UniqueIdentifier; below: boolean} | null;
export const RADISDropSideContext = createContext<RADISDropSide>(null);

// The strip whose centre is nearest the pointer, for a pointer resting in the
// gap between two strips. Outside the strips' span the bay itself is the target.
function nearestStripInGap(strips: DroppableContainer[], rects: Map<DroppableContainer["id"], ClientRect>, y: number): Collision[] {
  const measured = strips.flatMap(container => {
    const rect = rects.get(container.id);
    return rect ? [{container, rect}] : [];
  });
  if (!measured.length) return [];
  const top = Math.min(...measured.map(m => m.rect.top));
  const bottom = Math.max(...measured.map(m => m.rect.bottom));
  if (y < top || y > bottom) return [];
  const distance = (rect: ClientRect) => Math.abs(rect.top + rect.height / 2 - y);
  const nearest = measured.reduce((best, candidate) => distance(candidate.rect) < distance(best.rect) ? candidate : best);
  return [{id: nearest.container.id, data: {droppableContainer: nearest.container, value: distance(nearest.rect)}}];
}

// Resolve the visible bay before its strips. A scrolled strip retains a measured
// rectangle beyond its clipping panel and must never capture another bay's drop.
export const radisCollisionDetection: CollisionDetection = args => {
  const panels = args.droppableContainers.filter(c => isBay(c.id) || c.id === "RADIS_REMOVE");
  const panelArgs = {...args, droppableContainers: panels};
  const panelHits = args.pointerCoordinates ? pointerWithin(panelArgs) : rectIntersection(panelArgs);
  const panel = panelHits[0];
  if (!panel || !isBay(panel.id)) return panelHits;

  const bounds = args.droppableRects.get(panel.id);
  const strips = args.droppableContainers.filter(c => {
    if (isBay(c.id) || c.data.current?.radisBay !== panel.id) return false;
    const rect = args.droppableRects.get(c.id);
    return rect && bounds && rect.bottom > bounds.top && rect.top < bounds.bottom;
  });
  const stripArgs = {...args, droppableContainers: strips};
  if (!args.pointerCoordinates) {
    const stripHits = closestCenter(stripArgs);
    return stripHits.length ? stripHits : panelHits;
  }
  const pointerY = args.pointerCoordinates.y;
  const stripHits = pointerWithin(stripArgs);
  const hits = stripHits.length ? stripHits : nearestStripInGap(strips, args.droppableRects, pointerY);
  return hits.length ? hits.map(hit => withLandingSide(hit, pointerY)) : panelHits;
};

// Record on a strip hit which half of that strip the pointer is in, from the
// pointer itself rather than the dragged paper, whose rect can lag behind it.
function withLandingSide(hit: Collision, pointerY: number): Collision {
  const paper = (hit.data?.droppableContainer as DroppableContainer | undefined)?.node.current;
  return paper ? {...hit, data: {...hit.data, radisBelow: radisDropsBelowPaper(pointerY, paper)}} : hit;
}
