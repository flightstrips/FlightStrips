import { useEffect, useState } from "react"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { errorMessage } from "@/lib/errors"
import type { DesktopBridge } from "./bridge"

/**
 * Answers `app://quit-requested`. While recording the user chooses between stopping (finalising) and quitting, or keeping the
 * recording running; closing the window never ends a recording silently (DES-02).
 */
export function QuitDialog({ bridge }: { bridge: DesktopBridge | null }) {
  const [request, setRequest] = useState<{ recording: boolean } | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!bridge) return
    return bridge.onQuitRequested((p) => {
      setError(null)
      setRequest(p)
    })
  }, [bridge])

  if (!bridge) return null

  const answer = async (stopRecording: boolean) => {
    setBusy(true)
    try {
      await bridge.confirmQuit(stopRecording)
      setRequest(null)
    } catch (err) {
      setError(errorMessage(err, "The app could not finish closing."))
    } finally {
      setBusy(false)
    }
  }

  const recording = request?.recording ?? false
  return (
    <AlertDialog open={!!request} onOpenChange={(o) => !o && !busy && void answer(false)}>
      <AlertDialogContent data-testid="quit-dialog">
        <AlertDialogHeader>
          <AlertDialogTitle>{recording ? "A recording is running" : "Quit ESplayback?"}</AlertDialogTitle>
          <AlertDialogDescription>
            {recording
              ? "Stopping finishes and saves the recording, then the app closes. Keep recording leaves it running and the app stays open."
              : "The app will close."}
          </AlertDialogDescription>
        </AlertDialogHeader>
        {error && (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        )}
        <AlertDialogFooter>
          {/* Closing (this button, Escape) goes through onOpenChange above: one answer, never two. */}
          <AlertDialogCancel disabled={busy}>
            {recording ? "Keep recording" : "Cancel"}
          </AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            disabled={busy}
            onClick={(e) => {
              e.preventDefault()
              void answer(true)
            }}
          >
            {busy ? "Closing…" : recording ? "Stop recording and quit" : "Quit"}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
