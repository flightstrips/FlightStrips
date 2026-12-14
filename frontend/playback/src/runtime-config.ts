export interface PlaybackConfig {
  apiUrl?: string
  authDomain?: string
  clientId?: string
  audience?: string
  connection?: string
  pmtilesUrl?: string
}

declare global { interface Window { __PLAYBACK_CONFIG__?: PlaybackConfig } }

export const runtimeConfig: PlaybackConfig = window.__PLAYBACK_CONFIG__ ?? {}
