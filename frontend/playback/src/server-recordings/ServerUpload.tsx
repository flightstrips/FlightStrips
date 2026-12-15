import { useEffect, useRef, useState } from "react"
import { Upload } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Progress } from "@/components/ui/progress"
import { importRecording } from "@/core/importer"
import { useRecordingAuth } from "./auth"
import { isSignInExpired, recordingErrorMessage, SignInExpiredError } from "./errors"
import { MAX_UPLOAD_BYTES, radarUploadId, recordingUpload } from "./upload"

export function ServerUpload({ onUploaded, onBusyChange }: { onUploaded: (id: string) => void; onBusyChange?: (busy: boolean) => void }) {
  const auth = useRecordingAuth()
  const [file, setFile] = useState<File | null>(null)
  const [date, setDate] = useState("")
  const [busy, setBusy] = useState(false)
  const [progress, setProgress] = useState(0)
  const [error, setError] = useState<{ message: string; signIn: boolean } | null>(null)
  const [success, setSuccess] = useState(false)
  const run = useRef<AbortController | null>(null)
  const busyChange = useRef(onBusyChange)
  busyChange.current = onBusyChange
  // The library must not switch away while an upload runs: that would cancel it.
  useEffect(() => {
    busyChange.current?.(busy)
  }, [busy])
  useEffect(() => () => busyChange.current?.(false), [])
  const account = useRef(auth.accountKey)
  account.current = auth.accountKey
  useEffect(() => {
    setFile(null)
    setDate("")
    setBusy(false)
    setError(null)
    setSuccess(false)
    return () => run.current?.abort()
  }, [auth.accountKey])

  const upload = async () => {
    const owner = auth.accountKey
    if (!file || !date || !owner || busy) return
    const controller = new AbortController()
    run.current = controller
    setBusy(true)
    setError(null)
    setSuccess(false)
    setProgress(0)
    try {
      const session = await importRecording(file, (value) => { if (!controller.signal.aborted) setProgress(Math.round(value * 70)) }, controller.signal)
      if (controller.signal.aborted || account.current !== owner) return
      const json = JSON.stringify(recordingUpload(session, date))
      const payload = new Blob([json], { type: "application/json" })
      if (payload.size > MAX_UPLOAD_BYTES) throw new Error("The converted recording exceeds the 64 MiB upload limit. You can still open it locally.")
      const id = await radarUploadId(json, owner)
      const token = await auth.getToken()
      if (controller.signal.aborted || account.current !== owner) return
      setProgress(75)
      const response = await fetch(`${auth.apiUrl}/api/recordings/imports/${id}`, {
        method: "POST", headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json" },
        body: payload, signal: controller.signal, credentials: "omit", redirect: "error", cache: "no-store",
      })
      if (response.status === 401) throw new SignInExpiredError()
      if (response.status !== 204) throw new UploadRefusedError(await uploadFailure(response), response.status === 404)
      if (controller.signal.aborted || account.current !== owner) return
      setProgress(100)
      setSuccess(true)
      onUploaded(id)
    } catch (reason) {
      if (!controller.signal.aborted && account.current === owner) setError({
        message: recordingErrorMessage(reason, "The session could not be uploaded. Try again."),
        signIn: isSignInExpired(reason) || (reason instanceof UploadRefusedError && reason.signIn),
      })
    } finally {
      if (!controller.signal.aborted && account.current === owner) setBusy(false)
    }
  }
  if (!auth.accountKey) return null
  return (
    <form className="space-y-3 border-t pt-4" onSubmit={(event) => { event.preventDefault(); void upload() }}>
      <h3 className="text-[13.5px] font-medium">Upload your recording</h3>
      <p className="text-xs text-muted-foreground">For controllers using any EuroScope setup. Save a radar log to your private account; the FlightStrips plugin is optional.</p>
      <div className="space-y-1.5">
        <Label htmlFor="server-upload-file">EuroScope recording (.txt)</Label>
        <Input id="server-upload-file" type="file" accept=".txt,.log,text/plain" disabled={busy} onChange={(event) => { setFile(event.target.files?.[0] ?? null); setSuccess(false); setError(null) }} />
      </div>
      <div className="space-y-1.5">
        <Label htmlFor="server-upload-date">Recording's first UTC date</Label>
        <Input id="server-upload-date" type="date" min="2000-01-01" required value={date} disabled={busy} onChange={(event) => { setDate(event.target.value); setSuccess(false); setError(null) }} />
        <p className="text-xs text-muted-foreground">The log records a clock without a date. Choose the day when the recording started in UTC.</p>
      </div>
      <p className="text-xs text-muted-foreground">Only radar reports and flight plans are uploaded. Raw messages, audio and sector files stay on this device.</p>
      {busy && <Progress value={progress} aria-label={progress < 75 ? "Reading upload recording" : "Uploading recording"} />}
      <div className="flex gap-2">
        <Button type="submit" size="sm" variant="outline" disabled={!file || !date || busy}><Upload />{busy ? progress < 75 ? "Reading recording…" : "Uploading…" : "Upload to my account"}</Button>
        {busy && <Button type="button" size="sm" variant="ghost" onClick={() => { run.current?.abort(); setBusy(false) }}>Cancel</Button>}
      </div>
      {error && (
        <div role="alert" className="space-y-2 text-sm text-destructive">
          <p>{error.message}</p>
          {error.signIn && <Button type="button" size="xs" variant="outline" onClick={() => void auth.login()}>Sign in again</Button>}
        </div>
      )}
      {success && <p role="status" className="text-sm text-ok">Saved to your server sessions.</p>}
    </form>
  )
}

class UploadRefusedError extends Error {
  constructor(message: string, readonly signIn: boolean) { super(message) }
}

// The server's 400/413 text names the rule that failed (for example the event
// or the per-account limit), so show it instead of a generic hint.
async function uploadFailure(response: Response): Promise<string> {
  const detail = response.status === 400 || response.status === 413
    ? (await response.text().catch(() => "")).trim().slice(0, 200)
    : ""
  switch (response.status) {
    case 413: return /per account/i.test(detail)
      ? "Your account has reached its limit of uploaded recordings, so this one was not saved."
      : "The converted recording exceeds the server's upload limit. You can still open it locally."
    case 400: return `The server refused this recording${detail ? `: ${detail}` : ""}. Check the UTC date you picked, or open the file locally.`
    case 409: return "This recording conflicts with one already stored for your account. Reload the library and try again."
    // The owner comes from the token, so a 404 means the account behind it was not accepted.
    case 404: return "Your account couldn't store this recording. Sign in again and retry."
    default: return response.status >= 500
      ? "The FlightStrips server is unavailable. Try again later."
      : "The server could not save this recording. Try again."
  }
}
