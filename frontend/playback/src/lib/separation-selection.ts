/**
 * Manual separation selection (a set of track ids, kept in click order), separate from the single "selected
 * aircraft" of the card. A modifier-click toggles an aircraft; the first one added while another aircraft is
 * selected pairs it with that aircraft, so click + Ctrl-click gives a pair.
 */
export function toggleInSelection(current: readonly string[], id: string, selectedId: string | null): string[] {
  if (current.includes(id)) return current.filter((x) => x !== id)
  const base = current.length === 0 && selectedId && selectedId !== id ? [selectedId] : current
  return [...base, id]
}

/** True for the click modifiers that add to the separation selection. */
export const isSelectionModifier = (e: { ctrlKey: boolean; metaKey: boolean; shiftKey: boolean }) => e.ctrlKey || e.metaKey || e.shiftKey
