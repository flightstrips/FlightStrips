import { createContext, useContext } from "react"
import { DEFAULT_TRANSITION_ALTITUDE, type LevelSettings } from "@/lib/level"

const DEFAULT_LEVEL_SETTINGS: LevelSettings = { transitionAltitude: DEFAULT_TRANSITION_ALTITUDE }

const LevelSettingsContext = createContext<LevelSettings>(DEFAULT_LEVEL_SETTINGS)

/** Provides the transition altitude to every component that shows a level (see `formatLevel`). */
export const LevelSettingsProvider = LevelSettingsContext.Provider

export function useLevelSettings(): LevelSettings {
  return useContext(LevelSettingsContext)
}
