import { act, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { PlaybackEngine } from '@/lib/playback-engine'
import { decodeRecording } from './decode'
import { StripPlayback } from './StripPlayback'

describe('strip frame synchronization', () => {
  it('reloads a refreshed recording into the existing frame and publishes backward seeks', () => {
    const start = Date.UTC(2026, 11, 14, 12)
    const event = {time: start, type: 'activity', data: {type: 'board_snapshot', description: 'Recorded board', sessionId: 1, state: {}}}
    const recording = {version: 1, id: 'a', name: 'EKCH_DEL', startedAt: start, endedAt: start + 60_000, events: [event]}
    const first = decodeRecording(recording, 'a', 'account')
    const engine = new PlaybackEngine()
    engine.setRange(first.startTime, first.endTime)
    const onSelect = vi.fn()
    const onClose = vi.fn()
    const {rerender, unmount} = render(<StripPlayback session={first} engine={engine} onClose={onClose} onSelect={onSelect} />)
    const frame = screen.getByTitle('Recorded FlightStrips board') as HTMLIFrameElement
    const send = vi.spyOn(frame.contentWindow!, 'postMessage')
    act(() => window.dispatchEvent(new MessageEvent('message', {origin: window.location.origin, source: frame.contentWindow,
      data: {type: 'flightstrips-playback/ready'}})))
    expect(send).toHaveBeenCalledWith(expect.objectContaining({type: 'flightstrips-playback/load', events: first.stripEvents}), window.location.origin)
    const refreshed = decodeRecording({...recording, events: [event, {...event, time: start + 20_000}]}, 'a', 'account')
    send.mockClear()
    rerender(<StripPlayback session={refreshed} engine={engine} onClose={onClose} onSelect={onSelect} />)
    expect(screen.getByTitle('Recorded FlightStrips board')).toBe(frame)
    expect(send).toHaveBeenCalledWith(expect.objectContaining({type: 'flightstrips-playback/load', events: refreshed.stripEvents}), window.location.origin)
    act(() => { engine.seek(first.startTime + 40); engine.seek(first.startTime + 5) })
    expect(send).toHaveBeenLastCalledWith({type: 'flightstrips-playback/time', sessionId: first.id, time: first.startTime + 5}, window.location.origin)
    unmount()
    expect(send).toHaveBeenLastCalledWith({type: 'flightstrips-playback/clear'}, window.location.origin)
    engine.dispose()
  })
})
