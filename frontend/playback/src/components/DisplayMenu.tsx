import { Layers } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Label } from "@/components/ui/label"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Switch } from "@/components/ui/switch"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { useEffect, useState } from "react"
import { Input } from "@/components/ui/input"
import { clampGlideDeg, MAX_GLIDE_DEG, MIN_GLIDE_DEG } from "@/lib/glide-path"
import { clampTransitionAltitude, MAX_TRANSITION_ALTITUDE, MIN_TRANSITION_ALTITUDE } from "@/lib/level"
import type { ViewerSettings } from "@/lib/settings"
import type { ViewMode } from "@/lib/views"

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

/** Numeric input that commits (clamped) on blur / Enter, so typing "4500" is not clamped on the first keystroke. */
function TransitionAltitudeField({ value, onCommit }: { value: number; onCommit: (v: number) => void }) {
  const [text, setText] = useState(String(value))
  useEffect(() => setText(String(value)), [value])
  const commit = () => {
    const n = Number(text)
    const next = text.trim() === "" || !Number.isFinite(n) ? value : clampTransitionAltitude(n)
    setText(String(next))
    if (next !== value) onCommit(next)
  }
  return (
    <div className="flex items-center justify-between gap-2">
      <Label htmlFor="transition-altitude">Transition altitude</Label>
      <div className="flex items-center gap-1.5">
        <Input
          id="transition-altitude"
          type="number"
          inputMode="numeric"
          min={MIN_TRANSITION_ALTITUDE}
          max={MAX_TRANSITION_ALTITUDE}
          step={100}
          value={text}
          onChange={(e) => setText(e.target.value)}
          onBlur={commit}
          onKeyDown={(e) => e.key === "Enter" && commit()}
          className="tabular h-8 w-24 text-right font-mono"
        />
        <span className="text-xs text-muted-foreground">ft</span>
      </div>
    </div>
  )
}

/** Glide path angle for runways the sector package has no approach path for (commits on blur / Enter). */
function GlidePathField({ value, onCommit }: { value: number; onCommit: (v: number) => void }) {
  const [text, setText] = useState(value.toFixed(1))
  useEffect(() => setText(value.toFixed(1)), [value])
  const commit = () => {
    const n = Number(text.replace(",", "."))
    const next = text.trim() === "" || !Number.isFinite(n) ? value : clampGlideDeg(n)
    setText(next.toFixed(1))
    if (next !== value) onCommit(next)
  }
  return (
    <div className="space-y-1">
      <div className="flex items-center justify-between gap-2">
        <Label htmlFor="glide-path">Glide path angle</Label>
        <div className="flex items-center gap-1.5">
          <Input
            id="glide-path"
            type="number"
            inputMode="decimal"
            min={MIN_GLIDE_DEG}
            max={MAX_GLIDE_DEG}
            step={0.1}
            value={text}
            onChange={(e) => setText(e.target.value)}
            onBlur={commit}
            onKeyDown={(e) => e.key === "Enter" && commit()}
            aria-describedby="glide-path-hint"
            className="tabular h-8 w-24 text-right font-mono"
          />
          <span className="text-xs text-muted-foreground">°</span>
        </div>
      </div>
      <p id="glide-path-hint" className="text-xs text-muted-foreground">
        The sector package has no approach path for this runway. The path is drawn at this angle, 50 ft over the threshold, along the
        runway centreline. Import the full package .zip to use its approach paths.
      </p>
    </div>
  )
}

interface DisplayMenuProps {
  settings: ViewerSettings
  onChange: (patch: Partial<ViewerSettings>) => void
  procedures?: ProcedureMenu
  /** The map's own settings (basemap, procedures) are left out in the other views; the final approach view adds its own. */
  view?: ViewMode
  /** Final approach view: the approach on screen is drawn from an assumed glide path, so its angle is offered here. */
  glidePathAssumed?: boolean
}

export function DisplayMenu({ settings, onChange, procedures, view = "map", glidePathAssumed }: DisplayMenuProps) {
  const map = view === "map"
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
          <Label id="pos-mode-label">Position source</Label>
          <ToggleGroup
            type="single"
            size="sm"
            className="w-full"
            aria-labelledby="pos-mode-label"
            value={settings.interpolate ? "interpolated" : "recorded"}
            onValueChange={(v) => v && onChange({ interpolate: v === "interpolated" })}
          >
            <ToggleGroupItem value="recorded" className="flex-1">
              Recorded
            </ToggleGroupItem>
            <ToggleGroupItem value="interpolated" className="flex-1">
              Interpolated
            </ToggleGroupItem>
          </ToggleGroup>
          <p className="text-xs text-muted-foreground">
            {settings.interpolate
              ? "Smoothly estimates positions between reports. Estimated, not logged."
              : "Shows each aircraft at its last logged report. Exactly what was recorded."}
          </p>
        </div>

        {view === "final" && glidePathAssumed && <GlidePathField value={settings.glidePathDeg} onCommit={(v) => onChange({ glidePathDeg: v })} />}

        {map && (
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
        )}

        <TransitionAltitudeField value={settings.transitionAltitude} onCommit={(v) => onChange({ transitionAltitude: v })} />

        <div className="space-y-1">
          <div className="flex items-center justify-between gap-2">
            <Label htmlFor="load-media">Load aircraft photos and airline logos</Label>
            <Switch id="load-media" checked={settings.loadMedia} onCheckedChange={(v) => onChange({ loadMedia: v })} />
          </div>
          <p className="text-xs text-muted-foreground">Only the registration or airline code is sent, never the recording.</p>
        </div>

        {map && procedures && (
          <div className="space-y-1">
            <div className="flex items-center justify-between gap-2">
              <Label htmlFor="show-procedures">Show procedures</Label>
              <Switch id="show-procedures" checked={procedures.enabled} onCheckedChange={procedures.onEnabledChange} />
            </div>
            <p className="text-xs text-muted-foreground">Runways, SIDs and STARs are configured in the Configuration tab.</p>
          </div>
        )}
        {map && <p className="text-xs text-muted-foreground">Right-click the map for trail lines, leader lines and aircraft labels.</p>}
      </PopoverContent>
    </Popover>
  )
}
