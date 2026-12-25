import { Loader2, LogIn, LogOut } from "lucide-react"
import type { ComponentProps } from "react"
import { Button } from "@/components/ui/button"
import { useRecordingAuth } from "./auth"

/** Signs in, or tries a failed sign-out again. Disabled, saying what is happening, while either is under way. */
export function SignInButton({ inToolbar, ...props }: Pick<ComponentProps<typeof Button>, "size" | "variant"> & { inToolbar?: boolean }) {
  const auth = useRecordingAuth()
  const pending = auth.loading ? "Checking sign-in…" : auth.signingOut && !auth.error ? "Signing out…" : null
  const label = pending ?? (auth.signingOut ? "Sign out" : "Sign in with VATSIM")
  return (
    <>
      <Button
        {...props} data-account-trigger={inToolbar || undefined} variant={pending ? "outline" : props.variant} disabled={pending !== null} aria-label={label}
        onClick={() => void (auth.signingOut ? auth.logout() : auth.login())}
      >
        {pending ? <Loader2 className="motion-safe:animate-spin" /> : auth.signingOut ? <LogOut /> : <LogIn />}
        {inToolbar && !pending && !auth.signingOut
          ? <span>Sign in<span className="hidden group-data-[labels=all]/toolbar:inline"> with VATSIM</span></span>
          : label}
      </Button>
      <span role="status" className="sr-only">{pending}</span>
    </>
  )
}
