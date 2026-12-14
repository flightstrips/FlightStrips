/**
 * Browser entry point for sector import: .sct/.sct2/.ese/.rwy files or one .zip containing them. A full sector package
 * zip works as it is: of its other files only GRpluginSettings.txt (approach paths) is read, the rest is never inflated.
 * Everything stays local. Decoding is Latin-1; parsing (~1.8 MB) is fast enough for the main thread.
 */
import { Unzip, UnzipInflate, UnzipPassThrough, unzipSync } from 'fflate'
import { isApproachSettingsFile } from './approach'
import { SectorImportError, extOf, parseSectorFiles } from './parser'
import type { SectorTextFile } from './parser'

export { SectorImportError }
import type { SectorPackage } from './types'

const SECTOR_EXT = new Set(['sct', 'sct2', 'ese', 'rwy'])
export const MAX_ENTRY_BYTES = 64 * 1024 * 1024
/** Total uncompressed bytes accepted across all extracted zip entries (declared and actually inflated). */
export const MAX_TOTAL_BYTES = 256 * 1024 * 1024

function abortError(): DOMException {
  return new DOMException('Sector import was cancelled.', 'AbortError')
}

export function decodeLatin1(bytes: Uint8Array): string {
  return new TextDecoder('latin1').decode(bytes)
}

function hasZipMagic(head: Uint8Array): boolean {
  return head.length >= 4 && head[0] === 0x50 && head[1] === 0x4b && head[2] === 0x03 && head[3] === 0x04
}

export interface ImportLimits {
  maxEntryBytes: number
  maxTotalBytes: number
}

function wanted(name: string): boolean {
  return !/(^|\/)(__MACOSX|\.)/.test(name) && (SECTOR_EXT.has(extOf(name)) || isApproachSettingsFile(name))
}

function tooLarge(file: string): SectorImportError {
  return new SectorImportError('zip', `"${file}" contains more sector data than the import limit allows.`)
}

/**
 * Extracts the sector entries of a zip. Declared sizes are checked first (cheap, no inflation), then the
 * entries are inflated in streaming mode and the real output is counted, so a lying header cannot exceed the caps.
 */
function unzipSectorEntries(bytes: Uint8Array, fileName: string, limits: ImportLimits): Record<string, Uint8Array> {
  let declared = 0
  try {
    unzipSync(bytes, {
      filter: (e) => {
        if (!wanted(e.name)) return false
        if (e.originalSize > limits.maxEntryBytes) return false
        declared += e.originalSize
        if (declared > limits.maxTotalBytes) throw tooLarge(fileName)
        return false // structure check only; nothing is inflated here
      },
    })
  } catch (err) {
    if (err instanceof SectorImportError) throw err
    throw new SectorImportError('zip', `"${fileName}" is not a readable zip archive.`, err)
  }

  const chunks = new Map<string, Uint8Array[]>()
  let total = 0
  let failure: SectorImportError | undefined
  try {
    const uz = new Unzip((f) => {
      if (failure || !wanted(f.name)) return
      const parts: Uint8Array[] = []
      let size = 0
      f.ondata = (err, chunk, final) => {
        if (failure) return
        if (err) {
          failure = new SectorImportError('zip', `"${fileName}" is not a readable zip archive.`, err)
          return
        }
        size += chunk.length
        total += chunk.length
        if (size > limits.maxEntryBytes || total > limits.maxTotalBytes) {
          failure = tooLarge(fileName)
          f.terminate()
          return
        }
        parts.push(chunk)
        if (final) chunks.set(f.name, parts)
      }
      f.start()
    })
    uz.register(UnzipInflate)
    uz.register(UnzipPassThrough)
    uz.push(bytes, true)
  } catch (err) {
    if (failure) throw failure
    throw new SectorImportError('zip', `"${fileName}" is not a readable zip archive.`, err)
  }
  if (failure) throw failure

  const out: Record<string, Uint8Array> = {}
  for (const [name, parts] of chunks) {
    const buf = new Uint8Array(parts.reduce((n, p) => n + p.length, 0))
    let at = 0
    for (const p of parts) {
      buf.set(p, at)
      at += p.length
    }
    out[name] = buf
  }
  return out
}

async function readBytes(file: File | Blob, name: string): Promise<Uint8Array> {
  try {
    return new Uint8Array(await file.arrayBuffer())
  } catch (err) {
    throw new SectorImportError('read', `Could not read "${name}".`, err)
  }
}

/**
 * Decode loose files and/or the sector files inside zip archives into text files.
 * The extension is checked before anything is read: only sector files and zips are read in full; a file with
 * any other extension costs at most a 4-byte read (zip magic sniffing), so a huge unrelated file is never loaded.
 */
export async function readSectorFiles(
  files: File[],
  signal?: AbortSignal,
  limits: ImportLimits = { maxEntryBytes: MAX_ENTRY_BYTES, maxTotalBytes: MAX_TOTAL_BYTES },
): Promise<SectorTextFile[]> {
  const out: SectorTextFile[] = []
  for (const file of files) {
    if (signal?.aborted) throw abortError()
    const ext = extOf(file.name)
    if (SECTOR_EXT.has(ext) || isApproachSettingsFile(file.name)) {
      out.push({ name: file.name, text: decodeLatin1(await readBytes(file, file.name)) })
      continue
    }
    let isZip = ext === 'zip'
    if (!isZip) isZip = hasZipMagic(await readBytes(file.slice(0, 4), file.name))
    if (!isZip) continue
    const entries = unzipSectorEntries(await readBytes(file, file.name), file.name, limits)
    for (const name of Object.keys(entries).sort()) out.push({ name, text: decodeLatin1(entries[name]) })
  }
  return out
}

/** Import sector files (individually or as one zip). Rejects with SectorImportError / AbortError. */
export async function importSectorFiles(files: File[], signal?: AbortSignal): Promise<SectorPackage> {
  if (signal?.aborted) throw abortError()
  if (files.length === 0) throw new SectorImportError('no-files', 'No sector files were selected.')
  const texts = await readSectorFiles(files, signal)
  if (signal?.aborted) throw abortError()
  if (texts.length === 0) {
    throw new SectorImportError('unsupported', 'No .sct, .ese or .rwy files were found. Select the sector files or a .zip that contains them.')
  }
  const pkg = parseSectorFiles(texts)
  if (signal?.aborted) throw abortError()
  return pkg
}
