# AMAN terminal configuration

For the vIFF bulk route source, see [viff.md](viff.md).

`ekch-terminal-2613.json` carries the operator-approved STAR-family and feeder-fix mappings from #553 and #605.

AIRAC 2613 applies from 24 December 2026 until 21 January 2027 (exclusive). The EKDK 2613/1 package (`EKDK-Copenhagen_20261224184724-261301-0001`) retains the 2612 EKCH STAR routes and runway geometry. Naviair's [AIRAC AMDT 12/26](https://aim.naviair.dk/media/files/a0kffuev0vg/EK_Amdt_A_2026_12_en.pdf) revises EKCH aerodrome and magnetic-variation reference information and changes the KEMAX departure for runways 22L/22R. The published STARs, primary holding tracks and runway geometry used by AMAN carry through from [AIRAC AMDT 11/26](https://aim.naviair.dk/media/files/ct2vgpz44h2/EK_Amdt_A_2026_11_en.pdf). The STARs end in radar vectoring. The connection to an ILS final fix is a planning approximation.

Update the terminal configuration and the deployed sector file together at each AIRAC rollover. Use the [sector-file acceptance checks](sector.md#validation-and-deployment) with the current file before deploying.

EuroScope's `TESPT4A`, `TESPT3B`, and `TESPT4C` designators join the TESPI family at TNO. The configuration lists each designator on the runways where the sector file defines it.

The nominal holding-to-feeder duration is deliberately absent for these paths because no approved value is available:

- `MONAK/ARRIVAL-30`: `OLPIB` to `KUBIS`
- `TIDVU/ARRIVAL-12`: `TIDVU` to `WUPJA`
- `TIDVU/ARRIVAL-30`: `TIDVU` to `WUPJA`

TODO(#553): add `holdingToFeederSeconds` only after an operator supplies the missing values. Do not substitute zero, another runway's duration, or another ETA.


## Approach admission policy

`approachRelease` configures #887 independently from landing throughput. EKCH uses `targetBuffer: 10`, `taperStart: 6`, `maxAdvanceSeconds: 600`, and `lookaheadSeconds: 120`. These counts are desired buffer settings, not airspace hard limits. Unreleased holds are excluded; outstanding imminent/overdue releases consume the buffer before their aircraft enter the TMA. Disabling the policy stops new advances and retains existing release commitments.

An arrival without a current estimate consumes one place in the planning buffer. AMAN keeps planning releases for eligible traffic and preserves the order of known leaders in the same stream. The header lists arrivals with missing estimates. Airport-wide workload loss or a conflict in existing commitments still pauses automatic promotion.

Deploy reservation-aware AMAN servers before enabling the policy on every server. Older V1 clients can ignore the optional buffer and additional-approach fields. No migration is required: reservations and the session buffer use the existing persisted JSON state.

For recorded VATSIM validation, run `go run ./cmd/aman-accuracy -input <recording-directory> -cache-only -minimum-update-interval 1m -release-buffer -release-metrics <report.json>`. Pin the same navigation-cache database and configuration for both runs. Omit `-release-buffer` for a disabled-policy comparison. The API recordings contain no authoritative holding/direct clearances, so reports compare planned targets and observed traffic, not actual compliance with hypothetical EATs. The replay retains grounded observations through the following calculation tick.
