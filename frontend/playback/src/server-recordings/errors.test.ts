import { describe, expect, it } from "vitest"
import { isNetworkFailure, isSignInExpired, RecordingApiError, recordingErrorMessage, SERVER_UNREACHABLE, SIGN_IN_EXPIRED, SignInExpiredError } from "./errors"

const auth0Error = (error: string, name = "GenericError") => Object.assign(new Error(`Auth0 says ${error}`), { error, name })

describe("recording server error text", () => {
  it.each(["Failed to fetch", "NetworkError when attempting to fetch resource.", "Load failed", "The network connection was lost."])("explains the browser network failure %j", (message) => {
    expect(isNetworkFailure(new TypeError(message))).toBe(true)
    expect(recordingErrorMessage(new TypeError(message), "fallback")).toBe(SERVER_UNREACHABLE)
  })

  it.each([
    "Cannot read properties of undefined (reading 'connection')",
    "network is not a function",
    "fetchRecording is not defined",
  ])("does not mistake the code fault %j for a network failure", (message) => {
    expect(isNetworkFailure(new TypeError(message))).toBe(false)
    expect(recordingErrorMessage(new TypeError(message), "fallback")).toBe(message)
  })

  it("only treats TypeErrors as network failures", () => {
    expect(isNetworkFailure(new Error("Failed to fetch"))).toBe(false)
  })

  it.each(["login_required", "consent_required", "interaction_required", "missing_refresh_token", "invalid_grant"])("treats Auth0 %s as an expired sign-in", (code) => {
    expect(isSignInExpired(auth0Error(code))).toBe(true)
    expect(recordingErrorMessage(auth0Error(code), "fallback")).toBe(SIGN_IN_EXPIRED)
  })

  it("treats 401 responses and missing refresh tokens as expired, but not other failures", () => {
    expect(isSignInExpired(new RecordingApiError(401, "x"))).toBe(true)
    expect(isSignInExpired(new SignInExpiredError())).toBe(true)
    expect(isSignInExpired(Object.assign(new Error("x"), { name: "MissingRefreshTokenError" }))).toBe(true)
    expect(isSignInExpired(new RecordingApiError(503, "x"))).toBe(false)
    expect(isSignInExpired(auth0Error("access_denied"))).toBe(false)
  })

  it("keeps specific messages and falls back for empty ones", () => {
    expect(recordingErrorMessage(new Error("This file contains no radar reports to upload."), "fallback")).toBe("This file contains no radar reports to upload.")
    expect(recordingErrorMessage(new TypeError("x is not a function"), "fallback")).toBe("x is not a function")
    expect(recordingErrorMessage(undefined, "fallback")).toBe("fallback")
  })
})
