import { act, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { PlaybackEngine } from '@/lib/playback-engine'
import { decodeRecording, RecordingDecoder } from './decode'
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

  it('sends a recording in progress only what it adds, once', () => {
    const start = Date.UTC(2026, 11, 14, 12)
    const snapshotEvent = {time: start, type: 'activity', data: {type: 'board_snapshot', description: 'Recorded board', sessionId: 1, state: {}}}
    const decoder = new RecordingDecoder({name: 'EKCH_DEL', startedAt: start, endedAt: null}, 'a', 'account')
    decoder.append([snapshotEvent])
    decoder.extend(null, start + 5000)
    const first = decoder.session(true)
    const engine = new PlaybackEngine()
    engine.setRange(first.startTime, first.endTime)
    const onSelect = vi.fn()
    const onClose = vi.fn()
    const {rerender, unmount} = render(<StripPlayback session={first} engine={engine} onClose={onClose} onSelect={onSelect} />)
    const frame = screen.getByTitle('Recorded FlightStrips board') as HTMLIFrameElement
    const send = vi.spyOn(frame.contentWindow!, 'postMessage')
    act(() => window.dispatchEvent(new MessageEvent('message', {origin: window.location.origin, source: frame.contentWindow,
      data: {type: 'flightstrips-playback/ready'}})))
    send.mockClear()
    decoder.append([{time: start + 8000, type: 'activity', callsign: 'SAS123', data: {type: 'bay', description: 'bay', sessionId: 1, state: {callsign: 'SAS123'}}}])
    decoder.extend(null, start + 10_000)
    const next = decoder.session(true)
    rerender(<StripPlayback session={next} engine={engine} onClose={onClose} onSelect={onSelect} />)
    expect(screen.getByTitle('Recorded FlightStrips board')).toBe(frame)
    expect(send).toHaveBeenCalledWith({type: 'flightstrips-playback/append', sessionId: next.id, endTime: next.endTime, events: [next.stripEvents![1]]}, window.location.origin)
    expect(send).not.toHaveBeenCalledWith(expect.objectContaining({type: 'flightstrips-playback/load'}), window.location.origin)
    send.mockClear()
    rerender(<StripPlayback session={{...next}} engine={engine} onClose={onClose} onSelect={onSelect} />)
    expect(send).not.toHaveBeenCalledWith(expect.objectContaining({type: 'flightstrips-playback/append'}), window.location.origin)
    unmount()
    engine.dispose()
  })
  it('keeps the board loaded when the parent passes a new select handler with each update', () => {
    const start = Date.UTC(2026, 11, 14, 12)
    const snapshotEvent = {time: start, type: 'activity', data: {type: 'board_snapshot', description: 'Recorded board', sessionId: 1, state: {}}}
    const decoder = new RecordingDecoder({name: 'EKCH_DEL', startedAt: start, endedAt: null}, 'a', 'account')
    decoder.append([snapshotEvent])
    decoder.extend(null, start + 5000)
    const first = decoder.session(true)
    const engine = new PlaybackEngine()
    engine.setRange(first.startTime, first.endTime)
    const onClose = vi.fn()
    const {rerender, unmount} = render(<StripPlayback session={first} engine={engine} onClose={onClose} onSelect={vi.fn()} />)
    const frame = screen.getByTitle('Recorded FlightStrips board') as HTMLIFrameElement
    const send = vi.spyOn(frame.contentWindow!, 'postMessage')
    act(() => window.dispatchEvent(new MessageEvent('message', {origin: window.location.origin, source: frame.contentWindow,
      data: {type: 'flightstrips-playback/ready'}})))
    send.mockClear()
    decoder.append([{time: start + 8000, type: 'activity', callsign: 'SAS123', data: {type: 'bay', description: 'bay', sessionId: 1, state: {callsign: 'SAS123'}}}])
    decoder.extend(null, start + 10_000)
    const next = decoder.session(true)
    const latest = vi.fn()
    rerender(<StripPlayback session={next} engine={engine} onClose={onClose} onSelect={latest} />)
    const types = send.mock.calls.map(([message]) => (message as {type: string}).type)
    expect(types).toContain('flightstrips-playback/append')
    expect(types).not.toContain('flightstrips-playback/clear')
    expect(types).not.toContain('flightstrips-playback/load')
    act(() => window.dispatchEvent(new MessageEvent('message', {origin: window.location.origin, source: frame.contentWindow,
      data: {type: 'flightstrips-playback/select', sessionId: next.id, callsign: 'SAS123'}})))
    expect(latest).toHaveBeenCalledWith('SAS123')
    unmount()
    engine.dispose()
  })
})
