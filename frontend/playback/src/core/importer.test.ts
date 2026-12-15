// @vitest-environment node
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ImportError, importRecording, importRecordingInline } from './importer'
import { blobChunks } from './parser'

const H = (t: string) => `[${t} >>>> EKDK_CTR]`
const rep = (cs: string, lat: number, alt = 1000) => `@N:${cs}:7000:1:${lat}:12:${alt}:100:1024:-1`

function recording(reports: number, aircraft = 3): string {
  const out: string[] = []
  for (let i = 0; i < reports; i++) {
    const t = 36000 + Math.floor(i / aircraft) * 5
    const clock = `${String(Math.floor(t / 3600) % 24).padStart(2, '0')}:${String(Math.floor((t % 3600) / 60)).padStart(2, '0')}:${String(t % 60).padStart(2, '0')}`
    out.push(H(clock), rep(`AC${i % aircraft}`, 55 + i * 0.00001, 1000 + (i % 7)))
  }
  return out.join('\n') + '\n'
}

describe('importRecording', () => {
  it('imports a File (no Worker in this environment => same parser inline), reporting progress 0..1', async () => {
    const file = new File([recording(3000)], 'vtc_30_11_2026_ekdk.txt', { type: 'text/plain' })
    const seen: number[] = []
    const s = await importRecording(file, (p) => seen.push(p))
    expect(s.name).toBe('vtc_30_11_2026_ekdk')
    expect(s.aircraftCount).toBe(3)
    expect(s.reportCount).toBe(3000)
    expect(s.startTime).toBe(36000)
    expect(s.id.length).toBeGreaterThan(8)
    expect(Math.abs(s.importedAt - Date.now())).toBeLessThan(60_000)
    expect(seen[0]).toBe(0)
    expect(seen[seen.length - 1]).toBe(1)
    expect([...seen].sort((a, b) => a - b)).toEqual(seen)
    expect(seen.every((p) => p >= 0 && p <= 1)).toBe(true)
  })

  it('rejects immediately with AbortError for an already-aborted signal', async () => {
    const ac = new AbortController()
    ac.abort()
    await expect(importRecording(new File([recording(10)], 'a.txt'), undefined, ac.signal)).rejects.toMatchObject({ name: 'AbortError' })
  })

  it('aborts mid-import', async () => {
    const file = new File([recording(150_000)], 'big.txt') // several MB => many chunks
    const ac = new AbortController()
    let calls = 0
    const p = importRecording(
      file,
      (pr) => {
        calls++
        if (pr > 0.05) ac.abort()
      },
      ac.signal,
    )
    await expect(p).rejects.toMatchObject({ name: 'AbortError' })
    expect(calls).toBeGreaterThan(1)
  })

  it('rejects an empty file with a clear error', async () => {
    const err = await importRecording(new File([], 'empty.txt')).catch((e) => e)
    expect(err).toBeInstanceOf(ImportError)
    expect(err.code).toBe('empty')
  })

  it('rejects a file that is not a EuroScope recording', async () => {
    const err = await importRecording(new File(['just some text\nwithout any headers\n'], 'notes.txt')).catch((e) => e)
    expect(err).toBeInstanceOf(ImportError)
    expect(err.code).toBe('not-a-recording')
    expect(err.message).toMatch(/EuroScope/)
  })

  it('imports a recording with no aircraft as an empty session with a warning', async () => {
    const s = await importRecording(new File([`${H('10:00:00')}\n$CQEKDK_CTR:SERVER:CAPS\n`], 'quiet.txt'))
    expect(s.tracks).toEqual([])
    expect(s.diagnostics.totalMessages).toBe(1)
    expect(s.diagnostics.warnings.join(' ')).toMatch(/No aircraft position reports/)
  })

  it('reads Blobs without stream() via sliced reads (older WebViews / jsdom)', async () => {
    const text = recording(500)
    const blob = new Blob([text])
    Object.defineProperty(blob, 'stream', { value: undefined })
    const chunks: number[] = []
    for await (const c of blobChunks(blob, 1000)) chunks.push(c.length)
    expect(chunks.reduce((a, b) => a + b, 0)).toBe(new TextEncoder().encode(text).length)
    expect(chunks.length).toBeGreaterThan(5)
    const s = await importRecordingInline(Object.assign(blob, { name: 'x.txt' }))
    expect(s.reportCount).toBe(500)
  })

  it('wraps a failing stream as a read error rather than leaking a raw exception', async () => {
    const blob = new Blob(['x'])
    Object.defineProperty(blob, 'stream', {
      value: () =>
        new ReadableStream({
          start(c) {
            c.error(new Error('disk gone'))
          },
        }),
    })
    const err = await importRecordingInline(blob).catch((e) => e)
    expect(err).toBeInstanceOf(ImportError)
    expect(err.code).toBe('read')
    expect(err.message).toMatch(/disk gone/)
  })
})

describe('worker load failure fallback', () => {
  afterEach(() => vi.unstubAllGlobals())

  class BrokenWorker {
    onerror: ((ev: unknown) => void) | null = null
    onmessage: unknown = null
    onmessageerror: unknown = null
    constructor() {}
    postMessage() {
      setTimeout(() => this.onerror?.({ message: 'failed to load script' }), 0)
    }
    terminate() {}
  }

  it('falls back to inline parsing when the worker errors before any message', async () => {
    vi.stubGlobal('Worker', BrokenWorker)
    const s = await importRecording(new File([recording(30)], 'a.txt'))
    expect(s.reportCount).toBe(30)
  })

  it('does not fall back when aborted', async () => {
    vi.stubGlobal('Worker', BrokenWorker)
    const ac = new AbortController()
    const p = importRecording(new File([recording(30)], 'a.txt'), undefined, ac.signal)
    ac.abort()
    await expect(p).rejects.toMatchObject({ name: 'AbortError' })
  })
})
