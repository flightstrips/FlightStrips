import { beforeEach, describe, expect, it, vi } from "vitest"

const tauri = vi.hoisted(() => ({ invoke: vi.fn() }))
vi.mock("@tauri-apps/api/core", () => ({ invoke: tauri.invoke }))
vi.mock("@tauri-apps/api/event", () => ({ listen: vi.fn(async () => () => {}) }))

import { createTauriBridge } from "./tauri-bridge"

beforeEach(() => {
  tauri.invoke.mockReset()
  tauri.invoke.mockResolvedValue({})
})

describe("tauri bridge arguments (IPC_CONTRACT section 2 and the native deviations)", () => {
  it("sends the disclosure value it was given, never a constant", async () => {
    const bridge = await createTauriBridge()
    await bridge.startRecording(true)
    await bridge.startRecording(false)
    expect(tauri.invoke.mock.calls).toEqual([
      ["start_recording", { disclosureAccepted: true }],
      ["start_recording", { disclosureAccepted: false }],
    ])
  })

  it("wraps the preflight configuration in `config`, the Rust parameter name native confirmed", async () => {
    const bridge = await createTauriBridge()
    const config = { process: null, micDeviceId: "mic-1", controllerCallsign: "EKCH_APP", sdkUrl: null }
    await bridge.startPreflight(config)
    expect(tauri.invoke).toHaveBeenCalledWith("start_preflight", { config })
  })

  it("turns a rejected command into a DesktopError that keeps native's code and message", async () => {
    tauri.invoke.mockRejectedValue({ code: "invalid-argument", message: "The recording disclosure must be accepted." })
    const bridge = await createTauriBridge()
    await expect(bridge.startRecording(false)).rejects.toMatchObject({ name: "DesktopError", code: "invalid-argument", message: "The recording disclosure must be accepted." })
  })
})
