import { Repeat } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Label } from "@/components/ui/label"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Switch } from "@/components/ui/switch"
import { HoldsPanel } from "@/components/HoldsPanel"
import type { HoldsMenu } from "@/components/DisplayMenu"
import type { HoldsModel } from "@/hooks/use-holds"

export interface HoldsUiProps {
  holds: HoldsModel
  openFixes: readonly string[]
  onOpen: (fix: string) => void
}

interface Props {
  ui: HoldsUiProps
  /** Map layer toggle; absent when the attached sector has no hold geometry. */
  layer?: HoldsMenu
}

/** Map-toolbar button: hold fixes of the session (click opens a hold window) and the racetrack layer toggle. */
export function HoldsMenuButton({ ui, layer }: Props) {
  const active = ui.holds.status === "ready" ? ui.holds.snapshots.reduce((n, s) => n + s.aircraft.length, 0) : 0
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="outline" aria-label={active > 0 ? `Holds, ${active} aircraft active` : "Holds"}>
          <Repeat />
          <span className="hidden sm:inline">Holds</span>
          {active > 0 && (
            <span aria-hidden="true" className="tabular -mr-1 rounded-full bg-brand-soft px-1.5 text-[11.5px] leading-[18px] font-medium text-brand-ink">
              {active}
            </span>
          )}
        </Button>
      </PopoverTrigger>
      <PopoverContent side="bottom" align="end" className="max-h-[70dvh] w-80 space-y-3 overflow-y-auto">
        {layer && (
          <div className="flex items-center justify-between gap-2">
            <Label htmlFor="show-holds">Show holds on map</Label>
            <Switch id="show-holds" checked={layer.enabled} onCheckedChange={layer.onEnabledChange} />
          </div>
        )}
        <HoldsPanel holds={ui.holds} openFixes={ui.openFixes} onOpen={ui.onOpen} />
      </PopoverContent>
    </Popover>
  )
}
