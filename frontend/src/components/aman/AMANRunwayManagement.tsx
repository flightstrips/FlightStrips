import {useState} from "react";
import {PlaneLanding} from "lucide-react";
import {amanMutationBlockLabels, getActiveAMANRunwayGroups, type AMANFlight, type AMANRunwayGroup} from "@/api/aman";
import {AMANManagementDialog, type ManagementProps} from "./AMANManagementDialog";
import {
  previewInterval,
  propose,
  protection,
  removal,
  runwayTabs,
  schedule,
  type Proposal,
  type RunwayDraft,
  type RunwayMode,
  type RunwayTab,
  type ScheduleItem,
} from "./runwayManagement";

export interface RunwayContext {
  tab: RunwayTab;
  callsign?: string;
  runway?: string;
}

function clock(value: number | string, today: string) {
  const iso = new Date(value).toISOString();
  return (iso.startsWith(today) ? "" : iso.slice(5, 10) + " ") + iso.slice(11, 19);
}

function interval(item: ScheduleItem, day: string) {
  return clock(item.start, day) + (item.end ? "–" + clock(item.end, day) : item.end === null ? " onwards" : "");
}

function draftFor(group: AMANRunwayGroup, context: RunwayContext, now: string, anchor?: AMANFlight): RunwayDraft {
  const start = Math.ceil(Date.parse(now) / 60000) * 60000;
  const endFrom = context.tab === "Closure" && anchor?.slot ? Date.parse(anchor.slot.time) : start;
  return {
    tab: context.tab,
    mode: context.tab === "Closure" && context.callsign ? "After aircraft" : "Time block",
    anchor: context.callsign ?? "",
    placement: "after",
    count: "2",
    minutes: "5",
    indefinite: false,
    start: new Date(start).toISOString().slice(0, 16),
    end: new Date(endFrom + 5 * 60000).toISOString().slice(0, 16),
    reason: "",
    label: "",
    rate: String(group.active_rate_per_hour ?? ""),
  };
}

function Preview({
  day,
  proposal,
  flights,
  tab,
  group,
}: {
  day: string;
  proposal: Proposal | string;
  flights: AMANFlight[];
  tab: RunwayTab;
  group: AMANRunwayGroup;
}) {
  if (typeof proposal === "string") return <p role="status">{proposal}</p>;
  const {after, estimate, intent} = proposal;
  const {start, end, merged} = previewInterval(proposal, group);
  const rate = intent.type === "aman.set_rate";
  const format = (at: number) => clock(at, day);
  const hits = new Set(
    flights.filter((flight) => {
      const at = Date.parse(flight.slot!.time);
      return !rate && !(estimate && !end) && (after ? at > start : at >= start) && (end === undefined || at < end);
    }),
  );
  const cascades = intent.type === "aman.create_gap" && hits.size > 0;
  const protectedFlights = flights.filter(
    (f) => protection(f) !== "none" && (hits.has(f) || (cascades && Date.parse(f.slot!.time) >= start)),
  );
  const first = flights.findIndex((f) => Date.parse(f.slot!.time) >= start);
  const offset = Math.max(0, Math.min(flights.length - 5, first === -1 ? flights.length : first - 1));
  const color = tab === "Closure" ? "border-red-700 bg-red-100 text-red-900" : "border-amber-700 bg-amber-100 text-amber-950";
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <b className="text-lg">
          {after ? "After " + after : format(proposal.start)}
          {proposal.end !== undefined ? " – " + format(proposal.end) : tab === "Closure" ? " onwards" : ""}
        </b>
        {intent.type === "aman.set_rate" ? (
          <span>{intent.arrivals_per_hour} arrivals/h</span>
        ) : intent.type === "aman.create_gap" && intent.slot_count ? (
          <span>{intent.slot_count} slots · estimate</span>
        ) : proposal.end && !after ? (
          <span>{Math.round((proposal.end - proposal.start) / 60000)} min</span>
        ) : null}
      </div>
      {merged && end !== undefined && (
        <p>
          {estimate ? "Estimated merged GAP" : "Merged GAP"} · {format(start)} – {format(end)}
        </p>
      )}
      <div className="my-2 flex justify-between text-xs text-slate-600">
        <span>Current slots</span>
        {!rate && <b>{after || estimate ? "Potential impact" : hits.size + " in block"}</b>}
      </div>
      <div className="max-h-56 overflow-y-auto">
        {flights.slice(offset, offset + Math.max(5, hits.size + 2)).map((flight) => (
          <div
            key={flight.callsign}
            className={
              "flex flex-wrap items-center gap-2 border-b border-slate-300 p-2 text-xs " +
              (hits.has(flight) ? "border-l-4 " + color : "bg-white")
            }
          >
            <span>{format(Date.parse(flight.slot!.time))}</span>
            <b className="grow">{flight.callsign}</b>
            {protection(flight) !== "none" ? "Protected" : hits.has(flight) ? (after || estimate ? "May move" : "In block") : ""}
          </div>
        ))}
        {!flights.length && "No scheduled arrivals."}
      </div>
      <p className="mt-2 text-xs text-slate-600">
        {after && "AMAN determines the next available opportunity. "}
        {estimate && !end && "No active rate available for the preview. "}
        {protectedFlights.length > 0 && <span>Protected · {protectedFlights.map((f) => f.callsign).join(", ")}. </span>}
        Later arrivals may move, including protected traffic. AMAN calculates the final sequence.
      </p>
    </>
  );
}

type Props = ManagementProps & {context: RunwayContext};

export function AMANRunwayManagement(props: Props) {
  const {state, context, onClose} = props;
  const active = getActiveAMANRunwayGroups(state);
  const [activeTab, setActiveTab] = useState(context.tab);
  const [id, setID] = useState(context.runway ?? active[0]?.id ?? state.runway_groups[0]?.id);
  const group = state.runway_groups.find((g) => g.id === id);
  // An unconfirmed rate can outlive a second request. Keep its ID for a
  // delayed rejection, even if the controller switches runways.
  const [submitted, setSubmitted] = useState<Record<string, (string | null)[]>>({});
  const send: ManagementProps["onCommand"] = (intent) => {
    const command = props.onCommand(intent);
    setSubmitted((previous) => ({
      ...previous,
      [id]: [...(previous[id] ?? []).filter((key) => key && props.pending[key]), command],
    }));
    return command;
  };
  return (
    <AMANManagementDialog title="Runway management" icon={<PlaneLanding size={19} />} state={state} onClose={onClose}>
      <div className="flex flex-wrap items-center justify-between gap-2 bg-slate-100 px-4 py-2">
        <label className="!flex items-center whitespace-nowrap">
          Runway
          <select value={group?.id ?? ""} onChange={(event) => setID(event.target.value)}>
            {!group && <option value="">Select runway</option>}
            {state.runway_groups.map((g) => (
              <option key={g.id} value={g.id}>
                {g.id.replace(/^ARRIVAL-/, "")}
              </option>
            ))}
          </select>
        </label>
        {group && (
          <span>
            {active.includes(group) ? "Active" : "Inactive"} ·{" "}
            {group.active_rate_per_hour ? group.active_rate_per_hour + " arrivals/h" : "Rate unavailable"}
          </span>
        )}
      </div>
      {group ? (
        <RunwayEditor
          key={group.id}
          {...props}
          onCommand={send}
          submitted={submitted[id] ?? []}
          context={{...context, tab: activeTab}}
          group={group}
          onTab={setActiveTab}
        />
      ) : (
        <p className="p-4">Runway unavailable.</p>
      )}
    </AMANManagementDialog>
  );
}

function RunwayEditor({
  group,
  state,
  context,
  block,
  onCommand,
  pending,
  rejections,
  submitted,
  onTab,
}: Props & {submitted: (string | null)[]; group: AMANRunwayGroup; onTab: (tab: RunwayTab) => void}) {
  const day = state.generated_at.slice(0, 10);
  const initialAnchor = state.flights.find((f) => f.callsign === context.callsign && f.slot?.runway_group_id === group.id);
  const [draft, setDraft] = useState(() => draftFor(group, context, state.generated_at, initialAnchor));
  const [review, setReview] = useState<string | null>(null);
  const [remove, setRemove] = useState<ScheduleItem | null>(null);
  const {tab, mode} = draft;
  const items = schedule(group);
  const flights = state.flights
    .filter((f) => f.slot?.runway_group_id === group.id)
    .sort((a, b) => Date.parse(a.slot!.time) - Date.parse(b.slot!.time));
  // Closure and Extra Flight resolve the next opportunity on the server.
  // Aircraft GAPs instead construct a literal interval around the slot.
  const anchors = flights.filter(
    (f) =>
      f.lifecycle_state !== "landed" &&
      f.lifecycle_state !== "removed" &&
      f.sequence_disposition !== "desequenced" &&
      f.slot?.revision === state.revision &&
      f.runway_group_id === group.id &&
      (tab !== "GAP" || Date.parse(f.slot!.time) >= Date.parse(state.generated_at)),
  );
  const anchor = anchors.find((f) => f.callsign === draft.anchor);
  const proposal = propose(draft, group, anchor);
  const reasonNeeded = tab !== "Arrival rate" && !(tab === "GAP" && mode === "Aircraft");
  const validRemoval =
    remove &&
    items.some(
      (item) =>
        item.id === remove.id &&
        item.tab === remove.tab &&
        item.start === remove.start &&
        item.end === remove.end &&
        item.label === remove.label,
    );
  const intent = remove
    ? validRemoval && removal(group, remove, draft.reason)
    : typeof proposal === "string" || (reasonNeeded && !draft.reason.trim())
      ? null
      : proposal.intent;
  // A review is tied to the actual placement, not to unrelated revisions.
  const signature = JSON.stringify([
    proposal,
    group.active_rate_per_hour,
    flights.map((f) => [f.callsign, f.slot?.time, protection(f)]),
    items,
  ]);
  const changed = review !== null && review !== signature;
  const runwayPending = Object.values(pending).filter((p) => p.runway_group_id === group.id);
  // Older publishers omit future rates. Repeating an existing rate then
  // produces neither a revision nor a rejection. Only gate the exact retry.
  const unconfirmed = runwayPending.filter((p) => p.type === "aman.set_rate" && group.scheduled_rates === undefined);
  const repeat =
    intent &&
    intent.type === "aman.set_rate" &&
    unconfirmed.some((p) => p.arrivals_per_hour === intent.arrivals_per_hour && p.effective_at === intent.effective_at);
  const busy = runwayPending.some(
    (p) =>
      !unconfirmed.includes(p) &&
      [
        "aman.create_gap",
        "aman.remove_gap",
        "aman.create_runway_closure",
        "aman.remove_runway_closure",
        "aman.create_capacity_reservation",
        "aman.remove_capacity_reservation",
        "aman.set_rate",
      ].includes(p.type),
  );
  const disabled = !!block || busy;
  const issues = submitted.map((key) => (key === null ? "Command could not be sent." : rejections[key]?.message)).filter(Boolean);

  function reset(next: RunwayTab) {
    onTab(next);
    setRemove(null);
    setReview(null);
    setDraft(draftFor(group, {...context, tab: next}, state.generated_at, initialAnchor));
  }
  function submit() {
    if (!intent || disabled || repeat || changed) return;
    if (!review && !remove) {
      setReview(signature);
      return;
    }
    const commandID = onCommand(intent);
    if (commandID) reset(tab);
  }
  const input = (key: "start" | "end" | "count" | "minutes" | "label" | "reason" | "rate", label: string) => {
    const date = key === "start" || key === "end";
    const text = key === "reason" || key === "label";
    return (
      <label>
        {label}
        <input
          type={date ? "datetime-local" : text ? "text" : "number"}
          min={!date && !text ? 1 : undefined}
          value={draft[key]}
          onChange={(event) => setDraft({...draft, [key]: event.target.value})}
        />
      </label>
    );
  };
  const modes = (choices: RunwayMode[]) => (
    <div className="management-tabs text-xs">
      {choices.map((choice) => (
        <button key={choice} aria-pressed={mode === choice} onClick={() => setDraft({...draft, mode: choice})}>
          {choice}
        </button>
      ))}
    </div>
  );
  const selectAircraft = (
    <label>
      {mode === "Aircraft" ? "Aircraft callsign" : "After aircraft"}
      <select value={anchor?.callsign ?? ""} onChange={(event) => setDraft({...draft, anchor: event.target.value})}>
        <option value="">{anchors.length ? "Select aircraft" : "No available aircraft"}</option>
        {anchors.map((f) => (
          <option key={f.callsign} value={f.callsign}>
            {f.callsign} · {clock(f.slot!.time, day)}
          </option>
        ))}
      </select>
    </label>
  );
  const action = {GAP: "Insert GAP", Closure: "Insert closure", "Extra Flight": "Reserve slot", "Arrival rate": "Set rate"}[tab];
  return (
    <>
      <div className="management-tabs">
        {runwayTabs.map((name) => (
          <button key={name} aria-pressed={name === tab} onClick={() => reset(name)}>
            {name}
          </button>
        ))}
      </div>
      <div className="grid sm:grid-cols-[54%_46%]">
        <section className="grid content-start gap-3 p-4">
          <h3 className="text-lg font-semibold">{remove ? "Remove " + remove.tab + "?" : review ? "Review " + tab : action}</h3>
          {remove ? (
            <>
              <b>
                {interval(remove, day)} UTC · {remove.label}
              </b>
              {remove.tab !== "GAP" && input("reason", "Reason for removal")}
              {!validRemoval && <p role="alert">This block changed or was removed. Select it again.</p>}
            </>
          ) : review ? (
            <>
              <dl className="facts">
                <div>
                  <dt>Runway</dt>
                  <dd>{group.id}</dd>
                </div>
                {mode === "Aircraft" && (
                  <div>
                    <dt>Placement</dt>
                    <dd>
                      {draft.minutes} min {draft.placement} {draft.anchor}
                    </dd>
                  </div>
                )}
                {tab === "Extra Flight" && (
                  <div>
                    <dt>Label</dt>
                    <dd>{draft.label.trim() || "FLIGHT"}</dd>
                  </div>
                )}
                {tab !== "Arrival rate" && (
                  <div>
                    <dt>Reason</dt>
                    <dd>{draft.reason.trim() || "Aircraft spacing"}</dd>
                  </div>
                )}
              </dl>
              {changed && <p role="alert">Runway or traffic changed. Go back and review the current placement.</p>}
            </>
          ) : (
            <>
              {tab === "GAP" && (
                <>
                  {modes(["Time block", "Slot count", "Aircraft"])}
                  {mode === "Aircraft" ? (
                    <>
                      {selectAircraft}
                      <div className="grid grid-cols-2 gap-2">
                        <label>
                          Placement
                          <select
                            value={draft.placement}
                            onChange={(e) => setDraft({...draft, placement: e.target.value === "before" ? "before" : "after"})}
                          >
                            <option value="before">Before</option>
                            <option value="after">After</option>
                          </select>
                        </label>
                        {input("minutes", "Minutes")}
                      </div>
                    </>
                  ) : (
                    <>
                      {input("start", "Start (UTC)")}
                      {mode === "Slot count" ? input("count", "Slots") : input("end", "End (UTC)")}
                    </>
                  )}
                </>
              )}
              {tab === "Closure" && (
                <>
                  {modes(["Time block", "After aircraft"])}
                  {mode === "After aircraft" ? selectAircraft : input("start", "Start (UTC)")}
                  {!draft.indefinite && input("end", "End (UTC)")}
                  <label className="!flex items-center">
                    <input
                      type="checkbox"
                      checked={draft.indefinite}
                      onChange={(e) => setDraft({...draft, indefinite: e.target.checked})}
                    />
                    No end time
                  </label>
                </>
              )}
              {tab === "Extra Flight" && (
                <>
                  <p>Reserve one landing opportunity without creating an aircraft.</p>
                  {selectAircraft}
                  {input("label", "Label (optional)")}
                </>
              )}
              {tab === "Arrival rate" ? (
                <>
                  {input("start", "Effective from (UTC)")}
                  {input("rate", "Arrivals per hour")}
                </>
              ) : (
                input("reason", reasonNeeded ? "Operational reason" : "Operational reason (optional)")
              )}
            </>
          )}
        </section>
        <aside className="border-l border-slate-300 bg-slate-100 p-4">
          <div className="mb-2 text-xs font-medium uppercase tracking-wide text-slate-600">
            {remove ? "Selected block" : "Preview"} · {group.id} · UTC
          </div>
          {remove ? (
            <p>
              {remove.tab} · {interval(remove, day)}
              <br />
              Removing the block releases reserved capacity.
            </p>
          ) : (
            <Preview day={day} proposal={proposal} tab={tab} flights={flights} group={group} />
          )}
        </aside>
      </div>
      <div className="flex flex-wrap items-center justify-end gap-2 border-y border-slate-300 p-3">
        <div className="mr-auto text-xs">
          {block && <p role="status">Read-only · {amanMutationBlockLabels[block]}</p>}
          {busy && <p role="status">Waiting for the confirmed schedule…</p>}
          {unconfirmed.map((rate) => (
            <p role="status" key={rate.command_id}>
              Rate unconfirmed · {rate.arrivals_per_hour} arrivals/h {rate.effective_at && clock(rate.effective_at, day)} UTC
            </p>
          ))}
          {issues.length > 0 && (
            <p role="alert" className="text-red-800">
              {issues.join(" · ")}
            </p>
          )}
          {!block && !busy && !issues.length && !draft.reason.trim() && (remove ? remove.tab !== "GAP" : reasonNeeded) && (
            <span>Enter a reason to continue.</span>
          )}
        </div>
        <button className="action" onClick={() => (review ? setReview(null) : reset(tab))}>
          {review ? "Back" : remove ? "Cancel" : "Reset"}
        </button>
        <button className="action primary" disabled={!intent || disabled || !!repeat || changed} onClick={submit}>
          {remove ? "Confirm removal" : review ? action : "Review " + tab}
        </button>
      </div>
      <section className="grid gap-2 p-4">
        <h3 className="font-semibold">Scheduled changes · {group.id}</h3>
        {group.gaps === undefined && <p>GAP state unavailable from this server.</p>}
        {!items.length && <span className="text-slate-600">No scheduled changes reported.</span>}
        {items.map((item) => (
          <div key={item.tab + item.id} className="flex flex-wrap items-center gap-2 border-t border-slate-300 pt-2 text-xs">
            <b>{interval(item, day)}</b>
            <span
              className={
                item.tab === "Closure"
                  ? "bg-red-100 p-1 text-red-900"
                  : item.tab === "GAP"
                    ? "bg-amber-100 p-1 text-amber-900"
                    : "bg-sky-100 p-1 text-sky-900"
              }
            >
              {item.tab}
            </span>
            <span className="grow">{item.label}</span>
            {item.tab !== "Arrival rate" && (
              <button
                className="action"
                aria-label={"Remove " + item.tab + " " + item.label}
                disabled={disabled}
                onClick={() => {
                  reset(item.tab);
                  setRemove(item);
                }}
              >
                Remove
              </button>
            )}
          </div>
        ))}
      </section>
    </>
  );
}
