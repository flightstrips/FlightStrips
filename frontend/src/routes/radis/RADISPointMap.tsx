import {useState} from "react";
import {Button} from "@/components/ui/button";
import type {RADISPoint} from "./radisPoints";

// Drawn after the RADIS point picker on a 590 x 533 sheet.
const WIDTH = 590;
const HEIGHT = 533;

const percent = (value: number, total: number) => `${value / total * 100}%`;

export function RADISPointMap({points, disabled, choose, close, allowCustom}: {
  allowCustom: boolean;
  points: RADISPoint[];
  disabled: boolean;
  choose: (point: string) => void;
  close: () => void;
}) {
  // A point that is not on the map is typed in and written with OK.
  const [custom, setCustom] = useState("");
  const customPoint = custom.trim().toUpperCase();
  const valid = !!customPoint && !points.some(p => p.locked && p.name === customPoint);
  return <div className="radis-point-map">
    <div className="radis-point-panel"/>
    <svg viewBox={`0 0 ${WIDTH} ${HEIGHT}`} aria-hidden="true">
      <path className="radis-point-fan" d="M262 245 L113 242 L128 254 L113 266 L262 247 M262 246 L128 254"/>
      <path className="radis-point-fan" d="M314 243 L455 222 L440 236 L455 247 L314 245 M314 244 L440 236"/>
      <line className="radis-point-runway" x1="262" y1="246" x2="314" y2="244"/>
    </svg>
    {points.map(({name, x, y, locked}) => <Button key={name} variant="trf" type="button" className={locked ? "radis-point radis-point-locked" : "radis-point"}
      style={{left: percent(x, WIDTH), top: percent(y, HEIGHT)}} disabled={disabled || locked} onClick={() => choose(name)}>{name}</Button>)}
    {allowCustom && <form className="radis-point-custom" onSubmit={e => {e.preventDefault(); if (!disabled && valid) choose(customPoint);}}>
      <Button variant="darkaction" type="submit" className="radis-point-ok" disabled={disabled || !valid}>OK</Button>
      <input aria-label="Custom point" className="radis-point-input" autoComplete="off" maxLength={8} value={custom} disabled={disabled} onChange={e => setCustom(e.target.value.toUpperCase().replace(/[^A-Z0-9]/g, ""))}/>
    </form>}
    <Button variant="darkaction" type="button" className="radis-point-erase" disabled={disabled} onClick={() => choose("")}>ERASE</Button>
    <Button variant="darkaction" type="button" className="radis-point-esc" onClick={close}>ESC</Button>
  </div>;
}
