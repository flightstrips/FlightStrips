// Coordinates follow the 570 x 508 panel of the RADIS taxi map drawing.
export const WIDTH = 570;
export const HEIGHT = 508;

export type Point = [x: number, y: number];
type TaxiMap = {
  runway: {from: Point; to: Point; ends: {name: string; at: Point}[]};
  points: {name: string; at: Point}[];
  links: Point[][];
};

const EKBI: TaxiMap = {
  runway: {from: [76, 258], to: [505, 258], ends: [{name: "09", at: [56, 259]}, {name: "27", at: [505, 258]}]},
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

export const TAXI_MAPS: Record<string, TaxiMap> = {EKBI};

export function hasTaxiMap(airport: string) {
  return airport in TAXI_MAPS;
}
