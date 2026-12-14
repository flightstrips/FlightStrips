import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import { deleteSector, importSectorFiles, listSectors, saveSector, SectorImportError } from "@/lib/sector-api"
import type { SectorPackage, SectorSummary } from "@/sector/types"

export type SectorImportState =
  | { status: "idle" }
  | { status: "importing"; fileNames: string[] }
  | { status: "done"; pkg: SectorPackage }
  | { status: "error"; fileNames: string[]; code?: string; message: string }

export interface SectorsApi {
  /** null until the first listing resolves; newest first. */
  sectors: SectorSummary[] | null
  listError: string | null
  importState: SectorImportState
  /** Returns the saved package, or undefined on failure/cancel (state explains why). */
  importFiles: (files: File[]) => Promise<SectorPackage | undefined>
  cancelImport: () => void
  dismissImport: () => void
  remove: (id: string) => Promise<boolean>
  refresh: () => Promise<void>
}

const newestFirst = (list: SectorSummary[]) => [...list].sort((a, b) => b.importedAt - a.importedAt)

/** Saved sector packages (IndexedDB via the sector core) plus the import flow. Failures surface as state. */
export function useSectors(onImported?: (pkg: SectorPackage) => void): SectorsApi {
  const [sectors, setSectors] = useState<SectorSummary[] | null>(null)
  const [listError, setListError] = useState<string | null>(null)
  const [importState, setImportState] = useState<SectorImportState>({ status: "idle" })
  const abort = useRef<AbortController | null>(null)
  const cb = useRef(onImported)
  cb.current = onImported
  const alive = useRef(true)

  const refresh = useCallback(async () => {
    try {
      const list = await listSectors()
      if (!alive.current) return
      setSectors(newestFirst(list))
      setListError(null)
    } catch (err) {
      if (!alive.current) return
      // Keep the last known list (null if never loaded): an empty list here would look like "nothing saved".
      setListError(err instanceof Error ? err.message : String(err))
    }
  }, [])

  useEffect(() => {
    alive.current = true
    void refresh()
    return () => {
      alive.current = false
      abort.current?.abort()
    }
  }, [refresh])

  const importFiles = useCallback(
    async (files: File[]) => {
      if (abort.current) {
        // One import at a time.
        toast.info("A sector import is already running. Cancel it first to import other files.")
        return undefined
      }
      const fileNames = files.map((f) => f.name)
      const ctl = new AbortController()
      abort.current = ctl
      setImportState({ status: "importing", fileNames })
      try {
        const pkg = await importSectorFiles(files, ctl.signal)
        if (ctl.signal.aborted) {
          setImportState({ status: "idle" })
          return undefined
        }
        await saveSector(pkg)
        setImportState({ status: "done", pkg })
        await refresh()
        cb.current?.(pkg)
        return pkg
      } catch (err) {
        if (ctl.signal.aborted || (err instanceof DOMException && err.name === "AbortError")) {
          setImportState({ status: "idle" })
        } else {
          const code = err instanceof SectorImportError ? err.code : undefined
          let message = err instanceof Error ? err.message : String(err)
          if (files.length > 0 && files.every((f) => /\.zip$/i.test(f.name))) {
            // A zip is routed here by extension; if it holds no sector files the user may have meant a recording.
            message += " Session recordings must be plain .txt files; a .zip is only accepted when it contains sector files (.sct, .ese, .rwy)."
            toast.error("That .zip could not be used as a sector. Recordings must be plain .txt files.")
          }
          setImportState({ status: "error", fileNames, code, message })
        }
        return undefined
      } finally {
        abort.current = null
      }
    },
    [refresh],
  )

  const cancelImport = useCallback(() => abort.current?.abort(), [])
  const dismissImport = useCallback(() => setImportState({ status: "idle" }), [])

  const remove = useCallback(
    async (id: string) => {
      try {
        await deleteSector(id)
        await refresh()
        return true
      } catch (err) {
        setListError(err instanceof Error ? err.message : String(err))
        return false
      }
    },
    [refresh],
  )

  return useMemo(
    () => ({ sectors, listError, importState, importFiles, cancelImport, dismissImport, remove, refresh }),
    [sectors, listError, importState, importFiles, cancelImport, dismissImport, remove, refresh],
  )
}
