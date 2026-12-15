import type { ControlInfo } from "@/control/types"
import type { AircraftState, FlightPlan } from "./core-types"
import { parseWake } from "@/separation/rules"

const pad = (n: number, w: number) => String(Math.max(0, Math.round(n))).padStart(w, "0")

/** A cleared or filed level in label form: "380" at/above the transition altitude, "A40" below it. */
export function levelHundreds(feet: number, transitionAltitude: number): string {
  return feet >= transitionAltitude ? pad(feet / 100, 3) : `A${pad(feet / 100, 2)}`
}

/** Filed cruise level in feet: "38000", "FL380" and "F380" all occur. */
export function filedLevelFeet(plan: FlightPlan | undefined): number | undefined {
  const m = /^(?:FL?)?(\d{2,5})$/i.exec(plan?.cruiseAltitude?.trim() ?? "")
  if (!m) return undefined
  const n = Number(m[1])
  if (!(n > 0)) return undefined
  return n < 1000 ? n * 100 : n
}

/** Vertical speed below this (ft/min) reads as level flight. */
export const LEVEL_FLIGHT_FPM = 300

export function verticalTrend(verticalSpeed: number | undefined): "" | "up" | "down" {
  if (verticalSpeed === undefined || !Number.isFinite(verticalSpeed)) return ""
  return verticalSpeed > LEVEL_FLIGHT_FPM ? "up" : verticalSpeed < -LEVEL_FLIGHT_FPM ? "down" : ""
}

export interface AssignedFields {
  /** Cleared level ("380", "A40") or approach clearance ("CA", "VA"); "" when none. */
  cfl: string
  /** Assigned heading ("H270") or direct-to fix ("TESPI"); "" when none. */
  ahdg: string
  /** Assigned speed ("S250") or Mach ("M80"); "" when none. */
  asp: string
  /** Assigned rate of climb / descent ("R2000"); "" when none. */
  arc: string
}

export const NO_ASSIGNED: AssignedFields = { cfl: "", ahdg: "", asp: "", arc: "" }

export function assignedFields(c: ControlInfo | undefined, transitionAltitude: number): AssignedFields {
  if (!c) return NO_ASSIGNED
  return {
    cfl: c.clearedLevel !== undefined ? levelHundreds(c.clearedLevel, transitionAltitude) : (c.approach ?? ""),
    ahdg: c.heading !== undefined ? `H${pad(c.heading, 3)}` : (c.direct ?? ""),
    asp: c.speed !== undefined ? `S${c.speed}` : c.mach !== undefined ? `M${pad(c.mach, 2)}` : "",
    arc: c.rate !== undefined ? `R${c.rate}` : "",
  }
}

/** Tracking controller, or both ends of a transfer in progress: "EKDK_D_CTR > EKDK_CTR". */
export function trackingText(c: ControlInfo | undefined): string {
  if (!c?.owner) return ""
  if (c.transfer === "out" && c.peer) return `${c.owner} > ${c.peer}`
  if (c.transfer === "in") return `${c.owner} > us`
  return c.owner
}

/** Requested level (a controller's final level wins over the filed one) in label form, "" when unknown. */
export function requestedLevel(state: Pick<AircraftState, "control" | "flightPlan">, transitionAltitude: number): string {
  const feet = state.control?.finalLevel ?? filedLevelFeet(state.flightPlan)
  return feet === undefined ? "" : levelHundreds(feet, transitionAltitude)
}

/** Aircraft type, wake category and squawk as one label run: "A35K H 5153". */
export function typeText(state: Pick<AircraftState, "flightPlan" | "squawk">): string {
  const plan = state.flightPlan
  return [plan?.aircraft, parseWake(plan?.aircraftRaw), state.squawk].filter(Boolean).join(" ")
}
