export class RecordingApiError extends Error {
  constructor(readonly status: number, message: string) { super(message) }
}

/** Bearer tokens go only to the configured backend; redirects must never forward them elsewhere. */
export async function fetchRecordingResponse(apiUrl: string, path: string, token: string, signal: AbortSignal): Promise<Response> {
  const response = await fetch(`${apiUrl}/api/recordings${path}`, {
    headers: { Authorization: `Bearer ${token}`, Accept: "application/json" },
    cache: "no-store", credentials: "omit", redirect: "error", signal,
  })
  if (!response.ok) {
    const message = response.status === 401 ? "Your sign-in has expired. Sign in with VATSIM again."
      : response.status === 404 ? "This recording is no longer available to your account. Refresh the list."
      : response.status === 403 ? "Your VATSIM account cannot access this recording."
      : "The recording server could not complete the request. Try again."
    throw new RecordingApiError(response.status, message)
  }
  return response
}

export async function fetchRecordingJson(apiUrl: string, path: string, token: string, signal: AbortSignal): Promise<unknown> {
  return (await fetchRecordingResponse(apiUrl, path, token, signal)).json()
}
