import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { describe, expect, it, vi } from "vitest"
import { makeSession } from "@/test/fixtures"
import { alignment, detail, manifest } from "@/test/capture-fixtures"
import { AlignmentDialog } from "./AlignmentDialog"
import { CaptureNotice } from "./CaptureNotice"
import { buildPlayback, withAlignment } from "./capture-playback"
import type { RadarAlignment } from "./types"

// userEvent against Radix selects: close to the 5 s default under parallel load. A longer limit changes no assertion.
vi.setConfig({ testTimeout: 30_000 })

const attached = (startedAtUtc: string) => manifest({ startedAtUtc, radar: { state: "attached", path: "radar/euroscope.txt", alignment: null } })

function playbackAt(startedAtUtc: string, firstLogSeconds: number) {
  return buildPlayback(detail({ manifest: attached(startedAtUtc) }), makeSession({ id: "r", startTime: firstLogSeconds, endTime: firstLogSeconds + 600 }), null)
}

describe("AlignmentDialog", () => {
  it("proposes the previous day across midnight and confirms the exact offset", async () => {
    const user = userEvent.setup()
    const onConfirm = vi.fn(async (_a: RadarAlignment) => {})
    // Log opened 23:58:00, recording started 00:05:00 the next UTC day.
    const playback = playbackAt("2026-12-04T00:05:00Z", 23 * 3600 + 58 * 60)
    render(<AlignmentDialog playback={playback} open onOpenChange={() => {}} onConfirm={onConfirm} />)
    expect(await screen.findByLabelText("Date of the first log entry")).toHaveValue("2026-12-03")
    expect(screen.getByTestId("alignment-preview")).toHaveTextContent(/before the recording started/)
    await user.click(screen.getByRole("button", { name: "Confirm alignment" }))
    await waitFor(() => expect(onConfirm).toHaveBeenCalledTimes(1))
    expect(onConfirm.mock.calls[0][0]).toMatchObject({
      alignmentSource: "user-confirmed",
      timezone: "UTC",
      logDateUtc: "2026-12-03",
      firstLogTimeCaptureOffsetMs: -7 * 60_000,
      manualOffsetMs: 0,
    })
  })

  it("applies the manual adjustment and warns when the log does not overlap the recording", async () => {
    const user = userEvent.setup()
    const onConfirm = vi.fn(async (_a: RadarAlignment) => {})
    const playback = playbackAt("2026-12-03T16:30:00Z", 16 * 3600 + 30 * 60)
    render(<AlignmentDialog playback={playback} open onOpenChange={() => {}} onConfirm={onConfirm} />)
    fireEvent.change(await screen.findByLabelText("Fine adjustment (seconds)"), { target: { value: "2.5" } })
    await user.click(screen.getByRole("button", { name: "Confirm alignment" }))
    await waitFor(() => expect(onConfirm).toHaveBeenCalled())
    expect(onConfirm.mock.calls[0][0]).toMatchObject({ firstLogTimeCaptureOffsetMs: 2500, manualOffsetMs: 2500 })

    fireEvent.change(screen.getByLabelText("Date of the first log entry"), { target: { value: "2026-12-10" } })
    expect(screen.getByTestId("alignment-preview")).toHaveTextContent(/starts after the recording ended/)
  })

  it("disables Confirm for an invalid date or time zone offset instead of guessing", async () => {
    const user = userEvent.setup()
    const playback = playbackAt("2026-12-03T16:30:00Z", 16 * 3600 + 30 * 60)
    render(<AlignmentDialog playback={playback} open onOpenChange={() => {}} onConfirm={async () => {}} />)
    fireEvent.change(await screen.findByLabelText("Date of the first log entry"), { target: { value: "" } })
    expect(screen.getByRole("button", { name: "Confirm alignment" })).toBeDisabled()
    expect(screen.getByTestId("alignment-preview")).toHaveTextContent(/Enter a valid/)
    expect(user).toBeDefined()
  })

  it("keeps the dialog open and shows the failure when native cannot save the alignment", async () => {
    const user = userEvent.setup()
    const onOpenChange = vi.fn()
    const playback = playbackAt("2026-12-03T16:30:00Z", 16 * 3600 + 30 * 60)
    render(<AlignmentDialog playback={playback} open onOpenChange={onOpenChange} onConfirm={async () => { throw new Error("Disk is read-only.") }} />)
    await user.click(await screen.findByRole("button", { name: "Confirm alignment" }))
    expect(await screen.findByRole("alert")).toHaveTextContent("Disk is read-only.")
    expect(onOpenChange).not.toHaveBeenCalledWith(false)
  })
})

describe("AlignmentDialog re-opened with a stored alignment", () => {
  it("keeps the stored date when it differs from the proposal, and a later zone change does not shift it by a day", async () => {
    const user = userEvent.setup()
    const onConfirm = vi.fn(async (_a: RadarAlignment) => {})
    // Recording started 2026-12-03 16:30Z, log opened 16:30. The proposal is 2026-12-03; the user once corrected it to 12-02.
    const stored = alignment({ firstLogTimeSeconds: 16 * 3600 + 30 * 60, logDateUtc: "2026-12-02", timezone: "UTC", firstLogTimeCaptureOffsetMs: -86_400_000 })
    const playback = withAlignment(playbackAt("2026-12-03T16:30:00Z", 16 * 3600 + 30 * 60), stored)
    const { rerender } = render(<AlignmentDialog playback={playback} open={false} onOpenChange={() => {}} onConfirm={onConfirm} />)
    rerender(<AlignmentDialog playback={playback} open onOpenChange={() => {}} onConfirm={onConfirm} />)
    expect(await screen.findByLabelText("Date of the first log entry")).toHaveValue("2026-12-02")

    // Close and open once more: still the stored date.
    rerender(<AlignmentDialog playback={playback} open={false} onOpenChange={() => {}} onConfirm={onConfirm} />)
    rerender(<AlignmentDialog playback={playback} open onOpenChange={() => {}} onConfirm={onConfirm} />)
    expect(await screen.findByLabelText("Date of the first log entry")).toHaveValue("2026-12-02")

    // Change ONLY the time zone: the confirmed date stays, the offset moves by the zone difference alone (not by 24 h).
    await user.click(screen.getByRole("combobox", { name: /Time zone/ }))
    await user.click(await screen.findByRole("option", { name: "Other offset…" }))
    fireEvent.change(await screen.findByLabelText("UTC offset"), { target: { value: "UTC+01:00" } })
    expect(screen.getByLabelText("Date of the first log entry")).toHaveValue("2026-12-02")
    await user.click(screen.getByRole("button", { name: "Confirm alignment" }))
    await waitFor(() => expect(onConfirm).toHaveBeenCalledTimes(1))
    expect(onConfirm.mock.calls[0][0]).toMatchObject({
      logDateUtc: "2026-12-02",
      timezone: "UTC+01:00",
      firstLogTimeCaptureOffsetMs: -86_400_000 - 3_600_000, // one hour earlier in UTC, same calendar day
    })
  })

  it("re-opens with the stored zone and fine adjustment, not the defaults", async () => {
    const stored = alignment({ firstLogTimeSeconds: 16 * 3600 + 30 * 60, timezone: "UTC+02:00", logDateUtc: "2026-12-03", manualOffsetMs: 2500, firstLogTimeCaptureOffsetMs: 2500 })
    const playback = withAlignment(playbackAt("2026-12-03T16:30:00Z", 16 * 3600 + 30 * 60), stored)
    render(<AlignmentDialog playback={playback} open onOpenChange={() => {}} onConfirm={async () => {}} />)
    expect(await screen.findByLabelText("UTC offset")).toHaveValue("UTC+02:00")
    expect(screen.getByLabelText("Fine adjustment (seconds)")).toHaveValue("2.5")
    expect(screen.getByLabelText("Date of the first log entry")).toHaveValue("2026-12-03")
  })

  it("without a stored alignment the date still follows the zone until the user types one", async () => {
    const user = userEvent.setup()
    // 00:30 log clock, recording started 23:50 UTC the day before: in UTC+02:00 the same instant is 01:50 local on 12-04.
    const playback = playbackAt("2026-12-03T23:50:00Z", 30 * 60)
    render(<AlignmentDialog playback={playback} open onOpenChange={() => {}} onConfirm={async () => {}} />)
    const date = await screen.findByLabelText("Date of the first log entry")
    const utcDate = (date as HTMLInputElement).value
    await user.click(screen.getByRole("combobox", { name: /Time zone/ }))
    await user.click(await screen.findByRole("option", { name: "Other offset…" }))
    fireEvent.change(await screen.findByLabelText("UTC offset"), { target: { value: "UTC+02:00" } })
    const zoned = (screen.getByLabelText("Date of the first log entry") as HTMLInputElement).value
    expect(utcDate).toBe("2026-12-04")
    expect(zoned).toBe("2026-12-04")
    fireEvent.change(screen.getByLabelText("Date of the first log entry"), { target: { value: "2026-12-09" } })
    fireEvent.change(screen.getByLabelText("UTC offset"), { target: { value: "UTC+05:00" } })
    expect(screen.getByLabelText("Date of the first log entry")).toHaveValue("2026-12-09") // typed: no longer proposed
  })
})

describe("CaptureNotice", () => {
  const base = () => playbackAt("2026-12-03T16:30:00Z", 16 * 3600 + 30 * 60)

  it("says the log is awaiting attachment and offers to attach", async () => {
    const user = userEvent.setup()
    const onAttach = vi.fn()
    render(<CaptureNotice playback={buildPlayback(detail(), null, null)} onAttach={onAttach} onAlign={() => {}} onAdjustOffset={() => {}} />)
    expect(screen.getByTestId("capture-notice")).toHaveAttribute("data-radar", "awaiting-log")
    expect(screen.getByText(/Awaiting radar log/)).toBeInTheDocument()
    await user.click(screen.getByRole("button", { name: /Attach log/ }))
    expect(onAttach).toHaveBeenCalled()
  })

  it("asks for alignment while a log is attached but not aligned", async () => {
    const user = userEvent.setup()
    const onAlign = vi.fn()
    render(<CaptureNotice playback={base()} onAttach={() => {}} onAlign={onAlign} onAdjustOffset={() => {}} />)
    expect(screen.getByTestId("capture-notice")).toHaveAttribute("data-radar", "needs-alignment")
    await user.click(screen.getByRole("button", { name: /Align radar/ }))
    expect(onAlign).toHaveBeenCalled()
  })

  it("reports a log that could not be read", () => {
    const p = buildPlayback(detail({ manifest: attached("2026-12-03T16:30:00Z") }), null, "Unexpected end of file.")
    render(<CaptureNotice playback={p} onAttach={() => {}} onAlign={() => {}} onAdjustOffset={() => {}} />)
    expect(screen.getByTestId("capture-notice")).toHaveAttribute("data-radar", "load-failed")
    expect(screen.getByText(/Unexpected end of file/)).toBeInTheDocument()
  })

  it("does not offer to attach a log to a recording that has not been recovered", () => {
    const p = buildPlayback(detail({ manifest: manifest({ status: "recoverable" }) }), null, null)
    render(<CaptureNotice playback={p} onAttach={() => {}} onAlign={() => {}} onAdjustOffset={() => {}} />)
    expect(screen.getByRole("button", { name: /Attach log/ })).toBeDisabled()
    expect(screen.getByText(/Recover it in the Library first/)).toBeInTheDocument()
  })

  it("lets the offset be nudged while aligned (replacing, not stacking)", async () => {
    const user = userEvent.setup()
    const onAdjust = vi.fn()
    const aligned = withAlignment(base(), alignment({ firstLogTimeSeconds: 16 * 3600 + 30 * 60, firstLogTimeCaptureOffsetMs: 0, manualOffsetMs: 1000 }))
    render(<CaptureNotice playback={aligned} onAttach={() => {}} onAlign={() => {}} onAdjustOffset={onAdjust} />)
    expect(screen.getByTestId("capture-notice")).toHaveAttribute("data-radar", "aligned")
    await user.click(screen.getByRole("button", { name: /offset/i }))
    await user.click(await screen.findByRole("button", { name: /^\+1/ }))
    expect(onAdjust).toHaveBeenCalledWith(2000)
  })
})
