import {useState} from "react";
import {Dialog, DialogContent, DialogTitle} from "@/components/ui/dialog";
import {Button} from "@/components/ui/button";
import {useWebSocketStore} from "@/store/store-hooks";
import {formatAltitude, isFractionalFlightLevel, WHOLE_FLIGHT_LEVEL_ERROR} from "@/lib/utils";
import "./radis-altitude-menu.css";

const MAX_ALTITUDE = 60000; // The backend refuses anything higher.

/** Each airport's highest minimum sector altitude, in feet. */
const HIGHEST_MSA: Record<string, number> = {EKBI: 2300, EKYT: 2200};

// The altitude menu, drawn after the ALTITUDE SELECTION sheet. Altitudes are in feet.
export function RADISAltitudeMenu({title, value, submit, close}: {
  title: string;
  /** The strip's cleared altitude, "0" or empty when it has none. */
  value: string;
  submit: (value: string) => void;
  close: () => void;
}) {
  const readOnly = useWebSocketStore(s => s.readOnly);
  const airport = useWebSocketStore(s => s.airport);
  const transitionAltitude = useWebSocketStore(s => s.transitionAltitude);
  const [entry, setEntry] = useState("");
  const [error, setError] = useState("");
  // Three to a row; an airport without a known MSA gets a gap there.
  const presets = [12000, 10000, 8000, 7000, 6000, 5000, 3000, HIGHEST_MSA[airport?.toUpperCase() ?? ""], 2000];
  const current = Number(value);
  // OK writes what is in the text field; with nothing written it closes without a change.
  const send = () => {
    if (readOnly) return;
    if (entry === "") return close();
    const feet = Number(entry);
    if (feet > MAX_ALTITUDE) return setError(`Enter 0–${MAX_ALTITUDE} ft`);
    if (isFractionalFlightLevel(feet, transitionAltitude)) return setError(WHOLE_FLIGHT_LEVEL_ERROR);
    submit(String(feet));
  };
  return <Dialog open onOpenChange={open => !open && close()}>
    <DialogContent className="radis-dialog radis-edit-dialog radis-altitude-menu">
      <DialogTitle className="sr-only">{title}</DialogTitle>
      <form className="radis-altitude-panel" onSubmit={e => {e.preventDefault(); send();}}>
        <div className="radis-altitude-presets">
          {presets.map((feet, i) => feet === undefined
            ? <span key={i}/>
            : <Button key={i} variant="trf" type="button" aria-pressed={current === feet} disabled={readOnly} onClick={() => submit(String(feet))}>{formatAltitude(feet, transitionAltitude)}</Button>)}
        </div>
        <div className="radis-altitude-entry">
          <Button variant="darkaction" type="button" disabled={readOnly} onClick={() => submit("0")}>ERASE</Button>
          {/* An altitude without a button of its own shows as the placeholder. */}
          <input id="radis-menu-value" aria-label={title} autoFocus inputMode="numeric" autoComplete="off" maxLength={5} disabled={readOnly}
            placeholder={current > 0 && !presets.includes(current) ? value : undefined}
            aria-invalid={!!error} aria-describedby={error ? "radis-altitude-error" : undefined}
            value={entry} onChange={e => {setEntry(e.target.value.replace(/\D/g, "")); setError("");}}/>
          <Button variant="darkaction" type="submit" disabled={readOnly}>OK</Button>
        </div>
        {error && <p id="radis-altitude-error" role="alert" className="radis-altitude-error">{error}</p>}
      </form>
    </DialogContent>
  </Dialog>;
}
