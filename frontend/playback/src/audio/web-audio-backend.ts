/**
 * Web Audio implementation of AudioBackend. Decodes WAV chunks fetched from the `esmedia` protocol, or Ogg Opus clips of a
 * server recording (Safari reads those from 18.4), and schedules them on the AudioContext clock (sample-accurate
 * `start(when, offset, duration)`), with one gain node per stream for mute/volume.
 *
 * The AudioContext is created lazily: browsers (and WebView2) start it suspended until a user gesture, so creating it at app
 * start would only log an autoplay warning. The first `resume()` (called by the scheduler from the Play click) creates it.
 */
import type { AudioBackend, PlayableBuffer, ScheduleRequest, ScheduledSource } from "./scheduler"
import { UnreadableChunkError, type StreamId } from "./types"

interface DecodedBuffer extends PlayableBuffer {
  readonly audioBuffer: AudioBuffer
}

/** Seconds of fade when a source is cut off (pause, seek, speed change). Avoids a click without being audible as a tail. */
const STOP_FADE_SEC = 0.012

async function fetchChunk(url: string, signal: AbortSignal): Promise<ArrayBuffer> {
  const res = await fetch(url, { signal })
  if (!res.ok) throw new Error(`Could not read audio chunk (${res.status})`)
  return res.arrayBuffer()
}

export class WebAudioBackend implements AudioBackend {
  private ctx: AudioContext | null = null
  private streamGains: Partial<Record<StreamId, GainNode>> = {}
  private wanted: Record<StreamId, number> = { rx: 1, tx: 1 }

  /**
   * `latencyHint: "interactive"` (the lowest the platform offers). Nothing here is latency-critical (sources are scheduled up to
   * a second ahead and the audio thread renders them on its own), so the larger buffers of "playback" would buy nothing, while
   * they would make the output delay several times longer, and the scheduler's compensation is only as accurate as the
   * latency the device reports: the smaller it is, the smaller that error can be.
   */
  constructor(private readonly factory: () => AudioContext = () => new AudioContext({ latencyHint: "interactive" })) {}

  private context(): AudioContext {
    if (!this.ctx) {
      const ctx = this.factory()
      this.ctx = ctx
      for (const stream of ["rx", "tx"] as const) {
        const g = ctx.createGain()
        g.gain.value = this.wanted[stream]
        g.connect(ctx.destination)
        this.streamGains[stream] = g
      }
    }
    return this.ctx
  }

  get currentTime(): number {
    return this.ctx?.currentTime ?? 0
  }

  /**
   * `baseLatency + outputLatency` as the context reports them (seconds). Either may be missing (Safari has no
   * `outputLatency`) or 0 when the device does not say; 0 then means "unknown", not "none". It is the device's own estimate.
   */
  get outputLatencySec(): number {
    const ctx = this.ctx as (AudioContext & { baseLatency?: number; outputLatency?: number }) | null
    if (!ctx) return 0
    const part = (v: unknown) => (typeof v === "number" && Number.isFinite(v) && v > 0 ? v : 0)
    return part(ctx.baseLatency) + part(ctx.outputLatency)
  }

  get state(): "running" | "suspended" | "closed" {
    if (!this.ctx) return "suspended"
    // Safari reports "interrupted"; for scheduling purposes anything that is not running behaves like suspended.
    return this.ctx.state === "running" ? "running" : this.ctx.state === "closed" ? "closed" : "suspended"
  }

  async resume(): Promise<void> {
    const ctx = this.context()
    if (ctx.state !== "running") await ctx.resume()
  }

  async load(url: string, signal: AbortSignal, read: (signal: AbortSignal) => Promise<ArrayBuffer> = (s) => fetchChunk(url, s)): Promise<PlayableBuffer> {
    const bytes = await read(signal)
    if (signal.aborted) throw new DOMException("aborted", "AbortError")
    const audioBuffer = await this.context().decodeAudioData(bytes).catch((reason: unknown) => {
      throw new UnreadableChunkError("Could not decode audio chunk", { cause: reason })
    })
    const decoded: DecodedBuffer = { durationSec: audioBuffer.duration, audioBuffer }
    return decoded
  }

  schedule(req: ScheduleRequest): ScheduledSource {
    const ctx = this.context()
    const { audioBuffer } = req.buffer as DecodedBuffer
    const src = ctx.createBufferSource()
    src.buffer = audioBuffer
    src.playbackRate.value = req.rate
    const fade = ctx.createGain()
    src.connect(fade)
    fade.connect(this.streamGains[req.stream]!)
    src.onended = () => {
      src.disconnect()
      fade.disconnect()
    }
    src.start(req.when, req.offsetSec, req.durationSec)
    let stopped = false
    return {
      stop: () => {
        if (stopped) return
        stopped = true
        const now = ctx.currentTime
        try {
          fade.gain.cancelScheduledValues(now)
          fade.gain.setValueAtTime(fade.gain.value, now)
          fade.gain.linearRampToValueAtTime(0, now + STOP_FADE_SEC)
          src.stop(now + STOP_FADE_SEC + 0.005)
        } catch {
          /* already ended */
        }
      },
    }
  }

  setGain(stream: StreamId, gain: number) {
    this.wanted[stream] = gain
    const node = this.streamGains[stream]
    if (node && this.ctx) node.gain.setTargetAtTime(gain, this.ctx.currentTime, 0.01)
  }
}
