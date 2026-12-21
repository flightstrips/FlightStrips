import {useState} from "react";
import {Plane} from "lucide-react";
import {
  amanMutationBlockLabels,
  canInsertAMANFlight,
  isExcludedAMANFlight,
  type AMANCommandIntent,
  type AMANFlight,
  type AMANMutationBlockReason,
} from "@/api/aman";
import type {BoardContext} from "@/api/sessions";
import {AMANManagementDialog, type ManagementProps} from "./AMANManagementDialog";
import {useAMANFlightDetail} from "./useAMANFlightDetail";
import {useManagementCommand} from "./useManagementCommand";
import {AMANInsertBehindDialog} from "./AMANInsertBehindDialog";

interface Props extends ManagementProps {
  board?: BoardContext;
  initialCallsign: string | null;
  sequenceBlock: (flight: AMANFlight) => AMANMutationBlockReason | null;
  allowedFamilies?: ReadonlySet<string>;
  onInformation: (callsign: string) => void;
}

const tabs = ["Sequence", "Trajectory", "Diagnostics"] as const;
const time = (value?: string | null) => value?.slice(11, 19) ?? "—";

function status(flight: AMANFlight) {
  if (isExcludedAMANFlight(flight)) return flight.expedited ? "Expedited" : "Excluded";
  if (flight.lifecycle_state === "planned") return "Preflight";
  if (flight.lifecycle_state === "landed") return "Landed";
  if (flight.lifecycle_state === "removed") return "Removed";
  if (flight.data_status !== "fresh") return flight.data_status === "stale" ? "Stale data" : "Disconnected";
  return flight.slot ? "Sequenced" : "No slot";
}

function Aircraft({flight, command, ...props}: Props & {flight: AMANFlight; command?: string | null}) {
  const {board, state, pending, rejections, onCommand, block} = props;
  const {callsign, slot, feeder_fix: fix} = flight;
  const {detail, loading, error} = useAMANFlightDetail(state.airport, callsign, state.revision, board);
  const [tab, setTab] = useState<(typeof tabs)[number]>("Sequence");
  const [editingFix, setEditingFix] = useState<string | null>(null);
  const [inserting, setInserting] = useState(false);
  const [eta, setETA] = useState("");
  const excluded = isExcludedAMANFlight(flight);
  const busy = Object.values(pending).some((item) => item.callsign === callsign);
  const sequenceBlock = excluded ? block : props.sequenceBlock(flight);
  const editable = !block && !busy && !!fix;
  const sequence = state.flights
    .filter((other) => other.slot && other.slot.runway_group_id === (slot?.runway_group_id ?? flight.runway_group_id))
    .sort((a, b) => a.slot!.sequence - b.slot!.sequence);
  const position = sequence.indexOf(flight);
  const start = Math.max(0, position - 2);
  const basis = detail?.teta_basis;
  // The legacy snapshot can contain a holding pattern ID instead of a fix.
  const holding = detail ? detail.flight.holding_fix : flight.holding_fix?.includes("-") ? null : flight.holding_fix;
  const reason = excluded
    ? "Add this aircraft back to let AMAN calculate its slot."
    : !canInsertAMANFlight(flight)
      ? "Insertion requires an active airborne arrival with current surveillance."
      : flight.star_selection_required
        ? "Choose a STAR entry when inserting this flight."
        : slot
          ? "Position " + slot.sequence + " · " + slot.runway_group_id
          : "Choose the aircraft that must land first.";
  function send(intent: AMANCommandIntent) {
    onCommand(intent);
    setEditingFix(null);
  }
  return (
    <div className="min-w-0">
      <div className="grid gap-2 p-4">
        <div className="flex flex-wrap items-center gap-3">
          <b className="text-2xl">{callsign}</b>
          <span className={slot && flight.data_status === "fresh" ? "text-emerald-800" : "text-amber-800"}>{status(flight)}</span>
          <button className="action ml-auto" onClick={() => props.onInformation(callsign)}>
            Information
          </button>
        </div>
        <div className="flex flex-wrap justify-between gap-1 text-slate-600">
          <span>
            {detail?.flight.origin ?? "—"} → {state.airport} · {flight.aircraft_type ?? detail?.flight.aircraft_type ?? "—"} /{" "}
            {flight.wake_category ?? detail?.flight.wake_category ?? "—"}
          </span>
          <span>
            {detail?.position?.altitude_feet ?? "—"} ft · {detail?.position?.groundspeed_knots ?? "—"} kt
          </span>
        </div>
        <dl className="grid grid-cols-2 gap-0.5 border border-[#aebfb7] bg-white text-center sm:grid-cols-4">
          {[
            ["STAR", flight.assigned_star],
            ["ETA-FF", time(flight.feeder_fix_eta)],
            ["RWY ETA", time(flight.operational_teta)],
            ["RWY STA", time(slot?.time)],
          ].map(([label, value]) => (
            <div className="bg-[#eff1e9]" key={label}>
              <dt className={label === "RWY STA" ? "bg-[#addfe4] py-1 text-xs" : "bg-[#c1d4c8] py-1 text-xs"}>{label}</dt>
              <dd className="py-1 font-semibold">{value || "—"}</dd>
            </div>
          ))}
        </dl>
        <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs">
          <span>
            STAR family · <b>{flight.controller_star_family ?? flight.star_family ?? flight.feeder ?? "—"}</b>
          </span>
          <span>
            Holding fix · <b>{holding ?? "—"}</b>
          </span>
          <span>
            Feeder fix · <b>{fix ?? "—"}</b>
          </span>
        </div>
        {loading && <span role="status">Loading flight detail…</span>}
        {error && (
          <span role="alert" className="text-amber-800">
            Flight detail unavailable. Showing session data.
          </span>
        )}
      </div>
      <div className="management-tabs">
        {tabs.map((name) => (
          <button
            key={name}
            aria-pressed={tab === name}
            onClick={() => {
              setTab(name);
              setEditingFix(null);
            }}
          >
            {name}
          </button>
        ))}
      </div>
      <div className="grid gap-3 p-4">
        {tab === "Sequence" && (
          <>
            <p>{reason}</p>
            {flight.prediction_reason && <p className="text-xs text-amber-900">{flight.prediction_reason}</p>}
          </>
        )}
        {tab === "Trajectory" && (
          <>
            <dl className="facts">
              <div>
                <dt>Filed route</dt>
                <dd>{detail?.flight.filed_route || "—"}</dd>
              </div>
              <div>
                <dt>Direct to</dt>
                <dd>{detail?.flight.direct_to ?? "—"}</dd>
              </div>
              <div>
                <dt>Distance to go</dt>
                <dd>{flight.distance_to_go_nm == null ? "—" : Math.round(flight.distance_to_go_nm) + " NM"}</dd>
              </div>
              <div>
                <dt>ETA-FF source</dt>
                <dd>{flight.feeder_fix_eta_source ?? "—"}</dd>
              </div>
            </dl>
            <div className="flex flex-wrap gap-3">
              {detail?.star_route?.map(({fix, eta}, i) => (
                <span key={i}>
                  <b>{fix}</b> {time(eta)}
                </span>
              ))}
            </div>
          </>
        )}
        {tab === "Diagnostics" && (
          <>
            <dl className="facts">
              <div>
                <dt>Surveillance</dt>
                <dd>{flight.surveillance_fresh === false ? "Stale" : time(detail?.position?.observed_at)}</dd>
              </div>
              <div>
                <dt>Prediction basis</dt>
                <dd>{basis?.prediction_basis || (flight.basic_estimate ? "Basic estimate" : "—")}</dd>
              </div>
              <div>
                <dt>Raw TETA</dt>
                <dd>{time(flight.raw_teta)}</dd>
              </div>
              <div>
                <dt>Operational TETA</dt>
                <dd>{time(flight.operational_teta)}</dd>
              </div>
              <div>
                <dt>Slot basis</dt>
                <dd>{slot?.reason ?? "No committed slot"}</dd>
              </div>
              <div>
                <dt>Freeze protection</dt>
                <dd>{flight.freeze_reason}</dd>
              </div>
              <div>
                <dt>Confidence</dt>
                <dd>{flight.confidence ?? "—"}</dd>
              </div>
            </dl>
            <p>{flight.prediction_reason ?? basis?.degradation_reason ?? basis?.operational_reason}</p>
            {!!basis?.raw_samples.length && (
              <details>
                <summary>Raw samples</summary>
                {basis.raw_samples.map((sample) => (
                  <p key={sample.generated_at}>
                    {time(sample.generated_at)} → {time(sample.teta)}
                  </p>
                ))}
              </details>
            )}
          </>
        )}
        {tab !== "Diagnostics" && (
          <div className="flex flex-wrap gap-2">
            {tab === "Sequence" &&
              (excluded ? (
                <button className="action primary" disabled={!!block || busy} onClick={() => send({type: "aman.resume_flight", callsign})}>
                  Add back to sequence
                </button>
              ) : (
                <button
                  className="action primary"
                  disabled={!!sequenceBlock || busy || !canInsertAMANFlight(flight)}
                  onClick={() => setInserting(true)}
                >
                  Insert behind…
                </button>
              ))}
            <button
              className="action"
              disabled={!editable}
              onClick={() => {
                setETA(flight.feeder_fix_eta?.slice(0, 19) ?? "");
                setEditingFix(fix ?? null);
              }}
            >
              Edit ETA-FF…
            </button>
          </div>
        )}
        {inserting && (
          <AMANInsertBehindDialog
            flight={flight}
            state={state}
            allowedFamilies={props.allowedFamilies}
            disabled={!!sequenceBlock}
            pendingCommands={pending}
            commandRejections={rejections}
            onCommand={onCommand}
            onClose={() => setInserting(false)}
          />
        )}
        {editingFix && editingFix === fix && editable && (
          <div className="grid gap-2">
            <label>
              {fix} ETA (UTC)
              <input type="datetime-local" step="1" value={eta} onChange={(e) => setETA(e.target.value)} />
            </label>
            <div className="flex flex-wrap gap-2">
              <button
                className="action primary"
                disabled={!Number.isFinite(Date.parse(eta + "Z"))}
                onClick={() => send({type: "aman.set_manual_feeder_eta", callsign, feeder_eta: new Date(eta + "Z").toISOString()})}
              >
                Set feeder ETA
              </button>
              <button
                className="action"
                disabled={flight.feeder_fix_eta_source !== "manual"}
                onClick={() => send({type: "aman.reset_manual_feeder_eta", callsign})}
              >
                Reset to predicted
              </button>
              <button className="action" onClick={() => setEditingFix(null)}>
                Cancel
              </button>
            </div>
          </div>
        )}
        {block && (
          <p role="status">
            {sequenceBlock ? "Read-only" : "Feeder ETA unavailable"} · {amanMutationBlockLabels[block]}
          </p>
        )}
        {busy && <p role="status">Waiting for AMAN confirmation…</p>}
        {command === null && <p role="alert">Could not send command.</p>}
        {command && rejections[command] && <p role="alert">{rejections[command].message}</p>}
        {tab === "Sequence" && sequence.length > 0 && (
          <div>
            <div className="flex justify-between border-b border-slate-300 py-1 text-xs text-slate-600">
              <span>{sequence[0].slot!.runway_group_id}</span>
              <span>Runway STA · UTC</span>
            </div>
            {sequence.slice(start, start + 5).map((other) => (
              <div
                key={other.callsign}
                className={
                  "grid grid-cols-[2rem_1fr_1fr_auto] border-b border-slate-300 p-1 " + (other === flight ? "bg-sky-100 font-bold" : "")
                }
              >
                <span>{other.slot?.sequence}</span>
                <b>{other.callsign}</b>
                <span>{other.assigned_star ?? "—"}</span>
                <span>{time(other.slot?.time)}</span>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}

export function AMANAircraftBrowser(props: Props) {
  const {state, initialCallsign, onClose} = props;
  const [selected, setSelected] = useState(initialCallsign ?? state.flights[0]?.callsign);
  const [query, setQuery] = useState("");
  const search = query.trim().toUpperCase();
  const matches = state.flights
    .filter((f) => f.callsign.toUpperCase().includes(search))
    .sort((a, b) => a.callsign.localeCompare(b.callsign));
  const flight = matches.find((f) => f.callsign === selected);
  const submission = useManagementCommand(flight?.callsign, props.onCommand);
  const choose = (id: string) => {
    setSelected(id);
    setQuery("");
  };
  return (
    <AMANManagementDialog title="Aircraft browser" icon={<Plane size={18} />} state={state} onClose={onClose}>
      <div className="grid min-h-[29rem] sm:grid-cols-[14rem_minmax(0,1fr)]">
        <aside className="border-r border-slate-300 bg-slate-100">
          <div className="grid gap-2 p-3">
            <input
              type="search"
              aria-label="Find callsign"
              placeholder="Find callsign"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && matches.length) choose((matches.find((f) => f.callsign === search) ?? matches[0]).callsign);
              }}
            />
            <span className="text-xs uppercase text-slate-600">Session aircraft · {matches.length}</span>
          </div>
          <div className="max-h-44 overflow-y-auto sm:max-h-[min(60dvh,32rem)]">
            {matches.map((f) => (
              <button
                type="button"
                className="grid w-full grid-cols-[1fr_auto] gap-1 border-t border-slate-300 px-3 py-2 text-left hover:bg-sky-100 aria-pressed:border-l-4 aria-pressed:border-l-[#1d5089] aria-pressed:bg-[#d5eafa] aria-pressed:text-[#1d5089]"
                key={f.callsign}
                aria-pressed={f === flight}
                onClick={() => choose(f.callsign)}
              >
                <b>{f.callsign}</b>
                <span className="text-right text-xs">{f.aircraft_type}</span>
                <span className={f.slot && f.data_status === "fresh" ? "text-xs text-emerald-800" : "text-xs text-amber-800"}>
                  {status(f)}
                </span>
                <span className="text-xs">{time(f.slot?.time)}</span>
              </button>
            ))}
          </div>
        </aside>
        {flight ? (
          <Aircraft key={flight.callsign} {...props} {...submission} flight={flight} />
        ) : (
          <p role="status" className="p-5">
            {!matches.length
              ? "No matching aircraft in this session."
              : search
                ? "Select an aircraft or press Enter."
                : "Aircraft unavailable. Select another callsign."}
          </p>
        )}
      </div>
    </AMANManagementDialog>
  );
}
