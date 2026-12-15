import { describe, expect, it } from "vitest"
import { isSignInExpired, RecordingApiError, recordingErrorMessage, SERVER_UNREACHABLE, SIGN_IN_EXPIRED, SignInExpiredError } from "./errors"

const auth0Error = (error: string, name = "GenericError") => Object.assign(new Error(`Auth0 says ${error}`), { error, name })

describe("recording server error text", () => {
  it.each(["Failed to fetch", "NetworkError when attempting to fetch resource.", "Load failed"])("explains the browser network failure %j", (message) => {
    expect(recordingErrorMessage(new TypeError(message), "fallback")).toBe(SERVER_UNREACHABLE)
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
