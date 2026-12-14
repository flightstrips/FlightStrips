import {useState} from "react";
import type {LocalStripCreation} from "@/api/strip-board";
import {useWebSocketStore} from "@/store/store-hooks";
import {Dialog, DialogContent, DialogTitle} from "@/components/ui/dialog";
import {Button} from "@/components/ui/button";
import "./radis-menus.css";

type TextField = Exclude<keyof LocalStripCreation, "requested_altitude" | "runway">;

const EMPTY: LocalStripCreation = {callsign: "", origin: "", destination: "", aircraft_type: "", route: "", registration: "", requested_altitude: 0, runway: "", notes: ""};

// NEW, as on EKCH: the flight-plan dialogue the controller already knows, but
// empty. Only the fields a local strip carries can be typed in; the rest stay
// grey as they do on a strip without them. An empty ADEP or ADES is this
// airport, so a strip with neither is a local circuit.
export function RADISNewFlightPlan({open, close}: {open: boolean; close: () => void}) {
  const airport = useWebSocketStore(s => s.airport);
  const readOnly = useWebSocketStore(s => s.readOnly);
  const runways = useWebSocketStore(s => s.boardDefinition?.runways);
  const create = useWebSocketStore(s => s.createLocalStrip);
  const [plan, setPlan] = useState(EMPTY);
  const [fl, setFl] = useState("");
  const reset = () => {setPlan(EMPTY); setFl("");};
  const dismiss = () => {reset(); close();};
  const canSubmit = !readOnly && plan.callsign.trim().length > 0 && /^\d{0,3}$/.test(fl) && Number(fl) <= 600;
  const submit = () => {
    if (!canSubmit) return;
    const level = Number(fl);
    const local: LocalStripCreation = {
      ...plan,
      callsign: plan.callsign.trim(),
      origin: plan.origin.trim() || airport,
      destination: plan.destination.trim() || airport,
      requested_altitude: Number.isFinite(level) && level > 0 ? level * 100 : 0,
    };
    if (create(local)) dismiss();
  };
  const input = (label: string, name: TextField, maxLength?: number) => <label className="radis-fpl-field"><span>{label}</span>
    <input value={plan[name]} maxLength={maxLength} disabled={readOnly} autoFocus={name === "callsign"} onChange={e => setPlan({...plan, [name]: name === "notes" ? e.target.value : e.target.value.toUpperCase()})}/>
  </label>;
  const empty = (label: string) => <label className="radis-fpl-field"><span>{label}</span><button type="button" disabled/></label>;
  return <Dialog open={open} onOpenChange={o => !o && dismiss()}><DialogContent className="radis-dialog radis-fpl radis-fpl-new"><DialogTitle className="sr-only">New flight plan</DialogTitle>
    <form className="radis-fpl-sheet" onSubmit={e => {e.preventDefault(); submit();}}>
      <fieldset className="radis-fpl-departure"><legend>NEW</legend>
        <div className="radis-fpl-grid radis-fpl-identity">
          {input("C/S", "callsign", 10)}{input("ADES", "destination", 4)}{empty("RNAV")}{empty("SID")}{empty("SSR")}
          <div className="radis-fpl-field"><span>CTOT</span><div className="radis-fpl-slot"><button type="button" aria-label="CTOT source" disabled/><button type="button" aria-label="CTOT UTC" disabled/></div></div>
        </div>
        <div className="radis-fpl-timing">{empty("EOBT")}
          <label className="radis-fpl-field"><span>RWY</span><select value={plan.runway} disabled={readOnly} onChange={e => setPlan({...plan, runway: e.target.value})}><option value=""></option>{runways?.map(r => <option key={r}>{r}</option>)}</select></label>
          {empty("REA")}</div>
        <div className="radis-fpl-performance">{input("TYPE", "aircraft_type", 4)}
          <label className="radis-fpl-field"><span>FL</span><input inputMode="numeric" maxLength={3} value={fl} aria-invalid={Number(fl) > 600} title="Maximum FL600" disabled={readOnly} onChange={e => setFl(e.target.value)}/></label>
          {empty("SPEED")}{empty("STS")}</div>
        <div className="radis-fpl-route"><label className="radis-fpl-field"><span>ROUTE</span><textarea value={plan.route} disabled={readOnly} onChange={e => setPlan({...plan, route: e.target.value.toUpperCase()})}/></label></div>
        <div className="radis-fpl-remarks">{empty("EXTERNAL REMARKS")}</div>
        <div className="radis-fpl-notes">{input("INTERNAL REMARKS", "notes")}{empty("IATA TYPE")}</div>
        <div className="radis-fpl-grid radis-fpl-clearance">{empty("CLIMB GR.")}{empty("HDG")}{empty("ALT")}{empty("DE-ICE")}{input("REG", "registration", 10)}{empty("STAND")}</div>
      </fieldset>
      <fieldset className="radis-fpl-arrival"><legend>ARRIVAL</legend><div className="radis-fpl-grid">{input("ADEP", "origin", 4)}{empty("STAR")}{empty("RWY")}{empty("ETA")}{empty("AOBT")}</div></fieldset>
      <div className="radis-fpl-actions">
        <Button type="button" variant="darkaction" onClick={dismiss}>ESC</Button>
        <Button type="submit" variant="darkaction" disabled={!canSubmit}>OK</Button>
      </div>
    </form>
  </DialogContent></Dialog>;
}
