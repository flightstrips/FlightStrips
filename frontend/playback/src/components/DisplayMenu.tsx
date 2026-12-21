import { Layers } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Label } from "@/components/ui/label"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Switch } from "@/components/ui/switch"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import type { ViewerSettings } from "@/lib/settings"

/** Quick on/off for the Procedures panel (Configuration tab); absent when no sector with procedures is attached. */
export interface ProcedureMenu {
  enabled: boolean
  onEnabledChange: (on: boolean) => void
}

/** Quick on/off for hold racetracks and held-aircraft rings; absent when no attached sector defines holds. */
export interface HoldsMenu {
  enabled: boolean
  onEnabledChange: (on: boolean) => void
}

interface DisplayMenuProps {
  settings: ViewerSettings
  onChange: (patch: Partial<ViewerSettings>) => void
  procedures?: ProcedureMenu
}

/** What the map draws. Preferences that are set once (position source, levels, photos) live in Settings. */
export function DisplayMenu({ settings, onChange, procedures }: DisplayMenuProps) {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="outline" aria-label="Layers">
          <Layers />
          <span className="hidden sm:inline">Layers</span>
        </Button>
      </PopoverTrigger>
      <PopoverContent side="bottom" align="end" className="max-h-[var(--radix-popover-content-available-height)] w-72 space-y-4 overflow-y-auto">
        <div className="space-y-1.5">
          <Label id="basemap-label">Map</Label>
          <ToggleGroup
            type="single"
            size="sm"
            className="w-full"
            aria-labelledby="basemap-label"
            value={settings.basemap}
            onValueChange={(v) => v && onChange({ basemap: v as ViewerSettings["basemap"] })}
          >
            <ToggleGroupItem value="outline" className="flex-1">
              Outline
            </ToggleGroupItem>
            <ToggleGroupItem value="detailed" className="flex-1">
              Detailed
            </ToggleGroupItem>
          </ToggleGroup>
          <div className="flex items-center justify-between gap-2 pt-1">
            <Label htmlFor="place-names">Place names</Label>
            <Switch id="place-names" checked={settings.placeNames} onCheckedChange={(v) => onChange({ placeNames: v })} />
          </div>
          <div className="flex items-center justify-between gap-2 pt-1">
            <Label htmlFor="online-sectors">Online sectors</Label>
            <Switch id="online-sectors" checked={settings.onlineSectors} onCheckedChange={(onlineSectors) => onChange({ onlineSectors })} />
          </div>
          <p className="text-xs text-muted-foreground">
            Uses recorded staffing. Downloads regional <a className="underline" href="https://github.com/vatglasses-project/vatglasses-data" target="_blank" rel="noreferrer">VATGlasses</a> data from GitHub (<a className="underline" href="https://creativecommons.org/licenses/by-nc-sa/4.0/" target="_blank" rel="noreferrer">CC BY-NC-SA 4.0</a>).
          </p>
        </div>

        {procedures && (
          <div className="space-y-1">
            <div className="flex items-center justify-between gap-2">
              <Label htmlFor="show-procedures">Show procedures</Label>
              <Switch id="show-procedures" checked={procedures.enabled} onCheckedChange={procedures.onEnabledChange} />
            </div>
            <p className="text-xs text-muted-foreground">Runways, SIDs and STARs are configured in the Configuration tab.</p>
          </div>
        )}
        <p className="text-xs text-muted-foreground">Right-click the map for trail lines, leader lines and aircraft labels.</p>
      </PopoverContent>
    </Popover>
  )
}
