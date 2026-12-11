// Coordinates follow the 570 x 508 panel of the RADIS taxi map drawing.
export const WIDTH = 570;
export const HEIGHT = 508;

export type Point = [x: number, y: number];
type TaxiRunway = {from: Point; to: Point; width?: number; ends: {name: string; at: Point}[]};
type TaxiMap = {
  runways: TaxiRunway[];
  points: {name: string; at: Point}[];
  links: Point[][];
};

const EKBI: TaxiMap = {
  runways: [{from: [76, 258], to: [505, 258], ends: [{name: "09", at: [56, 259]}, {name: "27", at: [505, 258]}]}],
  points: [
    {name: "F/D", at: [153, 95]}, {name: "N/D", at: [285, 95]},
    {name: "D/F", at: [71, 155]}, {name: "F/K", at: [153, 155]}, {name: "N/K", at: [285, 155]},
    {name: "D", at: [51, 206]}, {name: "F", at: [153, 206]}, {name: "K/F", at: [245, 206]}, {name: "K/N", at: [325, 206]}, {name: "M", at: [423, 204]}, {name: "K", at: [503, 204]},
    {name: "A", at: [51, 310]}, {name: "B", at: [144, 310]}, {name: "C", at: [256, 312]},
  ],
  links: [
    [[153, 73], [153, 62], [285, 62], [285, 73]],
    [[188, 155], [250, 155]],
    [[65, 177], [58, 184]],
    [[188, 206], [210, 206]],
    [[280, 206], [290, 206]],
    [[360, 205], [388, 205]],
    [[51, 228], [51, 247]],
    [[153, 228], [153, 258]],
    [[423, 226], [423, 258]],
    [[503, 226], [503, 247]],
    [[51, 271], [51, 288]],
    [[153, 258], [138, 288]],
    [[86, 310], [109, 310]],
    [[179, 306], [221, 306]],
    [[260, 290], [292, 264]],
  ],
};

// EKYT was traced on the 590 x 533 dialog sheet; the panel sits 9px inside it.
const s = (x: number, y: number): Point => [x - 9, y - 9];

const EKYT: TaxiMap = {
  runways: [
    {from: s(90, 193), to: s(498, 188), ends: [{name: "08L", at: s(69, 191)}, {name: "26R", at: s(519, 191)}]},
    {from: s(90, 354), to: s(498, 351), width: 6, ends: [{name: "08R", at: s(69, 355)}, {name: "26L", at: s(519, 354)}]},
  ],
  points: [
    {name: "F/N", at: s(54, 86)}, {name: "G/N", at: s(160, 86)}, {name: "H/N", at: s(312, 86)}, {name: "J/N", at: s(430, 86)}, {name: "K/N", at: s(521, 86)},
    {name: "F", at: s(54, 139)}, {name: "G", at: s(171, 140)}, {name: "H", at: s(299, 139)}, {name: "J", at: s(417, 140)}, {name: "K", at: s(521, 138)},
    {name: "E", at: s(68, 247)}, {name: "D", at: s(191, 246)}, {name: "C", at: s(300, 247)}, {name: "B", at: s(417, 247)}, {name: "A", at: s(521, 247)},
    {name: "E/08R", at: s(79, 305)}, {name: "D/08R", at: s(201, 304)}, {name: "C/26L", at: s(311, 305)}, {name: "B/26L", at: s(417, 305)}, {name: "A/26L", at: s(521, 305)},
    {name: "C/26L", at: s(371, 410)},
  ],
  links: [
    [s(90, 86), s(125, 86)], [s(196, 86), s(277, 86)], [s(347, 86), s(395, 86)], [s(465, 86), s(486, 86)],
    [s(54, 107), s(54, 118)], [s(162, 107), s(166, 119)], [s(310, 107), s(304, 118)], [s(428, 107), s(422, 119)], [s(521, 107), s(521, 117)],
    [s(60, 161), s(82, 186)],
    [s(175, 162), s(188, 225)],
    [s(296, 161), s(276, 191), s(293, 225)],
    [s(417, 162), s(417, 225)],
    [s(518, 160), s(505, 185)],
    [s(80, 197), s(70, 226)],
    [s(68, 269), s(74, 284)], [s(196, 268), s(199, 283)], [s(303, 269), s(306, 284)], [s(417, 269), s(417, 284)], [s(521, 269), s(521, 284)],
    [s(70, 327), s(76, 346)],
    [s(210, 326), s(222, 352)],
    [s(321, 327), s(345, 388)],
    [s(417, 327), s(417, 352)],
    [s(518, 327), s(518, 345)],
    [s(380, 432), s(412, 512)],
  ],
};

export const TAXI_MAPS: Record<string, TaxiMap> = {EKBI, EKYT};

export function hasTaxiMap(airport: string) {
  return airport in TAXI_MAPS;
}
