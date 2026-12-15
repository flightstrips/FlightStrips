import { errorMessage } from "@/lib/errors"

export const SIGN_IN_EXPIRED = "Your sign-in has expired. Sign in again to continue."
export const SERVER_UNREACHABLE = "Couldn't reach the FlightStrips server. Check your connection and try again."

export class RecordingApiError extends Error {
  constructor(readonly status: number, message: string) { super(message) }
}

/** Raised when no access token can be obtained without a new interactive sign-in. */
export class SignInExpiredError extends Error {
  constructor() { super(SIGN_IN_EXPIRED) }
}

// Auth0 SPA SDK error codes that mean the silent session is gone.
const expiredCodes = new Set(["login_required", "consent_required", "interaction_required", "missing_refresh_token", "invalid_grant"])

export function isSignInExpired(reason: unknown): boolean {
  if (reason instanceof SignInExpiredError) return true
  if (reason instanceof RecordingApiError) return reason.status === 401
  if (!reason || typeof reason !== "object") return false
  const { error, name } = reason as { error?: unknown; name?: unknown }
  return (typeof error === "string" && expiredCodes.has(error)) || name === "MissingRefreshTokenError"
}

// fetch() rejects with a TypeError whose text differs per browser: Chromium,
// Firefox, and Safari (two variants). Any other TypeError is a code fault.
const networkFailures = [
  /^Failed to fetch$/,
  /^NetworkError when attempting to fetch resource\.?$/,
  /^Load failed$/,
  /^The network connection was lost\.?$/,
]

export function isNetworkFailure(reason: unknown): boolean {
  return reason instanceof TypeError && networkFailures.some((pattern) => pattern.test(reason.message.trim()))
}

/** Plain, actionable text for any failure on the recording server paths. */
export function recordingErrorMessage(reason: unknown, fallback: string): string {
  if (isSignInExpired(reason)) return SIGN_IN_EXPIRED
  if (isNetworkFailure(reason)) return SERVER_UNREACHABLE
  return errorMessage(reason, fallback)
}
