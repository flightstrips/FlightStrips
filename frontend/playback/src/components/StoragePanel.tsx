import { useCallback, useEffect, useState } from "react"
import { HardDrive } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Progress } from "@/components/ui/progress"
import { formatBytes } from "@/lib/format"
import { readStorageStatus, requestPersistence, type StorageStatus } from "@/lib/storage-status"

interface StoragePanelProps {
  /** Bump to re-read usage after the library changes. */
  refreshKey?: number
  /** Outcome of the automatic request made after the first save (null = none made). */
  autoResult?: boolean | null
  /** Render even when there is nothing to warn about (diagnostics). */
  always?: boolean
  /** Anything is saved in the library. Without saved data, best-effort storage is nothing to warn about yet. */
  hasSavedData?: boolean
}

/** Usage share above which the panel always shows. */
const HIGH_USAGE = 0.8

const highUsage = (s: StorageStatus) => s.usage !== undefined && !!s.quota && s.usage / s.quota >= HIGH_USAGE

/** The panel only speaks up when saved data is at risk: storage is best-effort, or nearly full. */
export function storageNeedsAttention(status: StorageStatus): boolean {
  if (!status.supported) return false
  return highUsage(status) || status.persisted === false
}

export function StoragePanel({ refreshKey = 0, autoResult = null, always = false, hasSavedData = true }: StoragePanelProps) {
  const [status, setStatus] = useState<StorageStatus | null>(null)
  const [asking, setAsking] = useState(false)
  // Once shown it stays for this mount, so a granted request confirms itself instead of the panel vanishing under the pointer.
  const [latched, setLatched] = useState(false)
  const attention = !!status && storageNeedsAttention(status) && (hasSavedData || highUsage(status))
  useEffect(() => {
    if (attention) setLatched(true)
  }, [attention])

  const refresh = useCallback(async () => setStatus(await readStorageStatus()), [])

  useEffect(() => {
    void refresh()
  }, [refresh, refreshKey])

  const ask = async () => {
    setAsking(true)
    const result = await requestPersistence()
    setAsking(false)
    await refresh()
    if (result === true) toast.success("Storage is now persistent. The browser will not clear saved sessions automatically.")
    else if (result === false)
      toast.warning("The browser declined persistent storage. Saved sessions may be cleared if the device runs low on space.")
    else toast.error("This browser does not support persistent storage requests.")
  }

  if (!status || !(always || attention || latched)) return null
  const pct = status.usage !== undefined && status.quota ? Math.min(100, (status.usage / status.quota) * 100) : null

  return (
    <section aria-label="Browser storage" className="space-y-2 rounded-xl border bg-muted p-3.5">
      <div className="flex items-center gap-2">
        <HardDrive className="size-4 text-muted-foreground" aria-hidden="true" />
        <h3 className="text-[13.5px] font-medium">Browser storage</h3>
      </div>
      {!status.supported ? (
        <p className="text-xs text-muted-foreground">
          This browser does not report storage status. Saving still works until the browser’s limit is reached.
        </p>
      ) : (
        <>
          {pct !== null && (
            <div className="space-y-1">
              <Progress value={pct} aria-label="Storage used" />
              <p className="tabular text-xs text-muted-foreground">
                {formatBytes(status.usage)} used of about {formatBytes(status.quota)} available to this site
              </p>
            </div>
          )}
          <p className="text-xs" data-testid="persist-status">
            {status.persisted === true ? (
              <span>Persistent: saved sessions are protected from automatic clean-up.</span>
            ) : status.persisted === false ? (
              <span className="text-muted-foreground">Best-effort: the browser may clear saved sessions when space runs low.
                {autoResult === false && " The browser declined the automatic request; you can retry below."}
              </span>
            ) : (
              <span className="text-muted-foreground">Persistence status unknown.</span>
            )}
          </p>
          {status.persisted !== true && (
            <Button size="sm" variant="outline" onClick={ask} disabled={asking}>
              {asking ? "Requesting…" : autoResult === false ? "Retry persistent storage request" : "Request persistent storage"}
            </Button>
          )}
        </>
      )}
    </section>
  )
}
