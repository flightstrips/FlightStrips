import { useEffect, useRef, useState } from "react"

const hasFiles = (e: DragEvent) => Array.from(e.dataTransfer?.types ?? []).includes("Files")

/** Accepted recording names; matches the file picker. */
export const isRecordingFile = (file: File) => /\.(txt|log)$/i.test(file.name)

/**
 * Sector package files: EuroScope .sct / .ese / .rwy, a .zip of them, or the Ground Radar plugin's settings file
 * (approach paths), which is a .txt but never a recording.
 */
export const isSectorFile = (file: File) => /\.(sct2?|ese|rwy|zip)$/i.test(file.name) || /^GRpluginSettings(Local)?\.txt$/i.test(file.name)

export interface DropClassification {
  /** The first dropped recording, if any. */
  recording?: File
  /** Further dropped recordings (only the first is imported). */
  extraRecordings: File[]
  /** Every dropped sector file (.sct/.ese/.rwy/.zip). */
  sector: File[]
  /** Anything else. */
  other: File[]
}

/**
 * Routes dropped files. If the drop contains any sector file, only the sector files are used (sector import) and the
 * rest is ignored; otherwise the first .txt/.log is the recording and the rest is ignored.
 */
export function classifyDrop(files: readonly File[]): DropClassification {
  const out: DropClassification = { sector: [], extraRecordings: [], other: [] }
  for (const f of files) {
    if (isSectorFile(f)) out.sector.push(f)
    else if (isRecordingFile(f)) {
      if (out.recording) out.extraRecordings.push(f)
      else out.recording = f
    }
    else out.other.push(f)
  }
  return out
}

/**
 * Window-level drag-and-drop. Always cancels the browser's default (navigating to the dropped file would
 * discard the open session), reports whether a file is being dragged (for an overlay), and hands all
 * dropped files to `onFiles` (see classifyDrop for routing).
 */
export function useFileDrop(onFiles: (files: File[]) => void): { dragging: boolean } {
  const [dragging, setDragging] = useState(false)
  const cb = useRef(onFiles)
  cb.current = onFiles

  useEffect(() => {
    let depth = 0
    const onEnter = (e: DragEvent) => {
      e.preventDefault()
      if (!hasFiles(e)) return
      depth++
      setDragging(true)
    }
    const onOver = (e: DragEvent) => {
      e.preventDefault()
      if (e.dataTransfer) e.dataTransfer.dropEffect = hasFiles(e) ? "copy" : "none"
      if (hasFiles(e)) setDragging(true)
    }
    const onLeave = (e: DragEvent) => {
      e.preventDefault()
      if (!hasFiles(e)) return
      depth = Math.max(0, depth - 1)
      // relatedTarget is null when the pointer leaves the window.
      if (depth === 0 || e.relatedTarget === null) {
        depth = 0
        setDragging(false)
      }
    }
    const onDrop = (e: DragEvent) => {
      e.preventDefault()
      depth = 0
      setDragging(false)
      const files = Array.from(e.dataTransfer?.files ?? [])
      if (files.length) cb.current(files)
    }
    window.addEventListener("dragenter", onEnter)
    window.addEventListener("dragover", onOver)
    window.addEventListener("dragleave", onLeave)
    window.addEventListener("drop", onDrop)
    return () => {
      window.removeEventListener("dragenter", onEnter)
      window.removeEventListener("dragover", onOver)
      window.removeEventListener("dragleave", onLeave)
      window.removeEventListener("drop", onDrop)
    }
  }, [])

  return { dragging }
}
