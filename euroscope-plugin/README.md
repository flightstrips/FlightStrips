# FlightStrips plugin for EuroScope

This is the FlightStrips for the EuroScope which handles all the communication with the FlightStrips API.

The on-screen FlightStrips panel and departure-clearance popup are automatically kept inside the current radar area. If the saved panel position still needs to be recovered, enter `.fs reset` in EuroScope's command line to move it back near the top-left corner and reopen it.

The expanded panel always shows `Master: <callsign>` below the connection status, even when Stats is collapsed. This identifies the controller whose EuroScope runway configuration governs the session. It shows `Master: None` when connected without a known master, and `Master: Unknown` while disconnected or reconnecting rather than displaying a stale callsign.

## AMAN tag visibility

The **AMAN G/L** tag shows time-to-gain/time-to-lose guidance to eligible controllers when they track the aircraft or EuroScope reports that it is inside or will enter their active sectors. EKDK FMP can also see guidance for untracked arrivals outside its active sectors.

Set `amanGainLossCallsigns` under the airport's section in `flightstrips_config.ini`. The shipped EKCH setting includes EKDK controllers, ESMM APP/CTR positions, and `ESMS_APP`.

```ini
[airports.ekch]
callsignPrefixes = ekch ekdk
masterExcludedCallsignPrefixes = esmm_ esms_app
amanGainLossCallsigns = EKDK_* ESMM_APP ESMM_CTR ESMM_*_APP ESMM_*_CTR ESMS_APP
```

`callsignPrefixes` associates controllers with the airport. `amanGainLossCallsigns` controls tag visibility. The tag list is case-insensitive, uses whitespace-separated entries, and allows one `*` per entry to match any number of characters. An empty or missing list disables the tag for that airport. Reload the plugin after editing the file. The loader installs the release's INI alongside the DLL during updates, so keep any local changes to reapply after an update.

`masterExcludedCallsignPrefixes` requires server confirmation that matching callsigns are excluded from master election at that airport. This setting also enables automatic association for positions that match `amanGainLossCallsigns` there. Older backends omit the confirmation, so those positions join once the [EKCH backend master policy](../backend/config/airports/ekch.airport.yaml) is deployed and the plugin reconnects.

The existing destination-airport, holding-release, and inside-TMA rules still apply.

## Runway occupancy for other plugins

At airports with a RUNWAY bay (EKBI and EKYT), the plugin shares which strips are on a runway with other plugins in the same EuroScope, such as INSERO RCMS. A strip counts while it is in the bay. A departure to another airport stops counting once it has an ATD.

The strips are in a named file mapping, `Local\FlightStrips.RunwayOccupancy.<EuroScope process ID>`, of 8192 bytes:

| Offset | Type | Contents |
| --- | --- | --- |
| 0 | uint32 | Layout version, 1 |
| 4 | uint32 | Sequence number, odd while the plugin writes. Read it before and after the text, and retry if it changed or is odd |
| 8 | uint32 | Length of the text in bytes |
| 12 | char[8180] | ASCII text, one line per entry |

Each connected airport has a line with its ICAO code alone, such as `EKYT`, and one line per strip, such as `EKYT 08L SAS123`. The runway is `-` when the strip has none. An airport without a line is not connected, so its occupancy is unknown. Open the mapping for each read and close it again.

## Force release a tower tag

If a tag is stuck with a FlightStrips tower controller, a Departure, Approach, or Centre controller can send **ROF** from TopSky and then assume the released tag normally. The tower's plugin handles the `/ROF/<aircraft>/<requesting controller>` scratchpad pulse and ends EuroScope tracking when the pulse matches a valid live flight tracked locally by an online `_TWR` controller at facility 4. The named requester must be online as `_DEP` or `_APP` at facility 5, or `_CTR` at facility 6. Split callsigns are supported and role suffixes are case-insensitive.

Observers, DEL/GND requests, and DEP/APP/CTR-owned tags do not trigger a release. Normal airborne-to-airborne ROF coordination continues as usual. The requester assumes the tag in EuroScope, and existing tracking synchronization handles FlightStrips strip ownership. TopSky's broadcast pulse names a controller position in the payload and carries no authenticated sender identity.

Release is handled on the tracking EuroScope instance without requiring a FlightStrips backend connection or radar correlation. Only the native tag is released; a failed release is logged and does not trigger a backend ownership change.

### Implementation path

- Normal transfers originate in `backend/internal/services/strip_coordination.go` and are applied through `MessageService::HandleCoordinationHandoverEvent` (`StartTracking` / `InitiateHandoff`) and `HandleEsAssumeOnlyEvent` (`AcceptHandoff`).
- ROF recovery runs in `GroundTagReleaseHandler::ControllerFlightPlanDataEvent`, registered with the unfiltered flight-plan event handlers, and calls `EndTracking` after validating the pulse and controller roles. The main plugin only dispatches events; recovery does not require radar relevance, a pending transfer, or a matching next-controller route, since those may be the broken state being recovered.
- `FlightPlanService::OnTimer` detects the resulting tracking-controller change. `StripService.HandleTrackingControllerChanged` preserves strip ownership on release and handles the subsequent assumption through existing coordination and bay-movement rules.

### Native verification checklist

Use a test session with two EuroScope instances; unit tests cannot exercise live VATSIM tracking or TopSky's transient scratchpad delivery.

- Track a departure on TWR with a stuck outgoing handoff. Send ROF from a facility 5 DEP position and verify that TWR releases the tag and DEP can assume it normally. Repeat with split callsigns such as `EKCH_A_TWR` and `EKCH_N_DEP`.
- Repeat the release and assumption from APP at facility 5 and CTR at facility 6.
- Confirm the tag is released only on its tracking instance, including when that instance is not the FlightStrips master or has no backend connection.
- Confirm that airborne-to-airborne ROF follows normal coordination and keeps the current tag owner until the controller transfers it. Confirm the Tower tag stays tracked for DEP requests with a facility other than 5, DEL/GND requests, and observer requests.
- Confirm malformed pulses or a pulse naming another aircraft do not drop the selected tag, and normal scratchpad/holding updates continue to work.
- After assumption, check that FlightStrips receives the tracking-controller update and completes the existing coordination/bay transition.

## AMAN holding release time

The `EAT` tag item and flight-list column show AMAN's calculated holding release in UTC (`HHMM`) as soon as a fresh, authoritative time is available for the arrival. This works before a TopSky hold is entered and with EAT writeback disabled. Without a current AMAN holding time, the item uses the existing shared or TopSky EAT if available. An approach forecast alone leaves the item blank.

During an active TopSky hold, `AMAN G/L` compares the predicted landing time from the aircraft's current position via the next fix with its assigned runway slot. By default, a loss over four minutes keeps the tag blank. Exactly four minutes shows `L04`. The tag updates as the aircraft moves, independently of EAT, and stays blank without guidance. With older servers it uses ordinary AMAN guidance with the same display preference. Outside a hold, losses over four minutes remain visible.

To see TTL/TTG throughout a hold, expand the FlightStrips panel in EuroScope and check **G/L throughout hold** above **Stats**. Uncheck it to restore the four-minute cutoff. The choice takes effect on the next refresh and is saved locally in the `[aman]` section of `flightstrips_user.ini` as `continuous_hold_guidance`. It does not change EAT or other controllers' displays.

The usual arrival, controller, tracking and TMA visibility rules apply. Stale or disconnected data is grey, as with other AMAN guidance.

## Credit

Many parts of the plugin is inspired by the [UK Controller Plugin](https://github.com/VATSIM-UK/uk-controller-plugin)

