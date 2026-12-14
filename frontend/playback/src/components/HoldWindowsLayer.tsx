import { HoldWindow, HOLD_WINDOW_WIDTH } from "@/components/HoldWindow"
import type { HoldWindowsApi } from "@/hooks/use-hold-windows"
import type { HoldDefinition, HoldSnapshot } from "@/lib/holds-api"
import { loadHoldPosition, type WindowPos } from "@/lib/hold-positions"

interface Props {
  windows: HoldWindowsApi
  snapshots: readonly HoldSnapshot[]
  /** Sector hold definitions (fallback level bands for a fix with no active snapshot). */
  definitions: readonly HoldDefinition[]
  selectedId: string | null
  onSelect: (trackId: string) => void
}

function defaultPos(index: number): WindowPos {
  const vw = typeof window === "undefined" ? 1280 : window.innerWidth
  return { x: Math.max(8, vw - HOLD_WINDOW_WIDTH - 72 - index * 28), y: 72 + index * 28 }
}

/** Renders every open hold window; the later in `windows.order`, the higher it stacks. */
export function HoldWindowsLayer({ windows, snapshots, definitions, selectedId, onSelect }: Props) {
  if (windows.order.length === 0) return null
  return (
    <div className="pointer-events-none fixed inset-0 z-30" aria-label="Hold windows" role="group">
      {windows.order.map((fix, i) => (
        <HoldWindow
          key={fix}
          fix={fix}
          snapshot={snapshots.find((s) => s.fix === fix)}
          fallbackDefinitions={definitions.filter((d) => d.fix === fix)}
          selectedId={selectedId}
          onSelect={onSelect}
          onClose={() => windows.close(fix)}
          onRaise={() => windows.raise(fix)}
          zIndex={i + 1}
          initialPos={loadHoldPosition(fix) ?? defaultPos(i)}
        />
      ))}
    </div>
  )
}
