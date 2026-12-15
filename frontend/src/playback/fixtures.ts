import { Bay, CommunicationType, EventType, type FrontendInitialEvent, type FrontendStrip, type TacticalStrip } from '@/api/models';
import type { PlaybackLoad, RecordingActivity } from './replay';

export function strip(overrides: Partial<FrontendStrip> = {}): FrontendStrip {
  return {callsign: 'SAS123', origin: 'EKCH', destination: 'ENGM', alternate: '', route: '', remarks: '',
    runway: '22R', squawk: '1000', assigned_squawk: '1000', sid: 'ODN2C', star: '',
    cleared_altitude: 5000, requested_altitude: 32000, heading: 0, aircraft_type: 'A320', aircraft_category: 'M',
    stand: 'A18', capabilities: '', communication_type: CommunicationType.Voice, eobt: '1200', tobt: '1200',
    tsat: '1205', ctot: '', eldt: '', bay: Bay.NotCleared, release_point: '', version: 1, sequence: 100,
    next_controllers: [], previous_controllers: [], owner: '118.100', pdc_state: 'NONE', start_req: false,
    marked: false, runway_cleared: false, runway_confirmed: false, registration: 'OY-KAA', ...overrides};
}
export function tactical(overrides: Partial<TacticalStrip> = {}): TacticalStrip {
  return {id: 4, session_id: 1, type: 'LAND', bay: Bay.Final, label: '22L', aircraft: '',
    produced_by: '118.100', owner: '118.100', marked: false, sequence: 200,
    timer_start: '2026-12-14T12:00:00Z', confirmed: false, confirmed_by: '', created_at: '2026-12-14T12:00:00Z', ...overrides};
}
export function snapshot(overrides: Partial<FrontendInitialEvent> = {}): FrontendInitialEvent {
  return {type: EventType.FrontendInitial, session_id: 1,
    definition: {definition_revision: 'recorded-revision', view: 'ekch', actions: ['strip.move'],
      capabilities: {cdm: true, stands: false, text_pilot: false, pdc: true, aman: false}},
    controllers: [], strips: [strip()], tactical_strips: [],
    me: {callsign: 'EKCH_DEL', position: '118.100', identifier: 'CL', section: 'DEL', owned_sectors: []},
    airport: 'EKCH', layout: 'CLX', callsign: 'EKCH_DEL', runway_setup: {departure: ['22R'], arrival: ['22L']},
    coordinations: [], messages: [], available_sids: [], initial_cfl_by_runway: {'22R': 5000}, transition_altitude: 5000,
    read_only: false, observer: false, own_plugin_ready: true, position_available: true,
    local_ip: '127.0.0.1', capabilities: {aman_fmp: true}, stand_assignment_enabled: false,
    stand_assignments: [], stand_blocks: [], ...overrides};
}
export function activity(time: number, kind: string, state: unknown, sessionId = 1): RecordingActivity {
  return {time, type: 'activity', data: {type: kind, sessionId, state}};
}
export function load(events: RecordingActivity[], overrides: Partial<PlaybackLoad> = {}): PlaybackLoad {
  return {type: 'flightstrips-playback/load', sessionId: 'recording-a', startTime: 100, endTime: 200, events, ...overrides};
}
