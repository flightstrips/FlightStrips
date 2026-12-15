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
