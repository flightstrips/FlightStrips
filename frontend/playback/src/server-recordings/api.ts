import { RecordingApiError, SIGN_IN_EXPIRED } from "./errors"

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

function accessFailure(status: number, conflict: string): RecordingApiError {
  const message = status === 401 ? SIGN_IN_EXPIRED
    : status === 403 ? "Your VATSIM account is not allowed to review other controllers' sessions."
    : status === 404 ? "This request no longer exists. Refresh and try again."
    : status === 409 ? conflict
    : status === 400 ? "Enter a valid VATSIM CID."
    : "The recording server could not complete the request. Try again."
  return new RecordingApiError(status, message)
}

async function sendAccess(apiUrl: string, method: "POST" | "PUT" | "DELETE", path: string, token: string, signal: AbortSignal, body?: unknown, conflict = "This request changed. Refresh and try again."): Promise<Response> {
  const response = await fetch(`${apiUrl}/api/recordings/access${path}`, {
    method,
    headers: { Authorization: `Bearer ${token}`, ...(body === undefined ? {} : { "Content-Type": "application/json" }) },
    body: body === undefined ? undefined : JSON.stringify(body),
    cache: "no-store", credentials: "omit", redirect: "error", signal,
  })
  if (!response.ok) throw accessFailure(response.status, conflict)
  return response
}

/** A reviewer asks a controller for read access to their sessions. */
export async function requestAccess(apiUrl: string, owner: string, token: string, signal: AbortSignal): Promise<void> {
  await sendAccess(apiUrl, "POST", `/requests/${encodeURIComponent(owner)}`, token, signal)
}

/** A reviewer withdraws a request or gives up access. Already gone counts as done. */
export async function withdrawAccess(apiUrl: string, owner: string, token: string, signal: AbortSignal): Promise<void> {
  try { await sendAccess(apiUrl, "DELETE", `/requests/${encodeURIComponent(owner)}`, token, signal) }
  catch (error) { if (!(error instanceof RecordingApiError && error.status === 404)) throw error }
}

/** A controller approves, declines or revokes a reviewer. */
export async function decideAccess(apiUrl: string, reviewer: string, status: AccessDecision, token: string, signal: AbortSignal): Promise<void> {
  await sendAccess(apiUrl, "PUT", `/grants/${encodeURIComponent(reviewer)}`, token, signal, { status },
    status === "approved" ? "This CID can no longer review sessions, or the request changed. Refresh and try again." : undefined)
}
