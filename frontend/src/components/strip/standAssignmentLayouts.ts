export const STAND_ASSIGNMENT_LETTERS = ["A", "B", "C", "D", "E", "F", "G", "H"] as const;
export type StandAssignmentGroup = (typeof STAND_ASSIGNMENT_LETTERS)[number] | "HANGAR";
export type DrawnStandPanel = Exclude<StandAssignmentGroup, "C" | "D" | "HANGAR"> | "C+D";

// Coordinates in the supplied 793 x 768 drawings, whose inner frame is (11, 7, 774, 751).
export const STAND_ASSIGNMENT_LAYOUTS: Record<DrawnStandPanel, readonly (readonly [stand: string, left: number, top: number])[]> = {
  A: [
    ["A34", 38, 15], ["A33", 120, 15], ["A32", 205, 15], ["A31", 289, 15],
    ["A30", 290, 127], ["A28", 375, 127], ["A27", 460, 127], ["A26", 545, 127], ["A25", 630, 127],
    ["A23", 38, 318], ["A22", 122, 318], ["A21", 208, 318],
    ["A20", 292, 318], ["A19", 378, 318], ["A18", 463, 318],
    ["A4", 619, 318], ["A7", 705, 318], ["A6", 619, 428], ["A9", 705, 428],
    ["A8", 619, 538], ["A11", 705, 538],
    ["A50", 288, 645], ["A17", 448, 645], ["A15", 534, 645], ["A14", 619, 645], ["A12", 705, 645],
  ],
  B: [
    ["B4", 317, 62], ["B7", 399, 97],
    ["B6", 317, 172], ["B9", 399, 207],
    ["B8", 317, 282], ["B15", 399, 317],
    ["B10", 317, 390], ["B19", 399, 425], ["B17", 478, 374],
  ],
  "C+D": [
    ["D1", 400, 15], ["D2", 485, 15], ["D3", 570, 15], ["D4", 655, 15],
    ["C26", 119, 93], ["C27", 204, 93],
    ["C28", 119, 203], ["C29", 204, 203],
    ["C30", 119, 313], ["C33", 204, 313],
    ["C32", 119, 421], ["C35", 204, 421],
    ["C34", 119, 529], ["C37", 204, 529],
    ["C36", 119, 638], ["C39", 204, 638],
  ],
  E: [
    ["E20", 112, 25], ["E25", 223, 25],
    ["E22", 26, 87], ["E27", 308, 87],
    ["E24", 112, 135], ["E29", 223, 135],
    ["E36", 112, 245], ["E31", 223, 245],
    ["E33", 308, 294], ["E35", 223, 353],
    ["E90", 704, 18], ["E89", 619, 80], ["E88", 704, 128],
    ["E87", 704, 237], ["E86", 619, 299], ["E85", 704, 347],
    ["E84", 704, 454], ["E83", 619, 516], ["E82", 704, 564],
    ["E71", 69, 534], ["E74", 239, 534],
    ["E70", 26, 640], ["E72", 112, 640], ["E73", 198, 640], ["E75", 283, 640],
    ["E76", 398, 640], ["E77", 483, 640], ["E78", 568, 640],
  ],
  F: [
    ["F1", 53, 56], ["F4", 135, 56], ["F5", 254, 56],
    ["F7", 339, 56], ["F8", 422, 56], ["F9", 506, 56],
    ["F97", 181, 301], ["F95", 267, 301], ["F93", 352, 301], ["F91", 437, 301],
    ["F98", 147, 409], ["F96", 232, 409], ["F94", 317, 409],
    ["F92", 402, 409], ["F90", 487, 409], ["F89", 573, 409],
  ],
  G: [
    ["G110", 26, 18], ["G111", 104, 18],
    ["G112", 104, 125], ["G113", 182, 125], ["G114", 261, 125],
    ["G118", 530, 15], ["G117", 625, 15], ["G119", 704, 15],
    ["G121", 530, 125], ["G120", 625, 125], ["G122", 704, 125],
    ["G124", 530, 233], ["G123", 625, 233], ["G125", 704, 233],
    ["G127", 530, 339], ["G126", 625, 339], ["G128", 704, 339],
    ["G130", 530, 445], ["G129", 625, 445], ["G131", 704, 445],
    ["G132", 530, 551], ["G133", 625, 551], ["G134", 704, 551],
    ["G136", 530, 656], ["G135", 625, 656], ["G137", 704, 656],
    ["G15", 26, 650], ["G16", 104, 650], ["G17", 183, 650], ["G18", 261, 650], ["G19", 339, 650],
  ],
  H: [
    ["H106", 40, 57], ["H105", 125, 113], ["H104", 40, 166],
    ["H103", 40, 277], ["H102", 122, 311], ["H101", 40, 385],
  ],
};

// RADIS airports use a single flat panel, drawn in the same 1505 x 1110 frame for every
// airport. Coordinates are in that drawing; the stand panel sits at (87, 187, 1266 x 758).
export const DRAWN_STAND_PANEL = { left: 87, top: 187, width: 1266, height: 758 } as const;
// The optional value is the stand written to the strip when it differs from the button id.
// Buttons are 72 x 96 unless a width or height is given.
export type DrawnStandButton = readonly [id: string, left: number, top: number, width?: number, label?: string, value?: string, height?: number];

const EKBI_STAND_LAYOUT: readonly DrawnStandButton[] = [
  ["27", 335, 192], ["36", 845, 194], ["39", 1018, 194],
  ["25", 207, 303], ["26", 292, 303], ["28", 377, 303], ["29", 462, 303], ["31", 547, 303], ["32", 632, 303],
  ["34", 717, 303], ["35", 802, 303], ["37", 887, 303], ["38", 972, 303], ["40", 1057, 303],
  ["65", 504, 489], ["66", 589, 489], ["67", 674, 489], ["68", 759, 489], ["69", 844, 489],
  ["90", 504, 606], ["91", 589, 606], ["92", 674, 606], ["93", 759, 606], ["94", 844, 606],
  ["HANGARW", 113, 837, 147, "HANGAR\nWEST", "GA"],
  ["1", 363, 837], ["2", 465, 837], ["3", 567, 837], ["4", 669, 837], ["5", 771, 837], ["6", 873, 837], ["7", 975, 837],
  ["HANGARE", 1175, 837, 147, "HANGAR\nEAST", "GA"],
];

const EKYT_STAND_LAYOUT: readonly DrawnStandButton[] = [
  ["MILN", 100, 195, 160, "MIL\nNORTH", undefined, 96],
  ["MILE", 100, 310, 160, "MIL EAST", undefined, 96],
  ["12", 653, 652, 72, undefined, undefined, 95], ["11", 742, 652, 72, undefined, undefined, 95],
  ["GA", 653, 757, 160, undefined, undefined, 96], ["10", 857, 757, 71, undefined, undefined, 96],
  ["8", 1047, 256, 97, undefined, undefined, 70], ["7", 1047, 336, 97, undefined, undefined, 70],
  ["6", 1047, 438, 97, undefined, undefined, 70], ["5", 1047, 518, 97, undefined, undefined, 70],
  ["4", 1047, 598, 97, undefined, undefined, 70], ["3", 1047, 678, 97, undefined, undefined, 70],
  ["2", 1047, 758, 97, undefined, undefined, 70], ["1", 1047, 862, 97, undefined, undefined, 70],
];

// RADIS airports whose stand click opens the drawn stand assignment dialog.
export const RADIS_DRAWN_STAND_LAYOUTS: Readonly<Record<string, readonly DrawnStandButton[]>> = {
  EKBI: EKBI_STAND_LAYOUT,
  EKYT: EKYT_STAND_LAYOUT,
};
export const RADIS_DRAWN_STAND_AIRPORTS: ReadonlySet<string> = new Set(Object.keys(RADIS_DRAWN_STAND_LAYOUTS));
