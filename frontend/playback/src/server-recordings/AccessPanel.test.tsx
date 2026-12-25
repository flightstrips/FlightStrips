import { act, render, screen } from "@testing-library/react"
import { useRef } from "react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"
import type { RecordingAuth } from "./auth"
import type { AccessEntry, AccessOverview } from "./types"
import type { RecordingAccessApi } from "./use-recording-access"

const auth = vi.hoisted(() => ({ value: {} as RecordingAuth }))
vi.mock("./auth", () => ({ useRecordingAuth: () => auth.value }))
import { AccessGrants, AccessOutgoing, AccessRequests, useAccessFocus, type FocusAfterChange } from "./AccessPanel"
import { formatDateTime } from "@/lib/format"
import { SIGN_IN_EXPIRED } from "./errors"
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog"

const at = Date.UTC(2026, 11, 15, 12)
const entry = (cid: string, status: AccessEntry["status"], over: Partial<AccessEntry> = {}): AccessEntry => ({ cid, status, requestedAt: at, decidedAt: status === "pending" ? null : at, expiresAt: null, expired: false, ...over })

function access(overview: AccessOverview | null, over: Partial<RecordingAccessApi> = {}): RecordingAccessApi {
  return {
    accountKey: "user-a", overview, loading: false, loaded: overview !== null, busyCid: null, busyAction: null, loadError: null, actionError: null, actionList: null, notice: null,
    refresh: vi.fn(async () => {}), request: vi.fn(async () => true), withdraw: vi.fn(async () => true), decide: vi.fn(async () => true),
    ...over,
  }
}

beforeEach(() => {
  auth.value = {
    configured: true, loading: false, accountKey: "user-a", name: "Controller", error: null,
    apiUrl: "https://backend.example", getToken: vi.fn(async () => "token"), login: vi.fn(async () => {}), logout: vi.fn(async () => {}),
  }
})

describe("controller's own sessions", () => {
  it("tells loading from a server without session sharing", () => {
    const { rerender } = render(<><AccessRequests access={access(null)} /><AccessGrants access={access(null)} /></>)
    expect(screen.getByRole("status")).toHaveTextContent("Loading shared sessions…")
    rerender(<><AccessRequests access={access(null)} /><AccessGrants access={access(null, { loaded: true })} /></>)
    expect(screen.getByRole("status")).toHaveTextContent("This server does not support shared sessions.")
  })

  it("says when nobody else can see the sessions", () => {
    render(<AccessGrants access={access({ incoming: [], outgoing: [] })} />)
    expect(screen.getByText(/Nobody else can see your sessions\./)).toBeInTheDocument()
    expect(screen.queryByRole("list", { name: "Who can see my sessions" })).toBeNull()
  })

  it("approves or declines pending requests", async () => {
    const api = access({ incoming: [entry("2222222", "pending"), entry("4444444", "approved")], outgoing: [] })
    render(<AccessRequests access={api} />)
    expect(screen.getByRole("list", { name: "Access requests" })).toHaveTextContent("CID 2222222")
    expect(screen.getByRole("list", { name: "Access requests" })).not.toHaveTextContent("CID 4444444")
    await userEvent.click(screen.getByRole("button", { name: "Approve CID 2222222" }))
    expect(api.decide).toHaveBeenCalledWith("2222222", "approved", { value: 1, unit: "days" })
    await userEvent.click(screen.getByRole("button", { name: "Decline CID 2222222" }))
    expect(api.decide).toHaveBeenCalledWith("2222222", "declined")
    expect(screen.queryByRole("heading", { name: "Other controllers' sessions" })).toBeNull()
  })

  it("lets the controller choose hours or days, and nothing else", async () => {
    const api = access({ incoming: [entry("2222222", "pending")], outgoing: [] })
    render(<AccessRequests access={api} />)
    await userEvent.click(screen.getByRole("combobox", { name: "Hours or days" }))
    expect(screen.getAllByRole("option").map((option) => option.textContent)).toEqual(["hours", "days"])
    await userEvent.click(screen.getByRole("option", { name: "hours" }))
    const value = screen.getByRole("textbox", { name: "Number of hours" })
    await userEvent.clear(value)
    await userEvent.type(value, "12{Enter}")
    expect(api.decide).toHaveBeenCalledWith("2222222", "approved", { value: 12, unit: "hours" })
  })

  it("adds a request that arrives meanwhile below the others, and keeps the length already chosen", async () => {
    const { rerender } = render(<AccessRequests access={access({ incoming: [entry("2222222", "pending")], outgoing: [] })} />)
    const value = screen.getByRole("textbox", { name: "Number of days" })
    await userEvent.clear(value)
    await userEvent.type(value, "14")
    // The server lists the newest first.
    rerender(<AccessRequests access={access({ incoming: [entry("3333333", "pending", { requestedAt: at + 1000 }), entry("2222222", "pending")], outgoing: [] })} />)
    expect(screen.getAllByRole("button", { name: /^Approve CID/ }).map((button) => button.getAttribute("aria-label"))).toEqual(["Approve CID 2222222", "Approve CID 3333333"])
    expect(value).toHaveValue("14")
    expect(value).toHaveFocus()
  })

  it.each(["", "0", "91", "1.5", "-1", "forever"])("refuses %j days and returns to the field", async (text) => {
    const api = access({ incoming: [entry("2222222", "pending")], outgoing: [] })
    render(<AccessRequests access={api} />)
    const value = screen.getByRole("textbox", { name: "Number of days" })
    await userEvent.clear(value)
    if (text) await userEvent.type(value, text)
    await userEvent.click(screen.getByRole("button", { name: "Approve CID 2222222" }))
    expect(api.decide).not.toHaveBeenCalled()
    expect(value).toHaveFocus()
    expect(value).toHaveAccessibleDescription("Enter a whole number from 1 to 90 days.")
  })

  it("shows both controllers when access ends, and that it has expired", () => {
    const expiresAt = Date.UTC(2026, 11, 20, 12)
    const until = formatDateTime(expiresAt)
    const api = access({
      incoming: [entry("2222222", "approved", { expiresAt })],
      outgoing: [entry("1111111", "approved", { expiresAt }), entry("7777777", "revoked", { expiresAt, expired: true }), entry("8888888", "revoked", { expired: true })],
    })
    render(<><AccessGrants access={api} /><AccessOutgoing access={api} onView={vi.fn()} /></>)
    expect(screen.getByRole("list", { name: "Who can see my sessions" })).toHaveTextContent(`Until ${until}`)
    const outgoing = screen.getByRole("list", { name: "Your access requests" })
    expect(outgoing).toHaveTextContent(`CID 1111111Until ${until}`)
    expect(screen.getByRole("button", { name: "Open sessions of CID 1111111" })).toHaveAccessibleDescription(`Until ${until}`)
    expect(outgoing).toHaveTextContent(`CID 7777777 · Expired ${until}`)
    expect(outgoing).toHaveTextContent(/CID 8888888 · Expired(?! Dec)/)
    expect(screen.getByRole("button", { name: "Ask again: CID 7777777" })).toBeEnabled()
  })

  it("lists who can see the sessions, and revokes", async () => {
    const api = access({ incoming: [entry("2222222", "approved"), entry("3333333", "approved")], outgoing: [] })
    render(<AccessGrants access={api} />)
    const grants = screen.getByRole("list", { name: "Who can see my sessions" })
    expect(grants).toHaveTextContent("CID 2222222")
    expect(grants).toHaveTextContent("CID 3333333")
    await userEvent.click(screen.getByRole("button", { name: "Revoke access for CID 3333333" }))
    expect(api.decide).toHaveBeenCalledWith("3333333", "revoked")
  })

  it("shows the spinner on the button whose change is running", () => {
    render(<AccessRequests access={access({ incoming: [entry("2222222", "pending")], outgoing: [] }, { busyCid: "2222222", busyAction: "declined" })} />)
    expect(screen.getByRole("button", { name: "Decline CID 2222222" }).querySelector(".animate-spin")).not.toBeNull()
    expect(screen.getByRole("button", { name: "Approve CID 2222222" }).querySelector(".animate-spin")).toBeNull()
  })

  it("explains a refused decision next to the requests, even once the request is gone", () => {
    render(<AccessRequests access={access({ incoming: [], outgoing: [] }, { actionError: "This request was withdrawn.", actionList: "requests" })} />)
    expect(screen.getByRole("heading", { name: "Waiting for your answer" })).toBeInTheDocument()
    expect(screen.getByRole("alert")).toHaveTextContent("This request was withdrawn.")
  })

  it("does not repeat an error the library already shows", () => {
    const { container } = render(<AccessGrants access={access(null, { loadError: SIGN_IN_EXPIRED })} shownErrors={[SIGN_IN_EXPIRED]} />)
    expect(container).toBeEmptyDOMElement()
  })

  it("disables every change while one is saving", () => {
    render(<AccessRequests access={access({ incoming: [entry("2222222", "pending"), entry("4444444", "pending")], outgoing: [] }, { busyCid: "2222222" })} />)
    expect(screen.getByRole("button", { name: "Approve CID 4444444" })).toBeDisabled()
    expect(screen.getByRole("button", { name: "Decline CID 2222222" })).toBeDisabled()
  })
})

describe("another controller's sessions", () => {
  it("offers every signed-in controller the request form", () => {
    render(<AccessOutgoing access={access({ incoming: [], outgoing: [] })} onView={vi.fn()} />)
    expect(screen.getByRole("button", { name: "Request access" })).toBeEnabled()
    expect(screen.queryByRole("heading", { name: "Who can see my sessions" })).toBeNull()
  })

  it("requests access by CID and rejects anything that is not a CID", async () => {
    const api = access({ incoming: [], outgoing: [] })
    render(<AccessOutgoing access={api} onView={vi.fn()} />)
    const input = screen.getByLabelText("Controller VATSIM CID")
    await userEvent.type(input, "12ab")
    await userEvent.click(screen.getByRole("button", { name: "Request access" }))
    expect(api.request).not.toHaveBeenCalled()
    expect(input).toHaveAttribute("aria-invalid", "true")
    expect(screen.getByText("Enter a VATSIM CID.")).toBeInTheDocument()
    await userEvent.clear(input)
    await userEvent.type(input, " 1581824 {Enter}")
    expect(api.request).toHaveBeenCalledWith("1581824")
    expect(input).toHaveValue("")
  })

  it.each(["0123456", "12345678901", "CID 1234567", "-1"])("keeps %j out and returns focus to the field", async (value) => {
    const api = access({ incoming: [], outgoing: [] })
    render(<AccessOutgoing access={api} onView={vi.fn()} />)
    const input = screen.getByLabelText("Controller VATSIM CID")
    await userEvent.type(input, value)
    await userEvent.click(screen.getByRole("button", { name: "Request access" }))
    expect(api.request).not.toHaveBeenCalled()
    expect(input).toHaveFocus()
    expect(input).toHaveAccessibleDescription("Enter a VATSIM CID.")
  })

  it("shows each request's status and the matching actions", async () => {
    const onView = vi.fn()
    const api = access({ incoming: [], outgoing: [entry("1111111", "approved"), entry("5555555", "pending"), entry("6666666", "declined"), entry("7777777", "revoked")] })
    render(<AccessOutgoing access={api} onView={onView} />)
    const list = screen.getByRole("list", { name: "Your access requests" })
    expect(list).toHaveTextContent("CID 5555555 · Waiting for approval")
    expect(list).toHaveTextContent("CID 6666666 · Declined")
    expect(list).toHaveTextContent("CID 7777777 · Access removed")
    await userEvent.click(screen.getByRole("button", { name: "Open sessions of CID 1111111" }))
    expect(onView).toHaveBeenCalledWith("1111111")
    await userEvent.click(screen.getByRole("button", { name: "Withdraw request to CID 5555555" }))
    expect(api.withdraw).toHaveBeenCalledWith("5555555")
    await userEvent.click(screen.getByRole("button", { name: "Ask again: CID 6666666" }))
    expect(api.request).toHaveBeenCalledWith("6666666")
    await userEvent.click(screen.getByRole("button", { name: "Remove CID 7777777" }))
    expect(api.withdraw).toHaveBeenCalledWith("7777777")
    expect(screen.queryByRole("button", { name: "Open sessions of CID 5555555" })).toBeNull()
  })

  it("never clears a CID typed while the previous request was being sent", async () => {
    let finish!: (sent: boolean) => void
    const api = access({ incoming: [], outgoing: [] }, { request: vi.fn(() => new Promise<boolean>((done) => { finish = done })) })
    render(<AccessOutgoing access={api} onView={vi.fn()} />)
    const input = screen.getByLabelText("Controller VATSIM CID")
    await userEvent.type(input, "1581824{Enter}")
    expect(api.request).toHaveBeenCalledWith("1581824")
    await userEvent.clear(input)
    await userEvent.type(input, "7654321")
    await act(async () => finish(true))
    expect(input).toHaveValue("7654321")
  })

  it("offers to sign in again when the sign-in expired", async () => {
    render(<AccessOutgoing access={access(null, { loadError: SIGN_IN_EXPIRED })} onView={vi.fn()} />)
    expect(screen.getByRole("alert")).toHaveTextContent(SIGN_IN_EXPIRED)
    await userEvent.click(screen.getByRole("button", { name: "Sign in again" }))
    expect(auth.value.login).toHaveBeenCalled()
  })
})

describe("focus after a change", () => {
  let after!: FocusAfterChange
  function Harness({ busy }: { busy: boolean }) {
    const root = useRef<HTMLDivElement>(null)
    const fallback = useRef<HTMLHeadingElement>(null)
    after = useAccessFocus(access(null, { busyCid: busy ? "2222222" : null }), root, fallback)
    return (
      <div>
        <h2 ref={fallback} tabIndex={-1}>Library</h2>
        <div ref={root}><h3 data-access-heading="requests" tabIndex={-1}>Access requests</h3></div>
        <button type="button">Import recording</button>
      </div>
    )
  }

  it("leaves focus on a control the controller moved to, even outside the sharing section", () => {
    const { rerender } = render(<Harness busy={false} />)
    act(() => after("requests", 0))
    rerender(<Harness busy />)
    screen.getByRole("button", { name: "Import recording" }).focus()
    rerender(<Harness busy={false} />)
    expect(screen.getByRole("button", { name: "Import recording" })).toHaveFocus()
  })

  it("moves focus to the next row when the dialog took it after the changed row disappeared", async () => {
    function Rows({ rows, busy }: { rows: string[]; busy: boolean }) {
      const root = useRef<HTMLDivElement>(null)
      const fallback = useRef<HTMLHeadingElement>(null)
      after = useAccessFocus(access(null, { busyCid: busy ? "2222222" : null }), root, fallback)
      return (
        <Dialog open>
          <DialogContent>
            <DialogTitle ref={fallback} tabIndex={-1}>Library</DialogTitle>
            <DialogDescription>Sessions</DialogDescription>
            <div ref={root}>
              <h3 data-access-heading="requests" tabIndex={-1}>Access requests</h3>
              <ul data-access-list="requests">
                {rows.map((cid) => <li key={cid}><button type="button" disabled={busy}>Approve CID {cid}</button></li>)}
              </ul>
            </div>
          </DialogContent>
        </Dialog>
      )
    }
    const { rerender } = render(<Rows rows={["2222222", "3333333"]} busy={false} />)
    screen.getByRole("button", { name: "Approve CID 2222222" }).focus()
    act(() => after("requests", 0))
    rerender(<Rows rows={["2222222", "3333333"]} busy />)
    // The reload removes the approved row; the dialog then focuses itself.
    rerender(<Rows rows={["3333333"]} busy />)
    await act(async () => { await Promise.resolve() })
    expect(screen.getByRole("dialog")).toHaveFocus()
    rerender(<Rows rows={["3333333"]} busy={false} />)
    expect(screen.getByRole("button", { name: "Approve CID 3333333" })).toHaveFocus()
  })

  it("moves focus the change took away to the list's heading", () => {
    const { rerender } = render(<Harness busy={false} />)
    act(() => after("requests", 0))
    rerender(<Harness busy />)
    ;(document.activeElement as HTMLElement | null)?.blur()
    rerender(<Harness busy={false} />)
    expect(screen.getByRole("heading", { name: "Access requests" })).toHaveFocus()
  })
})
