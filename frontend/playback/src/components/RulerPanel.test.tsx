import { render, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { describe, expect, it, vi } from "vitest"
import { addEndpoint, rulerGeometry } from "@/lib/distance-ruler"
import type { NavPoint } from "@/sector/types"
import { RulerPanel } from "./RulerPanel"

const point: NavPoint = { name: "ABC", kind: "vor", lat: 55, lon: 12 }
const aircraft = { trackId: "track", callsign: "TEST1", lat: 56, lon: 12, altitude: 5000, speed: 220, heading: 90, squawk: "1234", trail: [] }
const track = { trackId: aircraft.trackId }
const ruler = { start: track, end: point }

describe("distance ruler", () => {
  it("keeps both arbitrary clicks without any aircraft", () => {
    const first = addEndpoint({}, { lon: 12, lat: 55 })
    const pair = addEndpoint(first, { lon: 12, lat: 56 })
    expect(rulerGeometry(pair, []).features[2]).toMatchObject({
      properties: { label: "60.0 NM" }, geometry: { coordinates: [[12, 55], [12, 56]] },
    })
    render(<RulerPanel ruler={pair} states={[]} onChange={vi.fn()} />)
    expect(screen.getByText("Point 1 to Point 2: 60.0 NM")).toBeInTheDocument()
  })

  it("keeps the fixed point and follows only the chosen track through seeks", () => {
    const other = { ...aircraft, trackId: "other" }
    expect(rulerGeometry(ruler, [other]).features).toMatchObject([{ geometry: { coordinates: [12, 55] } }])
    expect(rulerGeometry(ruler, [aircraft]).features[2].properties?.label).toBe("60.0 NM")
    expect(rulerGeometry(ruler, [other, { ...aircraft, lat: 55.5 }]).features[2].properties?.label).toBe("30.0 NM")
    expect(rulerGeometry({}, [aircraft]).features).toHaveLength(0)
  })

  it("uses the short path across the date line", () => {
    const result = rulerGeometry({ start: { lon: 179, lat: 0 }, end: track }, [{ ...aircraft, lon: -179, lat: 0 }])
    expect(result.features[2]).toMatchObject({ properties: { label: "120.1 NM" }, geometry: { coordinates: [[179, 0], [181, 0]] } })
  })

  it("selects a sector navaid after the aircraft and clears the result", async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    const props = { navPoints: [point], states: [aircraft], onChange }
    const { rerender } = render(<RulerPanel {...props} ruler={{ start: track }} />)
    await user.type(screen.getByRole("textbox"), "abc")
    await user.click(screen.getByRole("button", { name: /ABC VOR/ }))
    expect(onChange).toHaveBeenCalledWith(ruler)
    rerender(<RulerPanel {...props} ruler={ruler} />)
    expect(screen.getByText("TEST1 to ABC: 60.0 NM")).toBeInTheDocument()
    rerender(<RulerPanel {...props} ruler={ruler} states={[]} />)
    expect(screen.getByText(/not present/)).toBeInTheDocument()
    await user.click(screen.getByRole("button", { name: "Clear distance ruler" }))
    expect(onChange).toHaveBeenLastCalledWith(null)
  })
})
