import { Repeat } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { HoldsPanel } from "@/components/HoldsPanel"
import { MenuChevron } from "@/components/MenuChevron"
import { PANEL_LABEL_CLASS } from "@/hooks/use-toolbar-fit"
import type { HoldsModel } from "@/hooks/use-holds"

export interface HoldsUiProps {
  holds: HoldsModel
  openFixes: readonly string[]
  onOpen: (fix: string) => void
}

interface Props {
  ui: HoldsUiProps
}

/** Map-toolbar button: hold fixes of the session (click opens a hold window). The racetracks on the map are a layer in Layers. */
export function HoldsMenuButton({ ui }: Props) {
  const active = ui.holds.status === "ready" ? ui.holds.snapshots.reduce((n, s) => n + s.aircraft.length, 0) : 0
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="outline" aria-label={active > 0 ? `Holds, ${active} aircraft active` : "Holds"}>
          <Repeat />
          <span className={PANEL_LABEL_CLASS}>Holds</span>
          {active > 0 && (
            <span aria-hidden="true" className="tabular rounded-full bg-brand-soft px-1.5 text-[11.5px] leading-[18px] font-medium text-brand-ink">
              {active}
            </span>
          )}
          <MenuChevron />
        </Button>
      </PopoverTrigger>
      <PopoverContent side="bottom" align="end" className="max-h-[70dvh] w-80 space-y-3 overflow-y-auto">
        <HoldsPanel holds={ui.holds} openFixes={ui.openFixes} onOpen={ui.onOpen} />
      </PopoverContent>
    </Popover>
  )
}
