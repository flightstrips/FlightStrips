import { render, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"
import type { RecordingAuth } from "./auth"

const auth = vi.hoisted(() => ({ value: {} as RecordingAuth }))
vi.mock("./auth", () => ({ useRecordingAuth: () => auth.value }))
import { AccountControl, AccountError } from "./AccountControl"

const signedOut = (over: Partial<RecordingAuth> = {}): RecordingAuth => ({
  configured: true, loading: false, accountKey: null, name: null, error: null, apiUrl: "https://backend.example",
  login: vi.fn(async () => {}), logout: vi.fn(async () => {}), getToken: vi.fn(async () => "token"), ...over,
})
const show = () => render(<><AccountControl /><AccountError /></>)

beforeEach(() => { auth.value = signedOut() })

describe("account control", () => {
  it("shows nothing where sign-in is not configured, as in the desktop edition", () => {
    auth.value = signedOut({ configured: false })
    expect(show().container).toBeEmptyDOMElement()
  })

  it("offers sign-in", async () => {
    show()
    await userEvent.click(screen.getByRole("button", { name: "Sign in with VATSIM" }))
    expect(auth.value.login).toHaveBeenCalledOnce()
  })

  it("does not offer sign-in while the sign-in is being checked", () => {
    auth.value = signedOut({ loading: true })
    show()
    expect(screen.getByRole("button", { name: "Checking sign-in…" })).toBeDisabled()
    expect(screen.queryByRole("button", { name: "Sign in with VATSIM" })).toBeNull()
  })

  it("names the signed-in controller and signs out from the keyboard", async () => {
    auth.value = signedOut({ accountKey: "user-a", name: "Mette Example" })
    show()
    const control = screen.getByRole("button", { name: "Account: signed in as Mette Example" })
    expect(control).toHaveTextContent("Mette Example")
    control.focus()
    await userEvent.keyboard("{Enter}")
    expect(await screen.findByText("Signed in with VATSIM as")).toBeInTheDocument()
    screen.getByRole("menuitem", { name: "Sign out" }).focus()
    await userEvent.keyboard("{Enter}")
    expect(auth.value.logout).toHaveBeenCalledOnce()
  })

  it("explains a failed sign-in and tries again", async () => {
    auth.value = signedOut({ error: "VATSIM sign-in did not finish. Try signing in again." })
    show()
    expect(screen.getByRole("alert")).toHaveTextContent("VATSIM sign-in did not finish.")
    await userEvent.click(screen.getByRole("button", { name: "Try again" }))
    expect(auth.value.login).toHaveBeenCalledOnce()
  })

  it("offers no new sign-in when signing out failed", () => {
    auth.value = signedOut({ accountKey: "user-a", name: "Mette Example", error: "Sign-out could not finish." })
    show()
    expect(screen.getByRole("alert")).toHaveTextContent("Sign-out could not finish.")
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull()
  })
})
