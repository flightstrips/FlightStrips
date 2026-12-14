/**
 * Shared contract for track ownership (assume / transfer / free) and tactical assignments
 * (heading, direct, speed, rate, levels) read from the recording.
 *
 * Sources (verified in the sample recording, see CORE_NOTES.md "Control data"):
 *   `$CQ<ctl>:@94835:IT:<CALL>`              ctl assumes the track
 *   `$CQ<ctl>:@94835:DR:<CALL>`              ctl frees the track
 *   `$HO<from>:<to>:<CALL>`                  from starts a transfer to `to` (only seen when we are one of the two)
 *   `$CQ<to>:@94835:HT:<CALL>:<from>`        `to` accepted the transfer from `from` (broadcast; `$HA<to>:<from>:<CALL>` is its directed twin)
 *   `#PC<ctl>:<x>:CCP:IH:<CALL>`             "I have": ctl tracks the aircraft (state sync, e.g. right after we connect)
 *   `...:SC:<CALL>:<text>`                   scratchpad as transport: `H270` heading, `S250` speed, `M80` Mach,
 *                                            `R2000` rate, a fix name = direct; value 0 cancels.
 *                                            `$CQ` = the assignment itself (broadcast). `#PC ... CCP:SC` right after an
 *                                            `IH` = the tracking controller replaying what is in force (state sync).
 *   `...:FA:<CALL>:<feet>`                   final (requested) level changed by a controller
 *
 * Times are session log-clock seconds (see src/core/types.ts).
 */

export type TrackingEventType = 'assume' | 'drop' | 'handoff' | 'accept' | 'tracked' | 'reset'

export interface TrackingEvent {
  time: number
  callsign: string
  type: TrackingEventType
  /**
   * assume / drop / tracked: the tracking controller. handoff: the transferring controller.
   * accept: the accepting (new tracking) controller. reset: empty (the pilot disconnected).
   */
  by: string
  /** handoff: the controller the track is offered to. accept: the previous tracking controller. */
  peer?: string
}

export type AssignmentKind = 'heading' | 'direct' | 'speed' | 'mach' | 'rate' | 'finalLevel'

export interface AssignmentEvent {
  time: number
  callsign: string
  kind: AssignmentKind
  /** heading: degrees; speed: knots; mach: hundredths (80 = M.80); rate: ft/min; finalLevel: feet. null = cancelled. Unused for `direct`. */
  value: number | null
  /** `direct` only: the fix name; absent = the direct is no longer in force. */
  fix?: string
  /** Sending controller callsign. */
  by: string
  /**
   * Learned from a state sync of the tracking controller, not from the assignment itself: `by` then says who
   * reported it, and the value may have been assigned by an earlier controller.
   */
  sync?: true
}

/**
 * Flight sector state relative to the recording controller, after the TopSky manual (General, 5.1.1):
 * `concerned` covers its Notified and Coordinated states, `transferred` is its Redundant state.
 */
export type SectorState = 'unconcerned' | 'concerned' | 'assumed' | 'transferred'

/** What is known about an aircraft at one instant. One shared, immutable object per unchanged period. */
export interface ControlInfo {
  /** Absent when the recording client never tracked anything (observer / pilot-side recording): nothing is recoloured. */
  state?: SectorState
  /** Controller tracking the aircraft, if any. */
  owner?: string
  /** Transfer in progress: `in` = offered to us, `out` = offered by us. */
  transfer?: 'in' | 'out'
  /** Other party: who offers it (`in`), who it is offered to (`out`), or who took it over (`transferred`). */
  peer?: string
  /** Assigned heading, degrees (1-360). Mutually exclusive with `direct`. */
  heading?: number
  /** Direct-to fix. */
  direct?: string
  /** Assigned speed, knots. */
  speed?: number
  /** Assigned Mach, hundredths. */
  mach?: number
  /** Assigned rate of climb / descent, ft/min. */
  rate?: number
  /** Cleared level, feet. */
  clearedLevel?: number
  /** Approach clearance instead of a level (TA code 1 = cleared approach, 2 = visual approach). */
  approach?: 'CA' | 'VA'
  /** Final (requested) level set by a controller, feet. */
  finalLevel?: number
}
