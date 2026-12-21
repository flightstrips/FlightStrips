import {useState} from "react";
import {PlaneLanding} from "lucide-react";
import {amanMutationBlockLabels, type AMANWakeSpacing} from "@/api/aman";
import {AMANManagementDialog, type ManagementProps} from "./AMANManagementDialog";

const names: Record<string, string> = {L: "Light", M: "Medium", H: "Heavy", J: "Super"};

export function AMANWakeSpacingDialog({state, spacing, pending, rejections, block, onCommand, onClose}: ManagementProps & {spacing: AMANWakeSpacing}) {
  const [draft, setDraft] = useState<{base: number[][]; values: string[][]} | null>(null);
  const [submitted, setSubmitted] = useState<string | null | undefined>();
  const categories = [...spacing.categories];
  const waiting = Object.values(pending).some(command => command.type === "aman.set_wake_spacing");
  const rejection = submitted ? rejections[submitted]?.message : undefined;
  const stale = draft !== null && JSON.stringify(draft.base) !== JSON.stringify(spacing.seconds);
  const disabled = !!block || waiting || stale;
  const values = draft?.values ?? spacing.seconds.map(row => row.map(String));
  const valid = (value: string) => /^\d+$/.test(value) && Number(value) <= spacing.max_seconds;
  const changes = values.flatMap((row, i) => row.flatMap((value, j) =>
    Number(value) === spacing.seconds[i][j] ? [] : [{leader: categories[i], follower: categories[j], seconds: Number(value)}]));
  const invalid = values.some(row => !row.every(valid));

  function edit(i: number, j: number, value: string) {
    const next = values.map(row => [...row]);
    next[i][j] = value;
    setDraft({base: spacing.seconds, values: next});
    setSubmitted(undefined);
  }

  return <AMANManagementDialog title="WTC spacing" icon={<PlaneLanding size={19} />} state={state} onClose={onClose}>
    <div className="grid gap-3 p-4">
      <p>Minimum time between arrivals in <strong>seconds</strong> for all runways in this session. Zero leaves spacing to the arrival rate and other constraints.</p>
      <table className="w-full table-fixed text-center">
        <thead className="text-slate-700">
          <tr><th rowSpan={2} className="w-1/5 text-left">Leader ↓</th><th colSpan={4} className="bg-slate-200 py-1">Follower</th></tr>
          <tr>{categories.map(c => <th key={c} scope="col" className="py-2">{c} <span className="hidden font-normal sm:inline">· {names[c]}</span></th>)}</tr>
        </thead>
        <tbody>{categories.map((leader, i) => <tr key={leader}>
          <th scope="row" className="text-left">{leader} <span className="hidden font-normal sm:inline">· {names[leader]}</span></th>
          {categories.map((follower, j) => {
            const value = values[i][j];
            const changed = value !== String(spacing.seconds[i][j]);
            return <td key={follower} className="p-1">
              <input aria-label={leader + " leading " + follower + " (seconds)"} aria-invalid={!valid(value)}
                className="text-center aria-invalid:ring-2 aria-invalid:ring-red-600 disabled:opacity-70"
                style={changed && valid(value) ? {background: "#dbeafe"} : undefined}
                type="text" inputMode="numeric" disabled={disabled} value={value}
                onChange={event => edit(i, j, event.target.value)} />
            </td>;
          })}
        </tr>)}</tbody>
      </table>
      <div aria-live="polite" className="text-slate-700">
        {block ? amanMutationBlockLabels[block] : waiting ? "Waiting for server confirmation…"
          : stale ? "Spacing changed on another client. Discard edits to load current values."
          : rejection ?? (submitted === null ? "Could not send changes." : invalid
            ? "Enter whole seconds from 0 to " + spacing.max_seconds + "."
            : changes.length ? "Unsaved changes (" + changes.length + ")" : "Showing current session values.")}
      </div>
      <div className="flex flex-wrap gap-2">
        <button className="action" disabled={disabled} onClick={() => {
          setDraft({base: spacing.seconds, values: spacing.defaults.map(row => row.map(String))});
          setSubmitted(undefined);
        }}>Restore defaults</button>
        <button className="action ml-auto" disabled={!draft} onClick={() => {setDraft(null); setSubmitted(undefined);}}>Discard edits</button>
        <button className="action primary" disabled={disabled || invalid || !changes.length} onClick={() => {
          const id = onCommand({type: "aman.set_wake_spacing", changes});
          setSubmitted(id);
          if (id) setDraft(null);
        }}>Apply spacing</button>
      </div>
    </div>
  </AMANManagementDialog>;
}
