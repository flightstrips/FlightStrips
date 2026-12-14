import { Loader2 } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger } from "@/components/ui/select"
import type { SectorSummary } from "@/sector/types"

const NONE = "__none__"

interface SectorPickerProps {
  /** Saved packages, newest first; null while loading. */
  sectors: SectorSummary[] | null
  /** Attached package id ("" / undefined = none). */
  attachedId: string | undefined
  onAttach: (id: string) => void
  /** The attached package is being read. */
  loading?: boolean
  /** Go to the Library to import a package. */
  onImport: () => void
}

/** Top of the Configuration tab: which sector package the open session uses. Import and delete live in the Library. */
export function SectorPicker({ sectors, attachedId, onAttach, loading, onImport }: SectorPickerProps) {
  if (sectors && sectors.length === 0) {
    return (
      <div className="space-y-2 rounded-lg border border-dashed px-3 py-3">
        <p className="text-sm font-medium">No sector imported</p>
        <p className="text-xs text-muted-foreground">Import a sector package to configure runways, SIDs and STARs. Until then they come from filed routes.</p>
        <Button size="sm" variant="outline" onClick={onImport}>
          Import a sector
        </Button>
      </div>
    )
  }
  const value = attachedId && sectors?.some((s) => s.id === attachedId) ? attachedId : NONE
  const current = sectors?.find((s) => s.id === value)
  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between gap-2">
        <Label htmlFor="sector-picker" className="text-[12.5px] font-[450] text-muted-foreground">
          Sector
        </Label>
        {loading && <Loader2 className="size-3.5 animate-spin text-muted-foreground" aria-label="Loading sector" />}
      </div>
      <div className="flex items-center gap-2">
        <Select value={value} onValueChange={(v) => onAttach(v === NONE ? "" : v)} disabled={!sectors}>
          <SelectTrigger
            id="sector-picker"
            aria-label="Sector for this session"
            className="h-auto min-w-0 flex-1 py-1.5 text-left data-[size=default]:h-auto"
          >
            {/* Two fixed lines (name, details) so a long package name never grows the trigger. */}
            {!sectors ? (
              <TwoLine title="Loading…" />
            ) : current ? (
              <TwoLine title={current.name} detail={sectorDetail(current)} />
            ) : (
              <TwoLine title="No sector" detail="Filed routes only" />
            )}
          </SelectTrigger>
          <SelectContent position="popper" align="start" className="w-(--radix-select-trigger-width) max-w-[calc(100vw-2rem)]">
            <SelectItem value={NONE} className="*:[span]:last:min-w-0">
              <TwoLine title="No sector" detail="Filed routes only" />
            </SelectItem>
            {sectors?.map((s) => (
              <SelectItem key={s.id} value={s.id} className="*:[span]:last:min-w-0">
                <TwoLine title={s.name} detail={sectorDetail(s)} />
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Button size="sm" variant="ghost" onClick={onImport}>
          Manage
        </Button>
      </div>
    </div>
  )
}

function sectorDetail(s: SectorSummary): string {
  const parts = [s.airac ? `AIRAC ${s.airac}` : undefined, `${s.airports.length} airport${s.airports.length === 1 ? "" : "s"}`]
  return parts.filter(Boolean).join(" · ")
}

function TwoLine({ title, detail }: { title: string; detail?: string }) {
  return (
    <span className="flex min-w-0 flex-1 flex-col text-left leading-tight">
      <span className="truncate text-[13px] text-foreground" title={title}>
        {title}
      </span>
      {detail && <span className="tabular truncate text-[11.5px] text-muted-foreground">{detail}</span>}
    </span>
  )
}
