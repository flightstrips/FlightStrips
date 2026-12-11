import {Dialog, DialogContent, DialogTitle} from "@/components/ui/dialog";
import {Button} from "@/components/ui/button";
import {HEIGHT, TAXI_MAPS, WIDTH, type Point} from "./taxiMaps";

const at = ([x, y]: Point) => ({left: `${x / WIDTH * 100}%`, top: `${y / HEIGHT * 100}%`});

export function RADISTaxiMap({airport, callsign, value, disabled, choose, close}: {
  airport: string;
  callsign: string;
  value: string;
  disabled: boolean;
  choose: (point: string) => void;
  close: () => void;
}) {
  const map = TAXI_MAPS[airport];
  if (!map) return null;
  // Some maps repeat a name (EKYT has two C/26L), so keys include the position.
  const point = (name: string, position: Point, className: string) => <Button
    key={`${name}@${position.join(",")}`}
    variant="trf"
    type="button"
    className={className}
    style={at(position)}
    aria-pressed={value === name}
    disabled={disabled}
    onClick={() => choose(name)}
  >{name}</Button>;
  return <Dialog open onOpenChange={open => !open && close()}>
    <DialogContent className="radis-dialog radis-edit-dialog radis-taxi-dialog">
      <DialogTitle className="sr-only">Taxi · {callsign}</DialogTitle>
      <div className="radis-edit-panel">
        <svg viewBox={`0 0 ${WIDTH} ${HEIGHT}`} preserveAspectRatio="none" aria-hidden="true">
          {map.links.map((link, index) => <polyline key={index} points={link.join(" ")}/>)}
          {map.runways.map(runway => <line key={runway.ends[0].name} className="radis-taxi-runway" x1={runway.from[0]} y1={runway.from[1]} x2={runway.to[0]} y2={runway.to[1]} style={runway.width ? {strokeWidth: runway.width} : undefined}/>)}
        </svg>
        {map.points.map(p => point(p.name, p.at, "radis-taxi-point"))}
        {map.runways.flatMap(runway => runway.ends).map(end => point(end.name, end.at, "radis-taxi-runway-end"))}
        <Button variant="darkaction" type="button" className="radis-taxi-esc" onClick={close}>ESC</Button>
      </div>
    </DialogContent>
  </Dialog>;
}
