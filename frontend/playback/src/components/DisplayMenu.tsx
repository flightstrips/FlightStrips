import type { ReactNode } from "react"
import { Layers } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Label } from "@/components/ui/label"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectSeparator, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { LEADER_OPTIONS, TRAIL_OPTIONS, type LabelMode, type LeaderSettings, type ViewerSettings } from "@/lib/settings"
import type { ViewMode } from "@/lib/views"

/** A map layer that is only offered when the session can draw it. */
export interface LayerToggle {
  enabled: boolean
  onEnabledChange: (on: boolean) => void
}

/** Quick on/off for the Procedures panel (Configuration tab); absent when no sector with procedures is attached. */
export type ProcedureMenu = LayerToggle

/** Quick on/off for hold racetracks and held-aircraft rings; absent when no attached sector defines holds. */
export type HoldsMenu = LayerToggle

/** Outline of the separation scope position's airspace; absent while no scope position with airspace is chosen. */
export interface AirspaceMenu extends LayerToggle {
  /** The scope position, e.g. "EKCH_APP". */
  label?: string
}

export const LABEL_OPTIONS: { value: LabelMode; label: string }[] = [
  { value: "off", label: "Off" },
  { value: "callsign", label: "Callsign" },
  { value: "full", label: "Full" },
]

export const leaderText = (l: LeaderSettings) => (l.length === 0 ? "Off" : l.unit === "nm" ? `${l.length} NM` : `${l.length} min`)
export const leaderKey = (l: LeaderSettings) => (l.length === 0 ? "off" : `${l.unit}:${l.length}`)
export const parseLeader = (key: string, current: LeaderSettings): LeaderSettings => {
  if (key === "off") return { unit: current.unit, length: 0 }
  const [unit, n] = key.split(":")
  return { unit: unit === "min" ? "min" : "nm", length: Number(n) }
}

interface DisplayMenuProps {
  settings: ViewerSettings
  onChange: (patch: Partial<ViewerSettings>) => void
  procedures?: ProcedureMenu
  holds?: HoldsMenu
  airspace?: AirspaceMenu
  /** The final approach view draws traffic only: the map's overlays and base map are left out there. */
  view?: ViewMode
  /** Controlled open state (the map's right-click menu opens Layers); uncontrolled when absent. */
  open?: boolean
  onOpenChange?: (open: boolean) => void
}

function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section aria-label={title} className="space-y-2 border-t pt-3 first:border-t-0 first:pt-0">
      <h3 className="text-xs font-medium text-muted-foreground">{title}</h3>
      {children}
    </section>
  )
}

function SwitchRow({ id, label, detail, checked, onChange, hint }: { id: string; label: string; detail?: string; checked: boolean; onChange: (on: boolean) => void; hint?: ReactNode }) {
  return (
    <div className="space-y-1">
      <div className="flex items-center justify-between gap-2">
        <Label htmlFor={id} className="min-w-0">
          {label}
          {detail && " "}
          {detail && <span className="truncate font-mono text-xs font-normal text-muted-foreground">{detail}</span>}
        </Label>
        <Switch id={id} checked={checked} onCheckedChange={onChange} />
      </div>
      {hint && <p className="text-xs text-muted-foreground">{hint}</p>}
    </div>
  )
}

function SelectRow({ id, label, children }: { id: string; label: string; children: ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-2">
      <Label htmlFor={id}>{label}</Label>
      {children}
    </div>
  )
}

/** Everything the map draws, in one place. Preferences that are set once (position source, levels, photos) live in Settings. */
export function DisplayMenu({ settings, onChange, procedures, holds, airspace, view = "map", open, onOpenChange }: DisplayMenuProps) {
  const map = view === "map"
  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger asChild>
        <Button variant="outline" aria-label="Layers">
          <Layers />
          <span className="hidden sm:inline">Layers</span>
        </Button>
      </PopoverTrigger>
      <PopoverContent
        side="bottom"
        align="end"
        className="max-h-[var(--radix-popover-content-available-height)] w-80 gap-3 overflow-y-auto"
        data-testid="layers-menu"
      >
        <Group title="Traffic">
          <SelectRow id="layer-trail" label="Trail lines">
            <Select value={String(settings.trailSeconds)} onValueChange={(v) => onChange({ trailSeconds: Number(v) })}>
              <SelectTrigger id="layer-trail" size="sm" className="w-28">
                <SelectValue />
              </SelectTrigger>
              <SelectContent position="popper" align="end">
                {TRAIL_OPTIONS.map((o) => (
                  <SelectItem key={o.value} value={String(o.value)}>
                    {o.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </SelectRow>
          {map && (
            <>
              <SelectRow id="layer-leader" label="Leader lines">
                <Select value={leaderKey(settings.leader)} onValueChange={(v) => onChange({ leader: parseLeader(v, settings.leader) })}>
                  <SelectTrigger id="layer-leader" size="sm" className="w-28">
                    <SelectValue>{leaderText(settings.leader)}</SelectValue>
                  </SelectTrigger>
                  <SelectContent position="popper" align="end">
                    <SelectItem value="off">Off</SelectItem>
                    <SelectSeparator />
                    <SelectGroup>
                      <SelectLabel>Distance</SelectLabel>
                      {LEADER_OPTIONS.nm.map((n) => (
                        <SelectItem key={`nm${n}`} value={`nm:${n}`}>
                          {n} NM
                        </SelectItem>
                      ))}
                    </SelectGroup>
                    <SelectSeparator />
                    <SelectGroup>
                      <SelectLabel>Time at ground speed</SelectLabel>
                      {LEADER_OPTIONS.min.map((n) => (
                        <SelectItem key={`min${n}`} value={`min:${n}`}>
                          {n} min
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
              </SelectRow>
              <div className="flex items-center justify-between gap-2">
                <Label id="layer-labels">Labels</Label>
                <ToggleGroup
                  type="single"
                  size="sm"
                  aria-labelledby="layer-labels"
                  value={settings.labels}
                  onValueChange={(v) => v && onChange({ labels: v as LabelMode })}
                >
                  {LABEL_OPTIONS.map((o) => (
                    <ToggleGroupItem key={o.value} value={o.value} className="px-2.5">
                      {o.label}
                    </ToggleGroupItem>
                  ))}
                </ToggleGroup>
              </div>
              <SwitchRow id="layer-level-off" label="Level-off arc" checked={settings.levelOffArc} onChange={(levelOffArc) => onChange({ levelOffArc })} />
            </>
          )}
        </Group>

        {map ? (
          <>
            <Group title="Overlays">
              {holds && <SwitchRow id="show-holds" label="Holds" checked={holds.enabled} onChange={holds.onEnabledChange} />}
              {procedures && (
                <SwitchRow
                  id="show-procedures"
                  label="Procedures"
                  checked={procedures.enabled}
                  onChange={procedures.onEnabledChange}
                  hint="Runways, SIDs and STARs are chosen in the Configuration tab."
                />
              )}
              <SwitchRow
                id="online-sectors"
                label="Online sectors"
                checked={settings.onlineSectors}
                onChange={(onlineSectors) => onChange({ onlineSectors })}
                hint={
                  <>
                    Uses recorded staffing. Downloads regional{" "}
                    <a className="underline" href="https://github.com/vatglasses-project/vatglasses-data" target="_blank" rel="noreferrer">
                      VATGlasses
                    </a>{" "}
                    data from GitHub (
                    <a className="underline" href="https://creativecommons.org/licenses/by-nc-sa/4.0/" target="_blank" rel="noreferrer">
                      CC BY-NC-SA 4.0
                    </a>
                    ).
                  </>
                }
              />
              {airspace && (
                <SwitchRow
                  id="show-airspace"
                  label="Scope airspace"
                  detail={airspace.label}
                  checked={airspace.enabled}
                  onChange={airspace.onEnabledChange}
                  hint="The separation scope position's airspace at the playback time."
                />
              )}
            </Group>

            <Group title="Base map">
              <ToggleGroup
                type="single"
                size="sm"
                className="w-full"
                aria-label="Base map"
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
              <SwitchRow id="place-names" label="Place names" checked={settings.placeNames} onChange={(placeNames) => onChange({ placeNames })} />
            </Group>
          </>
        ) : (
          <p className="text-xs text-muted-foreground">Overlays and the base map are in the Map view.</p>
        )}
      </PopoverContent>
    </Popover>
  )
}
