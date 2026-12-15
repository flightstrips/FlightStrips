import { Component, lazy, Suspense, type ComponentProps, type ReactNode } from "react"
import { Loader2, TriangleAlert } from "lucide-react"
import { Button } from "@/components/ui/button"
import type { MapView as MapViewType } from "./MapView"

// MapLibre + PMTiles + basemap styles are ~1 MB; keep them out of the initial bundle so the
// import/library UI is interactive immediately.
const MapViewLazy = lazy(() => import("./MapView").then((m) => ({ default: m.MapView })))

type Props = ComponentProps<typeof MapViewType>

class MapBoundary extends Component<{ children: ReactNode }, { error: Error | null }> {
  state = { error: null as Error | null }
  static getDerivedStateFromError(error: Error) {
    return { error }
  }
  render() {
    if (!this.state.error) return this.props.children
    return (
      <div className="absolute inset-0 grid place-items-center bg-background p-6" role="alert">
        <div className="max-w-sm space-y-2 text-center">
          <TriangleAlert className="mx-auto size-5 text-destructive" aria-hidden="true" />
          <p className="text-sm font-medium">The map failed to load</p>
          <p className="text-xs break-words text-muted-foreground">{this.state.error.message}</p>
          <p className="text-xs text-muted-foreground">Importing and the library still work. Reload to try again.</p>
          <Button size="sm" variant="outline" onClick={() => location.reload()}>
            Reload
          </Button>
        </div>
      </div>
    )
  }
}

export function LazyMap(props: Props) {
  return (
    <MapBoundary>
      <Suspense
        fallback={
          <div className="absolute inset-0 grid place-items-center bg-background" role="status" aria-label="Loading map">
            <Loader2 className="size-5 animate-spin text-muted-foreground" />
          </div>
        }
      >
        <MapViewLazy {...props} />
      </Suspense>
    </MapBoundary>
  )
}
