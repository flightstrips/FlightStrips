import { DEFAULT_GAINS, type AudioGains, type StreamGain } from "./types"

/**
 * Independent mute and volume for RX and TX, remembered between sessions. Stored under its own key (not in the main viewer
 * settings) so the existing settings format and its tests stay exactly as they were.
 */
export const AUDIO_SETTINGS_KEY = "esplayback:audio:v1"

function safeLocal(): Storage | undefined {
  try {
    return typeof localStorage !== "undefined" ? localStorage : undefined
  } catch {
    return undefined
  }
}

const gain = (v: unknown, fallback: StreamGain): StreamGain => {
  const o = (v && typeof v === "object" ? v : {}) as Partial<StreamGain>
  return {
    muted: typeof o.muted === "boolean" ? o.muted : fallback.muted,
    volume: typeof o.volume === "number" && Number.isFinite(o.volume) ? Math.min(1, Math.max(0, o.volume)) : fallback.volume,
  }
}

export function loadAudioGains(storage: Pick<Storage, "getItem"> | undefined = safeLocal()): AudioGains {
  try {
    const raw = storage?.getItem(AUDIO_SETTINGS_KEY)
    if (!raw) return DEFAULT_GAINS
    const p = JSON.parse(raw) as Partial<AudioGains>
    return { rx: gain(p.rx, DEFAULT_GAINS.rx), tx: gain(p.tx, DEFAULT_GAINS.tx) }
  } catch {
    return DEFAULT_GAINS
  }
}

export function saveAudioGains(g: AudioGains, storage: Pick<Storage, "setItem"> | undefined = safeLocal()) {
  try {
    storage?.setItem(AUDIO_SETTINGS_KEY, JSON.stringify(g))
  } catch {
    /* storage unavailable: the choice simply is not remembered */
  }
}
