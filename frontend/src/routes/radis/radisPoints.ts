// Departure points on each airport's POINT map, placed by their centre on the
// 590 x 533 sheet the map is drawn on. An airport without points has POINT disabled.
// A locked point is drawn greyed out and cannot be pressed.
export type RADISPoint = {name: string; x: number; y: number; locked?: boolean};

export const RADIS_POINTS: Record<string, RADISPoint[]> = {
  EKBI: [
    {name: "EPARA", x: 66, y: 162},
    {name: "GELBA", x: 66, y: 255},
    {name: "GIVNA", x: 66, y: 344},
    {name: "ODNEV", x: 514, y: 156},
    {name: "LOKSA", x: 514, y: 228},
    {name: "UVINA", x: 514, y: 306},
  ],
  EKYT: [
    // TOSVO and KUDEV stay locked until the rules for when they apply are defined.
    {name: "TOSVO", x: 52, y: 156, locked: true},
    {name: "GIPUG", x: 73, y: 254},
    {name: "KUDEV", x: 53, y: 351, locked: true},
    {name: "UPZIW", x: 514, y: 156},
    {name: "BAKIT", x: 496, y: 233},
    {name: "EWTIQ", x: 514, y: 306},
  ],
};
