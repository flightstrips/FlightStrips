# Offline TopSky AMAN probe

For the optional backend endpoint, see [EKCH TopSky feed](live-feed.md).

Use **TTLTTG_FF** to test a scheduled feeder crossing. Keep FlightStrips
EuroScope item 112 for runway G/L. The two can legitimately disagree.
This command prints synthetic JSON to stdout. It reads no session data,
changes no settings and sends no window messages.

## What the fields mean

[TopSky 2.6 beta 6 General B, p. 127](https://github.com/Vatsim-Scandinavia/EKDK-sectorfiles/blob/b1548e2079e04e9649c35d26306a378d2e412a68/DEV%20Files/TopSky26b6/Documentation/Controller/Setup%20B%20%28COOPANS%29/TopSky%20plugin%20for%20EuroScope%20-%20General%20-%20B.pdf)
defines TTL_TTG at a metering fix, TTLTTG_FF at a feeder fix and
TTLTTG_MFX_FF at either. None describes a runway instruction.
[MAESTRO 1.1 Developer Guide, §2.2, pp. 11–12](https://github.com/vatsimspain/Operaciones/blob/016628e05750e4ae92a11c3fa635c3c62d6380ab/LEXX/Plugins/MAESTRO/Documentation/MAESTRO%20plugin%20for%20EuroScope%20-%20Developer%20Guide.pdf)
documents only the feeder instruction in this format.

The fixture uses the backend's ScheduledFeederTime minus the physical
Prediction.RouteFeederETA at ERNOV. The holding-derived crossing already
contains the schedule. Subtracting that same crossing would always give zero.
Missing physical estimates, including older snapshots, suppress the row.
The [EuroScope projection](../../pkg/events/euroscope/aman.go) uses prediction
minus target, with smoothing, approach adjustments and a gain cap for ordinary
G/L, and a separate landing calculation during holds. Negating either value
cannot recover feeder guidance.

MAESTRO uses Unix seconds for data.timestamp and sta_ff, minutes for eet_ff
and seconds for eet_rwy, eet_ades, eet_ff_to_rwy, delay_total and ttlttg_ff.
In the [historical ESSA sample](http://skytry.xyz/max/MAESTRO_sequence_data_ESSA.json)
at timestamp 1791631290, SAS61 had sta_ff 1791631778 and x_eta_ff
1791631767, giving +11 seconds to lose despite delay_total of 2. Passed
rows need not retain that relationship. The command has no dependency on
this mutable feed.

## Run a disposable test

From backend, generate a file in a new temporary directory (PowerShell).

```powershell
$probe = New-Item -ItemType Directory -Path (Join-Path $env:TEMP ([guid]::NewGuid().ToString()))
$file = Join-Path $probe.FullName 'MAESTRO_sequence_data.json'
go run ./cmd/topsky-fixture -mode fresh | Set-Content -Encoding ascii -LiteralPath $file
$file
```

Only in a disconnected simulator with a **separate copy of the plugin
folder and profile**, use a dedicated subfolder beside the copied TopSky DLL.
Copy the file there, away from any MAESTRO writer. Use AMAN_Airports=EKCH
and AMAN_URL=.\probe\MAESTRO_sequence_data.json for a subfolder named
probe. A [sector example](https://github.com/vatsimspain/Operaciones/blob/016628e05750e4ae92a11c3fa635c3c62d6380ab/LECM/Plugins/TopSky/TopSkySettings.txt)
also points at a relative filename. Keep other AMAN senders unloaded.
Match simulator callsigns and destination EKCH, runway 22L via ERNOV.
Compare the three native fields side by side over a reload cycle.

| Callsign | Feeder instruction | Runway delay |
| --- | --- | --- |
| FST101 | +120 s, lose 2 min | 60 s |
| FST102 | −120 s, gain 2 min | 60 s |
| FST103 | 0 s, on time | 60 s |
| FST104 | +11 s, observe rounding | 60 s |

Repeat with each mode, regenerating immediately before copying.

* **stale** starts 660 seconds old with future crossings. Check rejection
  on a clean load. Separately let fresh data age in place and record whether
  already displayed values clear.
* **past** has a current timestamp but FST101's scheduled crossing was
  240 seconds ago. Its physical ETA is still two minutes ahead (−360 s
  guidance), avoiding an independent passed-fix signal. Check that it is
  hidden while FST102 remains visible. Repeat with AMAN_ShowPastSTA=600
  in the disposable copy and check whether FST101 now appears.
* **withdrawn** replaces fresh data with an empty sequence after simulated
  feeder passage. Check for clearing on reload, including the combined field.

[Settings rows 49–56](https://github.com/Vatsim-Scandinavia/EKDK-sectorfiles/blob/b1548e2079e04e9649c35d26306a378d2e412a68/DEV%20Files/TopSky26b6/Documentation/Developer/TopSky_Developer_Guide_Settings.xlsx)
give defaults of 30 seconds between loads, 600 seconds maximum age on load,
180 seconds past scheduled fix time for JSON and minimum state 0. Fixture
state 1 also meets [ESAA's minimum](https://github.com/Vatsim-Scandinavia/ESAA-Sectorfile/blob/9baf2aad076cb0d6a5277f901358e47fe268efba/Plugins/TopSkySettings.txt).
That profile shares one URL across ESSA, ESSB and EKCH. Replacing it risks
losing the other airports. An empty URL selects message-only operation and
receiving AMAN window data disables the URL/file source even if configured.

**Live checks outstanding.** Confirm parser acceptance, sign and rounding,
zero suppression, combined-field fallback and precedence, and all clearing
cases on the installed build. Metering precedence needs a separate known
metering source. Before publishing live data, also verify session selection,
provider coexistence, disconnect and reconnect in isolation. No operational
transport is enabled here.
