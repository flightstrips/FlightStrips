import { useState } from "react"
import { MapPinOff, TriangleAlert, X } from "lucide-react"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import type { MapConfig } from "@/lib/config"
import type { MapIssue } from "./MapView"

interface MapNoticeProps {
  config: MapConfig
  issue: MapIssue | null
  onDismissIssue: () => void
}

/** Honest basemap status. No imitation map is ever drawn behind aircraft. */
export function MapNotice({ config, issue, onDismissIssue }: MapNoticeProps) {
  const [dismissedUnset, setDismissedUnset] = useState(false)

  if (!config.pmtilesUrl && !dismissedUnset) {
    return (
      <Alert className="pointer-events-auto max-w-sm border-line-strong bg-card" role="status">
        <MapPinOff />
        <AlertTitle>No basemap configured</AlertTitle>
        <AlertDescription>
          <p>
            Aircraft are plotted on a blank canvas because no Protomaps PMTiles archive is set. Build the app with{" "}
            <code className="rounded-sm bg-chip px-1 py-0.5 font-mono text-xs">VITE_PMTILES_URL</code> to show
            coastlines, borders and roads. Importing, saving and playback work without it.
          </p>
          <Button size="xs" variant="outline" className="mt-2" onClick={() => setDismissedUnset(true)}>
            Got it
          </Button>
        </AlertDescription>
      </Alert>
    )
  }

  if (issue) {
    return (
      <Alert variant="destructive" className="pointer-events-auto max-w-sm" role="alert">
        <TriangleAlert />
        <AlertTitle className="flex items-center justify-between gap-2">
          {issue.kind === "pmtiles"
            ? "Basemap archive unreachable"
            : issue.kind === "tiles"
              ? "Basemap tiles failing"
              : issue.kind === "glyphs"
                ? "Label font unavailable"
                : "Map unavailable"}
          <Button variant="ghost" size="icon-xs" aria-label="Dismiss map message" onClick={onDismissIssue}>
            <X />
          </Button>
        </AlertTitle>
        <AlertDescription>
          <p className="break-words">{issue.message}</p>
        </AlertDescription>
      </Alert>
    )
  }
  return null
}
