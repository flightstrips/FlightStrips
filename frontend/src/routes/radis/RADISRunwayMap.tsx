import {Button} from "@/components/ui/button";
import {HEIGHT, RUNWAY_MAPS, WIDTH, runwayLines} from "./runwayLines";

const percent = (value: number, total: number) => `${value / total * 100}%`;

export function RADISRunwayMap({airport, runways, value, disabled, choose, close}: {
  airport?: string;
  runways: string[];
  value: string;
  disabled: boolean;
  choose: (runway: string) => void;
  close: () => void;
}) {
  const lines = RUNWAY_MAPS[airport?.toUpperCase() ?? ""] ?? runwayLines(runways);
  return <div className="radis-runway-map">
    <svg viewBox={`0 0 ${WIDTH} ${HEIGHT}`} preserveAspectRatio="none" aria-hidden="true">
      {lines.map(line => <line key={line.ends[0].name} x1={line.from.x} y1={line.from.y} x2={line.to.x} y2={line.to.y} style={line.width ? {strokeWidth: line.width} : undefined}/>)}
    </svg>
    {lines.flatMap(line => line.ends).filter(end => runways.includes(end.name)).map(end => <Button
      key={end.name}
      variant="trf"
      type="button"
      className="radis-runway-map-end"
      style={{left: percent(end.at.x, WIDTH), top: percent(end.at.y, HEIGHT)}}
      aria-pressed={value === end.name}
      disabled={disabled}
      onClick={() => choose(end.name)}
    >{end.name}</Button>)}
    <Button variant="darkaction" type="button" className="radis-runway-map-esc" onClick={close}>ESC</Button>
  </div>;
}
