import { useState } from "react"
import { CircleUserRound, LogOut, UserRoundCheck, X } from "lucide-react"
import { MenuChevron } from "@/components/MenuChevron"
import { Button } from "@/components/ui/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { VIEW_LABEL_CLASS } from "@/hooks/use-toolbar-fit"
import { cn } from "@/lib/utils"
import { useRecordingAuth } from "./auth"
import { SignInButton } from "./SignInButton"
import { SERVER_SHORTCUTS, type ServerSection } from "./ServerLibraryPanel"

/** Sign-in state on the main screen: sign in, or who is signed in. Nothing where sign-in is not configured. */
export function AccountControl({ onOpenServer }: { onOpenServer: (section: ServerSection) => void }) {
  const auth = useRecordingAuth()
  if (!auth.configured) return null
  if (auth.loading || !auth.accountKey) return <SignInButton inToolbar />
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" data-account-trigger aria-label={`Account: signed in as ${auth.name}`} title={auth.name ?? undefined}>
          <CircleUserRound /> <span className={cn("max-w-28 truncate sm:max-w-40", VIEW_LABEL_CLASS)}>{auth.name}</span>
          <MenuChevron />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-56">
        <DropdownMenuLabel className="font-normal">
          <span className="block text-xs text-muted-foreground">Signed in with VATSIM as</span>
          <span className="block break-words font-medium text-foreground">{auth.name}</span>
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        {SERVER_SHORTCUTS.map(({ section, label, icon: Icon }) => (
          <DropdownMenuItem key={section} onSelect={() => onOpenServer(section)}><Icon /> {label}</DropdownMenuItem>
        ))}
        <DropdownMenuItem onSelect={() => onOpenServer("sharing")}><UserRoundCheck /> Sharing</DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem onSelect={() => void auth.logout()}><LogOut /> Sign out</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** A failed sign-in or sign-out, shown under the control that started it. */
export function AccountError() {
  const auth = useRecordingAuth()
  const [dismissed, setDismissed] = useState<string | null>(null)
  // The same failure after another try is news again.
  if (dismissed !== null && dismissed !== auth.error) setDismissed(null)
  if (!auth.error || dismissed === auth.error) return null
  return (
    <div role="alert" className="flex max-w-72 items-start gap-2 rounded-xl border border-line-strong bg-card py-2 pr-2 pl-3 text-xs text-destructive">
      <div className="min-w-0 flex-1 space-y-2">
        <p>{auth.error}</p>
        <Button size="xs" variant="outline" onClick={() => void (auth.signingOut ? auth.logout() : auth.login())}>Try again</Button>
      </div>
      <Button size="icon-xs" variant="ghost" aria-label="Dismiss" onClick={() => setDismissed(auth.error)}><X /></Button>
    </div>
  )
}
