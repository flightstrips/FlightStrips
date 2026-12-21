import { useMemo } from "react"
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectSeparator, SelectTrigger, SelectValue } from "@/components/ui/select"
import { cn } from "@/lib/utils"
import { groupedPositions, type OccupancyResult } from "@/stats/occupancy"

/** Position picker: positions grouped per FIR, the recording's own position marked. */
export function PositionSelect({ result, value, recorders, onChange, label, className }: {
  result: OccupancyResult | undefined
  value: string | undefined
  recorders: readonly string[] | undefined
  onChange: (callsign: string) => void
  label: string
  className?: string
}) {
  const groups = useMemo(() => (result ? groupedPositions(result, recorders) : []), [result, recorders])
  return (
    <Select value={value ?? ""} onValueChange={onChange} disabled={!groups.length}>
      <SelectTrigger size="sm" className={cn("font-mono", className)} aria-label={label}>
        <SelectValue placeholder="Position" />
      </SelectTrigger>
      <SelectContent position="popper" align="start" className="max-h-[min(24rem,var(--radix-select-content-available-height))]">
        {groups.map((group, index) => (
          <SelectGroup key={group.fir}>
            {index > 0 && <SelectSeparator />}
            <SelectLabel className="font-sans">{group.fir.length === 2 ? `${group.fir} · other` : group.fir}</SelectLabel>
            {group.positions.map((p) => (
              <SelectItem key={p.callsign} value={p.callsign} className="font-mono">
                {p.callsign}
                {recorders?.includes(p.callsign) ? <span className="font-sans text-xs text-brand-ink">you</span> : null}
              </SelectItem>
            ))}
          </SelectGroup>
        ))}
      </SelectContent>
    </Select>
  )
}
