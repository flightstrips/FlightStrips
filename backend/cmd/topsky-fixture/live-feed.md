# EKCH TopSky feed

The backend can serve a MAESTRO 1.1 sequence for the LIVE EKCH session.
It leaves EuroScope item 112, plugin settings, and other providers unchanged.
There is no window-message sender or upstream proxy.

## Isolated setup

1. Start with the [offline probe](README.md) to check the installed build.
2. The server enables the feed by default for authoritative EKCH AMAN.
   Check network access before deploying. This is a plain GET
   without authentication. Anyone with access can read callsigns, aircraft
   and flight-plan summary fields, runway order and feeder timing.
3. Request `GET /api/aman/topsky/MAESTRO_sequence_data_EKCH.json`. Check
   the source timestamp and flight identities against that backend's LIVE
   sequence. The session name is fixed, including in development.
4. Only in a separate disposable TopSky profile and plugin directory, try
   these settings, replacing the example host with the isolated server.
   Use the URL directory as in the ESAA provider configuration. The
   filename identifies EKCH. Query parameters cannot change the airport
   or session.

```ini
AMAN_Airports=EKCH
AMAN_URL=https://example.invalid/api/aman/topsky
AMAN_LoadInterval=30
AMAN_MaxDataAge=90
AMAN_MinState=1
AMAN_ShowPastSTA=180
```

TopSky 2.6 beta 6 defaults to a 30-second reload interval. For local tests
set `AMAN_LoadInterval=5` (the minimum). Check the actual filename and
interval in the server access logs. Compare TTLTTG_FF
against the feeder clocks, including a hold, a runway change, loss of feed
and a reconnect. Do not replace a shared provider URL. This endpoint serves
only EKCH. Retain the original profile for ESSA/ESSB or any other provider.
An AMAN window message can disable URL polling. To roll back, close the
test profile. To disable the feed, set `ENABLE_TOPSKY_AMAN_FEED=false`
and restart the backend.

## Publication rules

Each GET reads the current committed session through the AMAN repository.
The endpoint is absent when disabled, without the operational transport
or outside authoritative mode. A health or scope failure, missing session,
repository error, wrong identity, non-authoritative state, future timestamp
or snapshot older than 90 seconds returns HTTP 200 with a fresh empty
sequence. Successful snapshots retain their generation time across polls.
Responses specify no-store. There is no per-client cursor.

A prediction and its input observation must also be at most 90 seconds old.
The physical feeder ETA and landing slot must still be ahead at poll time.
Withdrawn, passed,
unreliable, pending or unmatched routes are excluded. The runway position
is the committed slot sequence, so gaps can remain. Rates are rounded to
seconds per arrival. State 0 means unstable, 1 stable, 2 superstable freeze
and 3 manual or TMA freeze. The minimum-state setting above hides state 0.

The feeder instruction is scheduled crossing minus physical route ETA in
seconds. Initial ETA uses the first retained runway ETA, falling back to
the current physical prediction for older state. Total delay is the slot
minus that baseline. Remaining destination time uses raw TETA. Neither
runway quantity drives the feeder instruction. The snapshot lacks wind
measurements and MAESTRO tolerances, so wind uses the unavailable sentinel
and both tolerance fields are zero.

TopSky URL construction, parser acceptance, display, rounding, fallback and
clearing after an empty sequence or network outage require live validation.
An HTTP response alone does not establish that a previous label has cleared.
