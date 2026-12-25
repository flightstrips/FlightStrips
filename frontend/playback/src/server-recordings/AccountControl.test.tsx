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
const onOpenServer = vi.fn()
const show = () => render(<><AccountControl onOpenServer={onOpenServer} /><AccountError /></>)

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

  it.each([["My sessions", "mine"], ["Other controllers", "shared"], ["Sharing", "sharing"]])("opens %s from the menu", async (name, section) => {
    auth.value = signedOut({ accountKey: "user-a", name: "Mette Example" })
    show()
    await userEvent.click(screen.getByRole("button", { name: "Account: signed in as Mette Example" }))
    await userEvent.click(await screen.findByRole("menuitem", { name }))
    expect(onOpenServer).toHaveBeenLastCalledWith(section)
  })

  it("explains a failed sign-in and tries again", async () => {
    auth.value = signedOut({ error: "VATSIM sign-in did not finish. Try signing in again." })
    show()
    expect(screen.getByRole("alert")).toHaveTextContent("VATSIM sign-in did not finish.")
    await userEvent.click(screen.getByRole("button", { name: "Try again" }))
    expect(auth.value.login).toHaveBeenCalledOnce()
  })

  it("puts a failure away, and shows it again when it happens again", async () => {
    auth.value = signedOut({ error: "VATSIM sign-in could not start." })
    const { rerender } = show()
    await userEvent.click(screen.getByRole("button", { name: "Dismiss" }))
    expect(screen.queryByRole("alert")).toBeNull()
    const again = (error: string | null) => { auth.value = signedOut({ error }); rerender(<><AccountControl onOpenServer={onOpenServer} /><AccountError /></>) }
    again(null)
    again("VATSIM sign-in could not start.")
    expect(screen.getByRole("alert")).toBeInTheDocument()
  })

  it("does not offer sign-in while signing out", () => {
    auth.value = signedOut({ signingOut: true })
    show()
    expect(screen.getByRole("button", { name: "Signing out…" })).toBeDisabled()
    expect(screen.getByRole("status")).toHaveTextContent("Signing out…")
  })

  it("tries signing out again when it failed, instead of signing in", async () => {
    auth.value = signedOut({ signingOut: true, error: "Sign-out could not finish." })
    show()
    expect(screen.queryByRole("button", { name: "Sign in with VATSIM" })).toBeNull()
    await userEvent.click(screen.getByRole("button", { name: "Try again" }))
    await userEvent.click(screen.getByRole("button", { name: "Sign out" }))
    expect(auth.value.logout).toHaveBeenCalledTimes(2)
    expect(auth.value.login).not.toHaveBeenCalled()
  })
})
