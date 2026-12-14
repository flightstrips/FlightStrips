import {useState, type Dispatch, type SetStateAction} from "react";
import {Dialog, DialogContent, DialogTitle} from "@/components/ui/dialog";
import {Button} from "@/components/ui/button";
import {useWebSocketStore} from "@/store/store-hooks";
import {formatAltitude} from "@/lib/utils";
import type {RADISEdit} from "./RADISStrip";
import {RADISRunwayMap} from "./RADISRunwayMap";
import {RADISPointMap} from "./RADISPointMap";
import type {RADISPoint} from "./radisPoints";
import {RADIS_APPROACHES, radisApproach} from "./radisApproaches";
import "./radis-heading-menu.css";

const ALTITUDES = [1500, 2500, 3000, 4000, 5000, 7000];
const HEADINGS = [360, 90, 120, 300, 40, 220];
// The heading menu's keypad, row by row: null leaves a gap. VA and CA replace the heading.
const HEADING_KEYS = [["VA", null, "CA"], ["7", "8", "9"], ["4", "5", "6"], ["1", "2", "3"], ["0", "00"]];
const HEADING_PRESETS: (string | null)[] = ["170", "350", null, "080", "250"];

export function RADISEditDialog({menu, setMenu, submit, point, points = []}: {
  menu: RADISEdit | null;
  setMenu: Dispatch<SetStateAction<RADISEdit | null>>;
  submit: (value?: string) => void;
  /** Writes a departure point from the POINT map into the strip's SID/POINT box. */
  point?: (name: string) => void;
  /** This airport's POINT map; POINT is disabled when it has none. */
  points?: RADISPoint[];
}) {
  const readOnly = useWebSocketStore(s => s.readOnly);
  const runways = useWebSocketStore(s => s.boardDefinition?.runways);
  const sids = useWebSocketStore(s => s.availableSids);
  const transitionAltitude = useWebSocketStore(s => s.transitionAltitude);
  const airport = useWebSocketStore(s => s.airport);
  const [customEntry, setCustomEntry] = useState(false);
  const [pointMap, setPointMap] = useState(false);
  // The heading menu's text field starts empty: the strip's current routing or heading is not copied in.
  const [headingEntry, setHeadingEntry] = useState("");
  const [originalValue] = useState(menu?.value ?? "");
  const field = menu?.field;
  const altitude = field === "altitude";
  const heading = field === "heading" || field === "route_heading";
  const runway = field === "runway";
  const eobt = field === "eobt";
  const clearValue = altitude || field === "heading" || (field === "route_heading" && /^\d{1,3}$/.test(originalValue)) ? "0" : "";
  const keypad = !!menu && ["assigned_squawk", "atd", "endurance_pob"].includes(menu.field);
  const presets = altitude ? ALTITUDES.map(String) : heading ? HEADINGS.map(String) : field === "sid" ? sids.map(s => s.name) : undefined;
  const selectedPreset = presets?.includes(menu?.value ?? "");
  const mode = altitude ? "altitude" : heading ? "heading" : runway ? "runway" : eobt ? "eobt" : keypad ? "keypad" : "text";
  const setValue = (value: string) => {setCustomEntry(true); setMenu(m => m && {...m, value});};
  const append = (key: string) => setMenu(m => m && {...m, value: m.value + key});
  const choose = (value: string) => {if (!readOnly) submit(value);};
  const close = () => {setCustomEntry(false); setMenu(null);};
  const input = <><label className="sr-only" htmlFor="radis-menu-value">{menu?.title}</label><input id="radis-menu-value" autoFocus={!altitude && !heading} inputMode={altitude || keypad || eobt || field === "heading" ? "numeric" : "text"} value={((altitude || heading) && selectedPreset && !customEntry) || (heading && menu?.value === "0") ? "" : menu?.value ?? ""} onChange={e => setValue(e.target.value)} disabled={readOnly}/></>;

  if (field === "approach") {
    const approaches = RADIS_APPROACHES[airport.toUpperCase()] ?? [];
    const current = radisApproach(airport, menu?.value);
    return <Dialog open={!!menu} onOpenChange={open => !open && close()}>
      <DialogContent className="radis-dialog radis-edit-dialog radis-edit-text">
        <DialogTitle className="sr-only">Approach type</DialogTitle>
        <div className="radis-edit-panel">
          <div className="radis-menu-presets">{approaches.map(value => <Button key={value} variant="trf" type="button" aria-pressed={current === value} disabled={readOnly} onClick={() => choose(value)}>{value}</Button>)}</div>
          <div className="radis-dialog-actions"><Button variant="darkaction" type="button" onClick={close}>ESC</Button></div>
        </div>
      </DialogContent>
    </Dialog>;
  }

  if ((heading && pointMap) || field === "point") {
    return <Dialog open={!!menu} onOpenChange={open => !open && close()}>
      <DialogContent className="radis-dialog radis-edit-dialog radis-point-menu">
        <DialogTitle className="sr-only">{field === "point" ? "Point" : "Departure point"}</DialogTitle>
        <RADISPointMap allowCustom={field === "point"} points={points} disabled={readOnly} choose={name => {if (!readOnly) point?.(name);}} close={field === "point" ? close : () => setPointMap(false)}/>
      </DialogContent>
    </Dialog>;
  }

  if (heading) {
    const entry = headingEntry;
    const numeric = /^\d*$/.test(entry);
    const type = (key: string) => setHeadingEntry(numeric ? `${entry}${key}`.slice(0, 3) : key);
    // OK writes what is in the text field; with nothing written it closes without a change.
    const send = () => {
      if (readOnly || !/^(?:\d{0,3}|VA|CA)$/.test(entry) || (numeric && Number(entry) > 360)) return;
      if (entry === "") close();
      else submit(entry);
    };
    return <Dialog open={!!menu} onOpenChange={open => !open && close()}>
      <DialogContent className="radis-dialog radis-edit-dialog radis-heading-menu">
        <DialogTitle className="sr-only">{menu?.title}</DialogTitle>
        <form className="radis-heading-panel" onSubmit={e => {e.preventDefault(); send();}}>
          <div className="radis-heading-top">
            <Button variant="darkaction" type="button" disabled={readOnly} onClick={() => setHeadingEntry("")}>ERASE</Button>
            <input id="radis-menu-value" aria-label={menu?.title} inputMode="numeric" autoComplete="off" value={entry} onChange={e => setHeadingEntry(e.target.value.toUpperCase())} disabled={readOnly}/>
            <Button variant="darkaction" type="button" aria-label="Backspace" disabled={readOnly} onClick={() => setHeadingEntry(entry.slice(0, -1))}>&lt;--</Button>
          </div>
          <div className="radis-heading-keys">
            {HEADING_KEYS.flatMap((row, r) => row.map((key, c) => key === null
              ? null
              : <Button key={key} variant="trf" type="button" style={{gridRow: r + 1, gridColumn: key === "00" ? "2 / span 2" : c + 1}}
                disabled={readOnly} onClick={() => key === "VA" || key === "CA" ? choose(key) : type(key)}>{key}</Button>))}
            {HEADING_PRESETS.map((value, row) => value && <Button key={value} variant="trf" type="button" className="radis-heading-preset"
              style={{gridRow: row + 1}} aria-pressed={menu?.value === String(Number(value))} disabled={readOnly}
              onClick={() => choose(String(Number(value)))}>{value}</Button>)}
            <Button variant="darkaction" type="button" className="radis-heading-point" disabled={readOnly || !point || points.length === 0} onClick={() => setPointMap(true)}>POINT</Button>
          </div>
          <div className="radis-heading-footer">
            <Button variant="darkaction" type="button" onClick={close}>ESC</Button>
            <Button variant="darkaction" type="submit" disabled={readOnly}>OK</Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>;
  }

  return <Dialog open={!!menu} onOpenChange={open => !open && close()}>
    <DialogContent className={`radis-dialog radis-edit-dialog radis-edit-${mode}`}>
      <DialogTitle className="sr-only">{menu?.title}</DialogTitle>
      {runway ? <div className="radis-edit-panel">
        <RADISRunwayMap airport={airport} runways={runways ?? []} value={menu?.value ?? ""} disabled={readOnly} choose={choose} close={close}/>
      </div> : <form onSubmit={e => {e.preventDefault(); submit(menu?.value === "" ? clearValue : undefined);}}>
        <div className="radis-edit-panel">
          {eobt && <div className="radis-edit-caption">EOBT</div>}
          {presets && <div className="radis-menu-presets">{presets.map(value => <Button key={value} variant="trf" type="button" aria-pressed={menu?.value === value} disabled={readOnly} onClick={() => choose(value)}>{altitude ? formatAltitude(Number(value), transitionAltitude) : heading ? value.padStart(3, "0") : value}</Button>)}</div>}
          {<div className={keypad ? "radis-keypad" : "radis-edit-value"}>
            {keypad && ["7", "8", "9", "4", "5", "6", "1", "2", "3", "0"].map(key => <Button variant="trf" type="button" key={key} disabled={readOnly} onClick={() => append(key)}>{key}</Button>)}
            {input}
          </div>}
          {!eobt && <div className="radis-dialog-actions">
            {(altitude || heading) && <Button variant="darkaction" type="button" disabled={readOnly} onClick={() => choose(clearValue)}>ERASE</Button>}
            <Button variant="darkaction" type="button" onClick={close}>ESC</Button>
            {!altitude && !heading && <Button variant="darkaction" type="submit" disabled={readOnly}>OK</Button>}
            {(altitude || heading) && customEntry && <Button className="radis-custom-submit" variant="darkaction" type="submit" disabled={readOnly}>OK</Button>}
          </div>}
        </div>
        {eobt && <Button variant="darkaction" className="radis-eobt-submit" type="submit" disabled={readOnly}>OK</Button>}
      </form>}
    </DialogContent>
  </Dialog>;
}
