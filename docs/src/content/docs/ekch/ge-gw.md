---
title: GE + GW
description: Kastrup Ground East + West — tower ground scope, bays, and strip flows.
sidebar:
  order: 6
---

![Kastrup Ground East + West](../../../assets/ekch/ge-gw.jpg)

**GE + GW** is the tower ground scope for **EKCH_GW_TWR** (118.580) and **EKCH_GE_TWR** (121.830), using the **TWR aspect** layout. It covers runway and taxi logic while coordinating with apron and delivery.

Strips live in **bays** that are **ACTIVE** or **LOCKED**. Use **REQ** where the bay allows; fully locked strip types cannot be requested.

## Bay overview

| Bay | Strip type | Notes |
| --- | --- | --- |
| **Messages** | Messages | Coordination / free-text. |
| **Final** | `TWR-ARR` | Arrival finals — force assume gives GE+GW ownership. See [TE + TW](/ekch/te-tw/) for detail. |
| **RWY ARR** | `TWR-ARR` | Runway arrival segment. Can be REQ. |
| **TWY ARR** | `APN-ARR` | Apron arrival taxi. Can be REQ. |
| **Startup** | `APNPUSH` | Cleared departures; labelled **STARTUP-TWR**. If any apron position is online, limited to stands **G110–G137**, **W1**, and **AS**; otherwise all stands. |
| **Push back (TWR)** | `APNPUSH` | Release / direction from the pushback map moves the strip here; opens the TWR taxi map. |
| **TWY DEP (TWR)** | `TWR-DEP` | Synced with apron TWY DEP-LWR; may use different strip designs. Can be REQ from TWY DEP-LWR. SI to next sector applies. |
| **RWY DEP** | `TWR-DEP` | Departures on the runway segment. |
| **Airborne** | `TWR-DEP` | After departure. |
| **De-ice A** | `APNPUSH` | Same strip family; mostly manual moves between active bays. |
| **CLR DEL** | Uncleared | Small strips while another apron controller is online; full-size otherwise. Cannot be selected or dragged. |
| **Stand** | `APN-ARR` | Gate / stand; active. |

## Departures

Startup → Push back (TWR) via pushback map → TWY DEP (TWR) / De-ice A as needed. TWY DEP (TWR) and apron TWY DEP-LWR stay in sync.

The complete departure route contains GE or GW followed by **TW** for 22R/04L and **TE** for 04R/22L/12/30. While landing **12** or **30**, G-stand departures to **22R** taxi via the apron: GE → AD → GW → TW. TWY DEP SI creates pending coordination to that next logical step. The actionable target is the primary carrying its frequency.

When a departure moves from RWY DEP to AIRBORNE above 200 ft AGL, Flight Strips attempts to initiate coordination and an EuroScope handoff to the SID's available departure or approach controller. Ownership remains with the sending controller until the handoff is accepted. An existing coordination is not replaced.

## Arrivals

For 04L arrivals to apron stands, the default route is **TW → GW → AA**; from GE it continues **GE → GW → AA**. Cargo and W1 retain their separate routes. When landing **12** or **30**, the assigned stand and landing runway decide the order of controllers:

| Stands | Landing 12 | Landing 30 |
|---|---|---|
| A, B, C, D, E, F, H | TE → GW → AA | TE → AA |
| G | TE → GW | TE → AA → GW |
| W1, RI, RII, RIII | TE → GW → AA → GW | TE → GW |
| APRON SOUTH | TE → GW | TE → GW |

TE keeps the strip until it hands it over, also when the aircraft vacates on the GW side of the runway. The route does not depend on the departure runway.

When landing **04R**, **22L** or **22R**, North-stand TWY ARR SI targets **AA 121.630**; East/South and West arrivals have no GE/GW handover target. Final and RWY ARR (`TWR-ARR`) landing workflow and runway colour rules are documented in [TE + TW](/ekch/te-tw/).

## Uncleared strips

All uncleared strips sit in **CLR DEL** (no airline split in this scope), with the same behaviour as [CLR DEL](/ekch/clr-del/).

## Related

- [AA + AD](/ekch/aa-ad/) — combined apron scope
- [TE + TW](/ekch/te-tw/) — tower east + west (finals, runway, airborne detail)
