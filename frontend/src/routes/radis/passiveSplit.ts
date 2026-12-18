// The height of PASSIVE_BOTTOM, in px. By default its top lines up with the
// ACTIVE/RUNWAY split (`base`). ACTIVE_BOTTOM uses the same rule, with the
// default in the middle of the ACTIVE area. A section whose strips do not fit
// grows into free space in the other one. Each section asks for room for its
// strips and one spare strip slot (`slack`), so a drop gap opened at its end
// stays in view, and a section only gives up space it does not need for that.
// When both fit or both overflow, the split stays at the default.
export interface PassiveSplitInput {
  // The height of PASSIVE_TOP and PASSIVE_BOTTOM together.
  total: number;
  // The height each section's strips need, padding included.
  top: number;
  bottom: number;
  // The default PASSIVE_BOTTOM height: the RUNWAY heading and the RUNWAY bay.
  base: number;
  // The smallest either section may get, so both can still take a drop.
  min: number;
  // The room one more strip takes: its height and its bottom margin.
  slack: number;
}

export function passiveSplit({total, top, bottom, base, min, slack}: PassiveSplitInput): number {
  const floor = Math.min(min, total / 2);
  const clamp = (height: number) => Math.max(floor, Math.min(total - floor, height));
  const split = clamp(base);
  const topRoom = total - split;
  const topNeed = top + slack;
  const bottomNeed = bottom + slack;
  if (bottomNeed > split && topNeed < topRoom) return clamp(Math.min(bottomNeed, total - topNeed));
  if (topNeed > topRoom && bottomNeed < split) return clamp(Math.max(bottomNeed, total - topNeed));
  return split;
}

// The height a bay's strips take, from the top of its first child to the
// bottom margin of its last, plus the bay's padding. The bay's own height is
// not used, so a bay that is larger than its strips still reports their size.
export function contentHeight(bay: HTMLElement): number {
  const style = getComputedStyle(bay);
  const padding = parseFloat(style.paddingTop) + parseFloat(style.paddingBottom);
  const first = bay.firstElementChild;
  const last = bay.lastElementChild;
  if (!first || !last) return padding;
  const margin = parseFloat(getComputedStyle(last).marginBottom) || 0;
  return last.getBoundingClientRect().bottom - first.getBoundingClientRect().top + margin + padding;
}
