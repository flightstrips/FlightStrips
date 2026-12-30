import { useEffect, useId, useState, type ReactNode } from "react"
import { Keyboard } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Switch } from "@/components/ui/switch"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { useDialogFocusReturn } from "@/hooks/use-focus-return"
import { useMediaQuery } from "@/hooks/use-media-query"
import { clampGlideDeg, MAX_GLIDE_DEG, MIN_GLIDE_DEG } from "@/lib/glide-path"
import { clampTransitionAltitude, MAX_TRANSITION_ALTITUDE, MIN_TRANSITION_ALTITUDE } from "@/lib/level"
import type { SeparationSettings, ViewerSettings } from "@/lib/settings"
import { cn } from "@/lib/utils"
import type { FinalAirportOption, FinalConfig } from "@/separation/finals"

export type SettingsSection = "playback" | "separation" | "final" | "privacy" | "keyboard" | "credits"

export const SETTINGS_SECTIONS: readonly { id: SettingsSection; label: string }[] = [
  { id: "playback", label: "Playback" },
  { id: "separation", label: "Separation" },
  { id: "final", label: "Final approach" },
  { id: "privacy", label: "Privacy & data" },
  { id: "keyboard", label: "Keyboard" },
  { id: "credits", label: "Credits" },
]

/** Reduced separation on final: sector present (runways known) and the airports it can apply to (runways + traffic). */
export interface FinalApproachInfo {
  available: boolean
  airports: FinalAirportOption[]
}

interface SettingsDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  section: SettingsSection
  onSectionChange: (section: SettingsSection) => void
  settings: ViewerSettings
  onChange: (patch: Partial<ViewerSettings>) => void
  onSeparationChange: (patch: Partial<SeparationSettings>) => void
  /** Absent = no recording open: reduced final shows its parameters without the per-airport list. */
  finalApproach?: FinalApproachInfo
  /** The approach in the final approach view is drawn at the glide path angle (the package has no approach path for it). */
  glidePathAssumed?: boolean
  /** Show the keyboard shortcuts list. */
  onShowShortcuts?: () => void
}

/** Numeric input that commits (clamped) on blur / Enter, so typing "4500" is not clamped on the first keystroke. */
export function NumberField({
  id,
  label,
  value,
  min,
  max,
  step,
  unit,
  decimals,
  clamp,
  describedBy,
  ariaLabel,
  onCommit,
}: {
  id: string
  label: string
  value: number
  min: number
  max: number
  step: number
  unit: string
  /** Fixed decimals to show (the glide path angle); otherwise the number as is. */
  decimals?: number
  /** Overrides the min/max clamp (rounding rules of the setting). */
  clamp?: (n: number) => number
  describedBy?: string
  /** Accessible name when the visible label alone is ambiguous (two "Close margin" fields). */
  ariaLabel?: string
  onCommit: (v: number) => void
}) {
  const show = (v: number) => (decimals === undefined ? String(v) : v.toFixed(decimals))
  const [text, setText] = useState(show(value))
  useEffect(() => setText(decimals === undefined ? String(value) : value.toFixed(decimals)), [value, decimals])
  const commit = () => {
    const n = Number(text.replace(",", "."))
    const next = text.trim() === "" || !Number.isFinite(n) ? value : clamp ? clamp(n) : Math.min(max, Math.max(min, n))
    setText(show(next))
    if (next !== value) onCommit(next)
  }
  return (
    <div className="flex items-center justify-between gap-3">
      <Label htmlFor={id} className="font-normal">
        {label}
      </Label>
      <div className="flex shrink-0 items-center gap-1.5">
        <Input
          id={id}
          type="number"
          inputMode="decimal"
          min={min}
          max={max}
          step={step}
          value={text}
          onChange={(e) => setText(e.target.value)}
          onBlur={commit}
          onKeyDown={(e) => e.key === "Enter" && commit()}
          aria-describedby={describedBy}
          aria-label={ariaLabel}
          className="tabular h-8 w-24 text-right font-mono"
        />
        <span className="w-10 text-xs text-muted-foreground">{unit}</span>
      </div>
    </div>
  )
}

function SwitchRow({ id, label, checked, onChange, hint }: { id: string; label: string; checked: boolean; onChange: (on: boolean) => void; hint?: ReactNode }) {
  return (
    <div className="space-y-1">
      <div className="flex items-center justify-between gap-3">
        <Label htmlFor={id}>{label}</Label>
        <Switch id={id} checked={checked} onCheckedChange={onChange} aria-describedby={hint ? `${id}-hint` : undefined} />
      </div>
      {hint && (
        <p id={`${id}-hint`} className="text-xs text-muted-foreground">
          {hint}
        </p>
      )}
    </div>
  )
}

function CreditLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a href={href} target="_blank" rel="noreferrer" className="text-foreground underline underline-offset-2">
      {children}
    </a>
  )
}

function Section({ title, description, children }: { title: string; description: string; children: ReactNode }) {
  return (
    <div className="space-y-4">
      <div className="space-y-0.5">
        <h3 className="text-sm font-medium">{title}</h3>
        <p className="text-xs text-muted-foreground">{description}</p>
      </div>
      {children}
    </div>
  )
}

/** "Reduced final" settings: global parameters and per-airport on/off + runway subset. */
function ReducedFinal({ settings, onSettings, info }: { settings: SeparationSettings; onSettings: (p: Partial<SeparationSettings>) => void; info?: FinalApproachInfo }) {
  const f = settings.final
  const patch = (p: Partial<FinalConfig>) => onSettings({ final: { ...f, ...p } })
  const setAirport = (icao: string, o: { enabled?: boolean; runways?: string[] }) => {
    const next = { ...f.airports }
    const merged = { ...next[icao], ...o }
    if (merged.enabled !== false) delete merged.enabled
    if (merged.runways === undefined) delete merged.runways
    if (Object.keys(merged).length === 0) delete next[icao]
    else next[icao] = merged
    patch({ airports: next })
  }
  return (
    <fieldset className="space-y-2 border-t pt-3" data-testid="sep-final">
      <legend className="sr-only">Reduced separation on final</legend>
      <div className="flex items-center justify-between gap-3">
        <Label htmlFor="sep-final-on">Reduced final</Label>
        <div className="flex items-center gap-2">
          {info && !info.available && <span className="text-xs text-muted-foreground">Needs sector file</span>}
          <Switch id="sep-final-on" checked={f.enabled} onCheckedChange={(v) => patch({ enabled: v })} />
        </div>
      </div>
      <div className={cn("space-y-2", (!f.enabled || (info && !info.available)) && "opacity-50")}>
        <NumberField id="sep-final-min" label="Final minimum" value={f.minimumNm} min={0.5} max={5} step={0.5} unit="NM" onCommit={(v) => patch({ minimumNm: v })} />
        <NumberField id="sep-final-within" label="Final within" value={f.withinNm} min={1} max={30} step={1} unit="NM" onCommit={(v) => patch({ withinNm: v })} />
        <NumberField id="sep-final-lateral" label="Final lateral" value={f.lateralNm} min={0.1} max={5} step={0.1} unit="NM" onCommit={(v) => patch({ lateralNm: v })} />
        <NumberField id="sep-final-track" label="Final track" value={f.trackToleranceDeg} min={1} max={90} step={1} unit="°" onCommit={(v) => patch({ trackToleranceDeg: v })} />
        <NumberField id="sep-final-height" label="Final below" value={f.maxHeightFt} min={500} max={10000} step={500} unit="ft AAL" onCommit={(v) => patch({ maxHeightFt: v })} />
        {info?.available && f.enabled && (
          <ul className="space-y-1.5 pt-1" aria-label="Reduced final airports">
            {info.airports.length === 0 && <li className="text-xs text-muted-foreground">No airports with runways and traffic.</li>}
            {info.airports.map((a) => {
              const o = f.airports[a.airport]
              const on = o?.enabled !== false
              const selected = o?.runways ?? a.runways
              return (
                <li key={a.airport} className="flex items-start justify-between gap-2">
                  <div className="flex shrink-0 items-center gap-2 pt-1">
                    <Switch size="sm" aria-label={`Reduced final ${a.airport}`} checked={on} onCheckedChange={(v) => setAirport(a.airport, { enabled: v })} />
                    <span className="font-mono text-xs">{a.airport}</span>
                  </div>
                  <ToggleGroup
                    type="multiple"
                    size="sm"
                    disabled={!on}
                    aria-label={`Runways ${a.airport}`}
                    value={selected}
                    onValueChange={(v) => setAirport(a.airport, { runways: v.length === a.runways.length ? undefined : v })}
                    className="h-auto min-w-0 flex-1 flex-wrap justify-end gap-1 rounded-none bg-transparent p-0 data-[size=sm]:h-auto"
                  >
                    {a.runways.map((r) => (
                      <ToggleGroupItem key={r} value={r} className="h-6 rounded-full border px-2 font-mono text-xs data-[size=sm]:px-2 data-[size=sm]:text-xs data-[state=on]:border-transparent data-[state=on]:bg-brand-soft data-[state=on]:text-brand-ink data-[state=on]:shadow-none">
                        {r}
                      </ToggleGroupItem>
                    ))}
                  </ToggleGroup>
                </li>
              )
            })}
          </ul>
        )}
      </div>
    </fieldset>
  )
}

function SeparationSection({ settings: s, onSettings, info }: { settings: SeparationSettings; onSettings: (p: Partial<SeparationSettings>) => void; info?: FinalApproachInfo }) {
  return (
    <Section title="Separation" description="Rules for the automatic scan and the manual separation window. Saved for every recording.">
      <fieldset className="space-y-2">
        <legend className="sr-only">Close margins</legend>
        <NumberField id="sep-margin-nm" label="Close margin" ariaLabel="Close margin in NM" value={s.marginNm} min={0} max={10} step={0.5} unit="NM" onCommit={(v) => onSettings({ marginNm: v })} />
        <NumberField id="sep-margin-ft" label="Close margin" ariaLabel="Close margin in ft" value={s.marginFt} min={0} max={2000} step={100} unit="ft" onCommit={(v) => onSettings({ marginFt: v })} />
        <p className="text-xs text-muted-foreground">Pairs within these margins of the required separation are marked as close.</p>
      </fieldset>
      <fieldset className="space-y-2 border-t pt-3">
        <legend className="sr-only">Aerodrome traffic</legend>
        <SwitchRow id="sep-exclude" label="Exclude aerodrome traffic" checked={s.excludeAerodrome} onChange={(v) => onSettings({ excludeAerodrome: v })} />
        <div className={cn("space-y-2", !s.excludeAerodrome && "opacity-50")}>
          <NumberField id="sep-agl" label="Below" value={s.aerodromeAglFt} min={0} max={10000} step={100} unit="ft AGL" onCommit={(v) => onSettings({ aerodromeAglFt: v })} />
          <NumberField id="sep-radius" label="Within" value={s.aerodromeRadiusNm} min={0} max={30} step={1} unit="NM" onCommit={(v) => onSettings({ aerodromeRadiusNm: v })} />
        </div>
      </fieldset>
      <ReducedFinal settings={s} onSettings={onSettings} info={info} />
    </Section>
  )
}

/** Every preference that is set once and kept: what is used while reviewing stays in the map toolbar's menus. */
export function SettingsDialog({ open, onOpenChange, section, onSectionChange, settings, onChange, onSeparationChange, finalApproach, glidePathAssumed, onShowShortcuts }: SettingsDialogProps) {
  const ids = useId()
  // The sections are a column beside the content from sm up, and a strip above it on phones.
  const wide = useMediaQuery("(min-width: 640px)")
  // Opened from a menu or dialog that has closed since: focus goes back to the toolbar's Settings button, not the page.
  const focusReturn = useDialogFocusReturn(open, "[data-settings-trigger]")
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        // A fixed height from sm up keeps the dialog still while switching sections; it still gives way on short screens.
        className="flex max-h-[min(36rem,calc(100dvh-2rem))] flex-col gap-0 overflow-hidden p-0 sm:h-[min(36rem,calc(100dvh-2rem))] sm:max-w-2xl"
        data-testid="settings-dialog"
        {...focusReturn}
      >
        <DialogHeader className="border-b px-5 py-4">
          <DialogTitle>Settings</DialogTitle>
          <DialogDescription className="sr-only">Viewer preferences, saved in this browser.</DialogDescription>
        </DialogHeader>
        <Tabs
          orientation={wide ? "vertical" : "horizontal"}
          value={section}
          onValueChange={(v) => onSectionChange(v as SettingsSection)}
          className="min-h-0 flex-1 flex-col gap-0 sm:flex-row"
        >
          <TabsList
            aria-label="Settings sections"
            className="h-auto w-full shrink-0 justify-start gap-0.5 overflow-x-auto rounded-none border-b bg-transparent p-2 sm:w-44 sm:flex-col sm:items-stretch sm:border-r sm:border-b-0"
          >
            {SETTINGS_SECTIONS.map((s) => (
              <TabsTrigger
                key={s.id}
                value={s.id}
                className="h-8 flex-none justify-start rounded-md px-2.5 data-active:bg-track data-active:shadow-none"
              >
                {s.label}
              </TabsTrigger>
            ))}
          </TabsList>
          <div className="min-h-0 flex-1 overflow-y-auto px-5 py-4">
            <TabsContent value="playback">
              <Section title="Playback" description="How positions and levels are shown in every view.">
                <div className="space-y-1.5">
                  <Label id={`${ids}-pos`}>Position source</Label>
                  <ToggleGroup
                    type="single"
                    size="sm"
                    className="w-full"
                    aria-labelledby={`${ids}-pos`}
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
                <div className="space-y-1">
                  <NumberField
                    id="transition-altitude"
                    label="Transition altitude"
                    value={settings.transitionAltitude}
                    min={MIN_TRANSITION_ALTITUDE}
                    max={MAX_TRANSITION_ALTITUDE}
                    step={100}
                    unit="ft"
                    clamp={clampTransitionAltitude}
                    describedBy="transition-altitude-hint"
                    onCommit={(transitionAltitude) => onChange({ transitionAltitude })}
                  />
                  <p id="transition-altitude-hint" className="text-xs text-muted-foreground">
                    Levels below it are shown as altitudes, such as A40.
                  </p>
                </div>
              </Section>
            </TabsContent>

            <TabsContent value="separation">
              <SeparationSection settings={settings.separation} onSettings={onSeparationChange} info={finalApproach} />
            </TabsContent>

            <TabsContent value="final">
              <Section title="Final approach" description="Used when the sector package has no approach path for a runway.">
                <div className="space-y-1">
                  <NumberField
                    id="glide-path"
                    label="Glide path angle"
                    value={settings.glidePathDeg}
                    min={MIN_GLIDE_DEG}
                    max={MAX_GLIDE_DEG}
                    step={0.1}
                    unit="°"
                    decimals={1}
                    clamp={clampGlideDeg}
                    describedBy="glide-path-hint"
                    onCommit={(glidePathDeg) => onChange({ glidePathDeg })}
                  />
                  <p id="glide-path-hint" className="text-xs text-muted-foreground">
                    The path is drawn at this angle, 50 ft over the threshold, along the runway centreline. Import the full package .zip to use its
                    approach paths.
                    {glidePathAssumed && " The runway in the final approach view uses this angle now."}
                  </p>
                </div>
              </Section>
            </TabsContent>

            <TabsContent value="privacy">
              <Section title="Privacy & data" description="What the viewer fetches from other services.">
                <SwitchRow
                  id="load-media"
                  label="Load aircraft photos and airline logos"
                  checked={settings.loadMedia}
                  onChange={(loadMedia) => onChange({ loadMedia })}
                  hint="Only the registration or airline code is sent, never the recording."
                />
                <p className="text-xs text-muted-foreground">
                  The Online sectors layer downloads regional VATGlasses data from GitHub while it is on.
                </p>
              </Section>
            </TabsContent>

            <TabsContent value="keyboard">
              <Section title="Keyboard" description="Shortcuts are paused while you type in a field or a menu is open.">
                <SwitchRow
                  id="character-shortcuts"
                  label="Single-key shortcuts"
                  checked={settings.characterShortcuts}
                  onChange={(characterShortcuts) => onChange({ characterShortcuts })}
                  hint="Turn off if you use speech input. Space, arrows and Esc keep working."
                />
                {onShowShortcuts && (
                  <Button variant="outline" size="sm" onClick={onShowShortcuts}>
                    <Keyboard /> Keyboard shortcuts
                  </Button>
                )}
              </Section>
            </TabsContent>

            <TabsContent value="credits">
              <Section title="Credits" description="Work by others that is used in the viewer.">
                <div className="space-y-1">
                  <h4 className="text-sm font-medium">Aircraft icons</h4>
                  <p className="text-xs text-muted-foreground">
                    By <CreditLink href="https://github.com/VATSIM-Radar/vatsim-radar">VATSIM Radar</CreditLink>, licensed under{" "}
                    <CreditLink href="https://creativecommons.org/licenses/by-nc/4.0/">CC BY-NC 4.0</CreditLink>. The icons are
                    recoloured and resized for the map.
                  </p>
                </div>
              </Section>
            </TabsContent>
          </div>
        </Tabs>
      </DialogContent>
    </Dialog>
  )
}
