import { CircleUserRound, Loader2, LogIn, LogOut } from "lucide-react"
import { MenuChevron } from "@/components/MenuChevron"
import { Button } from "@/components/ui/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { useRecordingAuth } from "./auth"

/** Sign-in state on the main screen: sign in, or who is signed in. Nothing where sign-in is not configured. */
export function AccountControl() {
  const auth = useRecordingAuth()
  if (!auth.configured) return null
  if (auth.loading) {
    return <Button variant="outline" disabled aria-busy="true"><Loader2 className="motion-safe:animate-spin" /> Checking sign-in…</Button>
  }
  if (!auth.accountKey) {
    return (
      <Button onClick={() => void auth.login()} aria-label="Sign in with VATSIM">
        <LogIn /> <span>Sign in<span className="hidden group-data-[labels=all]/toolbar:inline"> with VATSIM</span></span>
      </Button>
    )
  }
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" aria-label={`Account: signed in as ${auth.name}`} title={auth.name ?? undefined}>
          <CircleUserRound /> <span className="max-w-28 truncate sm:max-w-40">{auth.name}</span>
          <MenuChevron />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-56">
        <DropdownMenuLabel className="font-normal">
          <span className="block text-xs text-muted-foreground">Signed in with VATSIM as</span>
          <span className="block break-words font-medium text-foreground">{auth.name}</span>
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        <DropdownMenuItem onSelect={() => void auth.logout()}><LogOut /> Sign out</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** A failed sign-in, shown under the control that started it. */
export function AccountError() {
  const auth = useRecordingAuth()
  if (!auth.error) return null
  return (
    <div role="alert" className="max-w-72 space-y-2 rounded-xl border border-line-strong bg-card px-3 py-2 text-xs text-destructive">
      <p>{auth.error}</p>
      {!auth.accountKey && <Button size="xs" variant="outline" onClick={() => void auth.login()}>Try again</Button>}
    </div>
  )
}
