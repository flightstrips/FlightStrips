// Map coordinates follow the 570 x 508 panel of the RADIS runway picker drawing.
export const WIDTH = 570;
export const HEIGHT = 508;
const CENTER = {x: WIDTH / 2, y: HEIGHT / 2};
const HALF_LENGTH = 234.5;
const PARALLEL_OFFSET = 60;

type Point = {x: number; y: number};
type RunwayEnd = {name: string; at: Point};
export type RunwayLine = {from: Point; to: Point; ends: RunwayEnd[]; width?: number};

// Airports whose runway picker is drawn by hand rather than from runway headings.
export const RUNWAY_MAPS: Record<string, RunwayLine[]> = {
  EKYT: [
    {from: {x: 86, y: 212}, to: {x: 486, y: 208}, ends: [{name: "08L", at: {x: 51, y: 211}}, {name: "26R", at: {x: 521, y: 210}}]},
    {from: {x: 86, y: 288}, to: {x: 486, y: 284}, width: 6, ends: [{name: "08R", at: {x: 51, y: 287}}, {name: "26L", at: {x: 521, y: 287}}]},
  ],
};

function parse(name: string) {
  const match = /^(\d{1,2})([LCR]?)$/.exec(name.trim().toUpperCase());
  return match ? {number: Number(match[1]), side: match[2]} : null;
}

function reciprocal(name: string) {
  const runway = parse(name);
  if (!runway) return null;
  const number = (runway.number + 17) % 36 + 1;
  const side = runway.side === "L" ? "R" : runway.side === "R" ? "L" : runway.side;
  return `${String(number).padStart(2, "0")}${side}`;
}

// The threshold of runway NN lies opposite its heading: 09 is drawn at the west end.
function threshold(name: string): Point {
  const runway = parse(name)!;
  const heading = runway.number * 10 * Math.PI / 180;
  const dir = {x: Math.sin(heading), y: -Math.cos(heading)};
  const left = {x: dir.y, y: -dir.x};
  const offset = runway.side === "L" ? PARALLEL_OFFSET : runway.side === "R" ? -PARALLEL_OFFSET : 0;
  return {
    x: CENTER.x - dir.x * HALF_LENGTH + left.x * offset,
    y: CENTER.y - dir.y * HALF_LENGTH + left.y * offset,
  };
}

export function runwayLines(runways: string[]): RunwayLine[] {
  const lines: RunwayLine[] = [];
  const used = new Set<string>();
  for (const name of runways) {
    if (used.has(name) || !parse(name)) continue;
    used.add(name);
    const other = runways.find(r => !used.has(r) && r.toUpperCase() === reciprocal(name));
    if (other) used.add(other);
    const from = threshold(name);
    const to = other ? threshold(other) : threshold(reciprocal(name)!);
    lines.push({from, to, ends: [{name, at: from}, ...(other ? [{name: other, at: to}] : [])]});
  }
  return lines;
}
