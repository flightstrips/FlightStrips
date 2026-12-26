import { RecordingApiError, SIGN_IN_EXPIRED } from "./errors"
import type { AccessDuration } from "./access-duration"
import type { AccessEntry } from "./types"

export { RecordingApiError }

function failure(status: number): RecordingApiError {
  const message = status === 401 ? SIGN_IN_EXPIRED
    : status === 404 ? "This recording is no longer available to your account. Refresh the list."
    : status === 403 ? "Your VATSIM account cannot access this recording."
    : "The recording server could not complete the request. Try again."
  return new RecordingApiError(status, message)
}

/** Bearer tokens go only to the configured backend; redirects must never forward them elsewhere. */
export async function fetchRecordingResponse(apiUrl: string, path: string, token: string, signal: AbortSignal): Promise<Response> {
  const response = await fetch(`${apiUrl}/api/recordings${path}`, {
    headers: { Authorization: `Bearer ${token}`, Accept: "application/json" },
    cache: "no-store", credentials: "omit", redirect: "error", signal,
  })
  if (!response.ok) throw failure(response.status)
  return response
}

export async function fetchRecordingJson(apiUrl: string, path: string, token: string, signal: AbortSignal): Promise<unknown> {
  return (await fetchRecordingResponse(apiUrl, path, token, signal)).json()
}

/** A recording that is already gone (404) counts as deleted: the result the controller asked for. */
export async function deleteRecording(apiUrl: string, id: string, token: string, signal: AbortSignal): Promise<void> {
  const response = await fetch(`${apiUrl}/api/recordings/${encodeURIComponent(id)}`, {
    method: "DELETE", headers: { Authorization: `Bearer ${token}` },
    cache: "no-store", credentials: "omit", redirect: "error", signal,
  })
  if (response.status === 204 || response.status === 404) return
  throw failure(response.status)
}

export type AccessDecision = "approved" | "declined" | "revoked"

interface AccessMessages {
  notFound: string
  conflict: string
  invalid: string
  /** A 409 because the reviewer asked again since the owner loaded the request. */
  changed?: string
}

function accessFailure(status: number, messages: AccessMessages): RecordingApiError {
  const message = status === 401 ? SIGN_IN_EXPIRED
    : status === 403 ? "Your VATSIM account is not allowed to review other controllers' sessions."
    : status === 404 ? messages.notFound
    : status === 409 ? messages.conflict
    : status === 400 ? messages.invalid
    : "The recording server could not complete the request. Try again."
  return new RecordingApiError(status, message)
}

const unexpected = "The recording server could not complete the request. Try again."

async function sendAccess(apiUrl: string, method: "POST" | "PUT" | "DELETE", path: string, token: string, signal: AbortSignal, messages: AccessMessages, body?: unknown): Promise<Response> {
  const response = await fetch(`${apiUrl}/api/recordings/access${path}`, {
    method,
    headers: { Authorization: `Bearer ${token}`, ...(body === undefined ? {} : { "Content-Type": "application/json" }) },
    body: body === undefined ? undefined : JSON.stringify(body),
    cache: "no-store", credentials: "omit", redirect: "error", signal,
  })
  if (!response.ok) {
    if (response.status === 409 && messages.changed) {
      const text = await response.text().catch(() => "")
      if (text.includes("access request changed")) throw new RecordingApiError(409, messages.changed)
    }
    throw accessFailure(response.status, messages)
  }
  return response
}

async function responseFields(response: Response): Promise<Record<string, unknown>> {
  const body: unknown = await response.json().catch(() => null)
  return typeof body === "object" && body !== null ? body as Record<string, unknown> : {}
}

export interface AccessRequestResult {
  /**
   * Pending or approved as usual. Declined or revoked when the owner decided
   * while the request was being sent: it was not reopened.
   */
  status: AccessEntry["status"]
  /** Whether this call made the request pending; null when the server did not say. */
  created: boolean | null
}

/** A reviewer asks a controller for read access to their sessions. */
export async function requestAccess(apiUrl: string, owner: string, token: string, signal: AbortSignal): Promise<AccessRequestResult> {
  // The CID was checked before sending, so a 400 means the reviewer's own CID.
  const response = await sendAccess(apiUrl, "POST", `/requests/${encodeURIComponent(owner)}`, token, signal,
    { notFound: unexpected, conflict: unexpected, invalid: "You can't request access to your own sessions." })
  const { status, created } = await responseFields(response)
  // Anything unexpected is treated as a fresh request: the reload shows the truth.
  const known = status === "approved" || status === "declined" || status === "revoked" ? status : "pending"
  return { status: known, created: typeof created === "boolean" ? created : null }
}

/**
 * A reviewer withdraws a request or gives up access. Already gone counts as
 * done. Resolves to the status the removed entry had, or null when the server
 * did not say (an older server, or the entry was already gone).
 */
export async function withdrawAccess(apiUrl: string, owner: string, token: string, signal: AbortSignal): Promise<AccessEntry["status"] | null> {
  let response: Response
  try {
    response = await sendAccess(apiUrl, "DELETE", `/requests/${encodeURIComponent(owner)}`, token, signal, { notFound: unexpected, conflict: unexpected, invalid: unexpected })
  } catch (error) {
    if (error instanceof RecordingApiError && error.status === 404) return null
    throw error
  }
  const { status } = await responseFields(response)
  return status === "pending" || status === "approved" || status === "declined" || status === "revoked" ? status : null
}

/**
 * A controller approves, declines or revokes a reviewer. Approving and
 * declining send the request time the controller saw, so a request the
 * reviewer sent again since is refused instead of decided unseen. An approval
 * also says how long it lasts.
 */
export async function decideAccess(apiUrl: string, reviewer: string, status: AccessDecision, requestedAt: number | null, duration: AccessDuration | null, token: string, signal: AbortSignal): Promise<void> {
  await sendAccess(apiUrl, "PUT", `/grants/${encodeURIComponent(reviewer)}`, token, signal, {
    notFound: "This request was withdrawn.",
    conflict: status === "approved" ? "This CID can no longer review sessions, or the request was already decided." : "This request was already decided.",
    invalid: unexpected,
    changed: `CID ${reviewer} sent a new request. Review it again.`,
  }, status === "revoked" || requestedAt === null ? { status } : { status, requestedAt, ...(status === "approved" && duration ? { duration } : {}) })
}
