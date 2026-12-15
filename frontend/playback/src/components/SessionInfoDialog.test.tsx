import { render, screen } from "@testing-library/react"
import { describe, expect, it } from "vitest"
import type { SessionSummary } from "@/lib/core-types"
import { SessionInfoDialog } from "./SessionInfoDialog"

const session = {
  id: "server-a", name: "EKDK_CTR · CID 7654321", importedAt: Date.UTC(2026, 11, 15), startTime: 0, endTime: 3600, aircraftCount: 3, reportCount: 10,
  diagnostics: { totalMessages: 10, positionReports: 10, fastReports: 0, malformed: 0, unsupported: 0, warnings: [] },
  serverRecording: { id: "a", accountKey: "user-a", ownerCid: "7654321" },
} as unknown as SessionSummary

describe("session details", () => {
  it("names the controller who recorded a shared session", () => {
    render(<SessionInfoDialog session={session} open onOpenChange={() => {}} />)
    expect(screen.getByText("Recorded by").nextElementSibling).toHaveTextContent("CID 7654321")
  })

  it("leaves it out for the controller's own sessions", () => {
    render(<SessionInfoDialog session={{ ...session, serverRecording: { id: "a", accountKey: "user-a" } }} open onOpenChange={() => {}} />)
    expect(screen.queryByText("Recorded by")).toBeNull()
  })
})
