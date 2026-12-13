import { describe, expect, it } from "vitest";
import type { AnyStrip } from "@/api/models";
import { selectApronStartupStrips } from "./ekch";

const APRON = "121.630";
const SEQ_PLN = "121.905";

const flight = (callsign: string, owner: string) => ({ callsign, owner, sequence: 0 }) as unknown as AnyStrip;
const tactical = { id: 7, sequence: 0 } as unknown as AnyStrip;

const callsigns = (strips: AnyStrip[]) => strips.map((strip) => ("callsign" in strip ? strip.callsign : "tactical"));

describe("selectApronStartupStrips", () => {
  const cleared = [
    flight("SAS1", SEQ_PLN),
    flight("SAS2", SEQ_PLN),
    flight("SAS3", APRON),
    flight("SAS4", ""),
    flight("SAS5", SEQ_PLN),
    tactical,
  ];
  const transfers = {
    SAS2: { from: SEQ_PLN, to: APRON, isTagRequest: false },
    SAS5: { from: SEQ_PLN, to: APRON, isTagRequest: true },
  };

  it("shows every cleared strip while SEQ PLN is offline", () => {
    expect(selectApronStartupStrips(cleared, false, APRON, transfers)).toBe(cleared);
  });

  it("shows only strips owned by or being transferred to apron while SEQ PLN is online", () => {
    expect(callsigns(selectApronStartupStrips(cleared, true, APRON, transfers))).toEqual(["SAS2", "SAS3", "tactical"]);
  });
});
