import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Kbd } from "@/components/ui/kbd"
import { useDialogFocusReturn } from "@/hooks/use-focus-return"

/** `character`: a single-character shortcut that the "Single-key shortcuts" setting turns off. */
export const SHORTCUTS: { keys: string[]; label: string; character?: boolean }[] = [
  { keys: ["Space"], label: "Play / pause" },
  { keys: ["←", "→"], label: "Back / forward 10 s" },
  { keys: ["Shift", "←/→"], label: "Back / forward 60 s" },
  { keys: ["-", "+"], label: "Slower / faster (1, 5, 25× and your custom speed)", character: true },
  { keys: ["[", "]"], label: "Previous / next separation event", character: true },
  { keys: ["F"], label: "Follow selected aircraft", character: true },
  { keys: ["T"], label: "Fit traffic in view", character: true },
  { keys: ["B"], label: "Show / hide the sidebar", character: true },
  { keys: ["V"], label: "Switch view (map / final approach / statistics)", character: true },
  { keys: ["/"], label: "Search callsign", character: true },
  { keys: ["Esc"], label: "Deselect aircraft" },
  { keys: ["Ctrl", "click"], label: "Add / remove aircraft in the separation selection (also Shift, Cmd)" },
  { keys: ["Drag", "label"], label: "Move an aircraft label; it stays beside the aircraft (reset from the right-click menu)" },
  { keys: ["Arrows", "+/-"], label: "Pan / zoom while the map has keyboard focus" },
  { keys: ["?"], label: "Show this list", character: true },
]

interface ShortcutsDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** Reopen the welcome tour. Hidden when not provided. */
  onWelcome?: () => void
  /** Single-character shortcuts on: the list leaves them out when off. */
  characterKeys?: boolean
  /** Open the keyboard section of Settings, where single-key shortcuts are turned on and off. */
  onOpenSettings?: () => void
}

export function ShortcutsDialog({ open, onOpenChange, onWelcome, characterKeys = true, onOpenSettings }: ShortcutsDialogProps) {
  // Opened from Settings, whose button is gone once Settings closes: focus goes back to the toolbar's Settings button.
  const focusReturn = useDialogFocusReturn(open, "[data-settings-trigger]")
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-sm" {...focusReturn}>
        <DialogHeader>
          <DialogTitle>Keyboard shortcuts</DialogTitle>
          <DialogDescription>Shortcuts are paused while you type in a field or a menu is open.</DialogDescription>
        </DialogHeader>
        <dl className="space-y-1.5">
          {SHORTCUTS.filter((s) => characterKeys || !s.character).map((s) => (
            <div key={s.label} className="flex items-center justify-between gap-4 text-sm">
              <dt className="text-muted-foreground">{s.label}</dt>
              <dd className="flex shrink-0 gap-1">
                {s.keys.map((k) => (
                  <Kbd key={k}>{k}</Kbd>
                ))}
              </dd>
            </div>
          ))}
        </dl>
        {onOpenSettings && (
          <div className="flex items-center justify-between gap-4 border-t pt-3">
            <p className="text-xs text-muted-foreground">
              {characterKeys ? "Single-key shortcuts can be turned off in Settings, for example for speech input." : "Single-key shortcuts are off."}
            </p>
            <Button variant="outline" size="sm" className="shrink-0" onClick={onOpenSettings}>
              Keyboard settings
            </Button>
          </div>
        )}
        {onWelcome && (
          <Button variant="outline" size="sm" className="justify-self-start" onClick={onWelcome}>
            Welcome tour
          </Button>
        )}
      </DialogContent>
    </Dialog>
  )
}
