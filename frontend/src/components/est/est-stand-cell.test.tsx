import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import EstStandCell from "./EstStandCell";
import EstStandMenu from "./EstStandMenu";
import { Bay, type FrontendStrip } from "@/api/models";

function makeStrip(overrides: Partial<FrontendStrip> = {}): FrontendStrip {
  return {
    callsign: "SAS123",
    origin: "EKCH",
    destination: "ENGM",
    alternate: "",
    route: "",
    remarks: "",
    runway: "22R",
    squawk: "1000",
    assigned_squawk: "1000",
    sid: "",
    cleared_altitude: 0,
    requested_altitude: 0,
    heading: 0,
    aircraft_type: "A320",
    aircraft_category: "",
    stand: "A18",
    capabilities: "",
    communication_type: "",
    eobt: "1420",
    tobt: "1420",
    tsat: "1425",
    ctot: "",
    eldt: "",
    bay: Bay.NotCleared,
    release_point: "",
    version: 1,
    sequence: 0,
    next_controllers: [],
    previous_controllers: [],
    owner: "",
    pdc_state: "NONE",
    start_req: false,
    marked: false,
    runway_cleared: false,
    runway_confirmed: false,
    registration: "",
    ...overrides,
  } as FrontendStrip;
}

const stand = { label: "A18", left: 0, top: 0 };

describe("EstStandMenu", () => {
  it("hides CDM details after transfer without removing controls", () => {
    const props = {
      open: true,
      anchor: { top: 10, left: 10, right: 100, bottom: 100 },
      strip: makeStrip({ bay: Bay.Cleared, start_req: true }),
      onClose: () => {},
      onStartTransfer: () => {},
      startTransferDisabled: false,
      onStartRequest: () => {},
      onPush: () => {},
      onTaxi: () => {},
      onOpenDeIce: () => {},
      onOpenFlightPlan: () => {},
      onToggleMarked: () => {},
      onOpenStandStatus: () => {},
    };
    const { rerender } = render(<EstStandMenu {...props} departureTransferred={false} />);
    expect(screen.getByText("READY")).toBeDefined();
    expect(screen.getByText("TOBT")).toBeDefined();
    rerender(<EstStandMenu {...props} departureTransferred />);
    expect(screen.queryByText("READY")).toBeNull();
    expect(screen.queryByText("TOBT")).toBeNull();
    expect(screen.queryByText(/TSAT/)).toBeNull();
    expect(screen.getByText("PUSH")).toBeDefined();
  });
});

describe("EstStandMenu READY colour", () => {
  it.each([
    ["is orange while TSAT is ahead of its window", false, "#DD6A12"],
    ["is green once START REQ+TRF gave startup", true, "#00FF26"],
  ])("%s", (_name, startupGiven, colour) => {
    vi.useFakeTimers({ now: Date.UTC(2026, 6, 14, 12, 0, 0) });
    try {
      render(<EstStandMenu
        open
        anchor={{ top: 10, left: 10, right: 100, bottom: 100 }}
        strip={makeStrip({ bay: Bay.Cleared, start_req: true, tobt: "1300", tsat: "1300", startup_given: startupGiven })}
        departureTransferred={false}
        onClose={() => {}}
        onStartTransfer={() => {}}
        startTransferDisabled={false}
        onStartRequest={() => {}}
        onPush={() => {}}
        onTaxi={() => {}}
        onOpenDeIce={() => {}}
        onOpenFlightPlan={() => {}}
        onToggleMarked={() => {}}
        onOpenStandStatus={() => {}}
      />);
      expect(screen.getByText("READY")).toHaveStyle({ backgroundColor: colour });
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("EstStandCell", () => {
  it("shows a planned arrival on vacant grey without treating it as an occupant", () => {
    const onClick = vi.fn();
    render(
      <EstStandCell
        stand={stand}
        plannedArrival="SAS401"
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive={false}
        ctotImproved={false}
        nowMs={Date.now()}
        onClick={onClick}
      />,
    );
    const button = screen.getByRole("button");
    expect(button.className).toContain("bg-[#D9D9D9]");
    expect(screen.getByText("SAS401")).toBeDefined();
    expect(screen.queryByText("READY")).toBeNull();
    expect(screen.queryByText(/TOBT|TSAT/)).toBeNull();
    fireEvent.click(button);
    expect(onClick).toHaveBeenCalledWith("A18", undefined, button);
  });

  it("renders stand label", () => {
    render(
      <EstStandCell
        stand={stand}
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive={false}
        ctotImproved={false}
        nowMs={Date.now()}
        onClick={() => {}}
      />,
    );
    expect(screen.getByText("A18")).toBeDefined();
  });

  it("renders callsign when strip is present", () => {
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip({ aircraft_type: "A320/H-SDE2E3FGHIRWXY" })}
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive={false}
        ctotImproved={false}
        nowMs={Date.now()}
        onClick={() => {}}
      />,
    );
    expect(screen.getByText("SAS123")).toBeDefined();
    expect(screen.getByText("A320")).toBeDefined();
    expect(screen.queryByText("A320/H-SDE2E3FGHIRWXY")).toBeNull();
    expect(screen.getByText("22R")).toBeDefined();
  });

  it("shows READY in the same green used by green TOBT states", () => {
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip({ start_req: true })}
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive
        ctotImproved={false}
        nowMs={Date.now()}
        onClick={() => {}}
      />,
    );

    expect(screen.getByText("READY")).toBeDefined();
    expect(screen.getByTestId("est-ready-background").style.backgroundColor).toBe("rgb(0, 255, 38)");
    expect(screen.getByText("READY").style.color).toBe("rgb(0, 0, 0)");
  });

  it("outlines a ready stand in red when TSAT is outside the start request window", () => {
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip({ start_req: true, tobt: "", tsat: "" })}
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive
        ctotImproved={false}
        nowMs={Date.now()}
        onClick={() => {}}
      />,
    );

    expect(screen.getByRole("button")).toHaveStyle({
      boxShadow: "inset 2px 2px 2px rgba(0, 0, 0, 0.25), inset 0 0 0 2px #dc2626",
    });
  });

  it("keeps the ready outline green once START REQ+TRF gave startup, even past TSAT", () => {
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip({ bay: Bay.Cleared, start_req: true, tobt: "1300", tsat: "1300", startup_given: true })}
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive
        ctotImproved={false}
        nowMs={Date.UTC(2026, 6, 14, 14, 21, 0)}
        onClick={() => {}}
      />,
    );

    expect(screen.getByRole("button")).toHaveStyle({
      boxShadow: "inset 2px 2px 2px rgba(0, 0, 0, 0.25), inset 0 0 0 2px #00FF26",
    });
  });

  it("outlines a ready stand in green when TSAT is within the start request window", () => {
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip({ bay: Bay.Cleared, start_req: true, tobt: "1420", tsat: "1425" })}
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive
        ctotImproved={false}
        nowMs={Date.UTC(2026, 6, 14, 14, 21, 0)}
        onClick={() => {}}
      />,
    );

    expect(screen.getByRole("button")).toHaveStyle({
      boxShadow: "inset 2px 2px 2px rgba(0, 0, 0, 0.25), inset 0 0 0 2px #00FF26",
    });
    expect(screen.queryByTestId("est-tobt-background")).toBeNull();
    expect(screen.getByTestId("est-tsat-background").style.top).toBe("105px");
    expect(screen.getByText("TOBT:").parentElement?.style.color).toBe("");
    expect(screen.getByText("TSAT: 1425").style.color).toBe("rgb(0, 0, 0)");
  });

  it.each(["", "I"])("keeps planned TOBT and TSAT visible without colored bars for phase %s", (phase) => {
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip({ phase })}
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive={false}
        ctotImproved={false}
        nowMs={Date.UTC(2026, 6, 14, 14, 21)}
        onClick={() => {}}
      />,
    );
    expect(screen.getByText("TOBT:")).toBeDefined();
    expect(screen.getByText("TSAT: 1425")).toBeDefined();
    expect(screen.queryByTestId("est-tobt-background")).toBeNull();
    expect(screen.queryByTestId("est-tsat-background")).toBeNull();
  });

  it("hides TOBT and TSAT during transfer to APRON but retains CTOT", () => {
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip({ bay: Bay.Cleared, ctot: "1430", start_req: true, marked: true })}
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive={false}
        departureTransferActive
        ctotImproved={false}
        nowMs={Date.UTC(2026, 6, 14, 14, 25, 0)}
        onClick={() => {}}
      />,
    );

    expect(screen.queryByText(/TOBT:/)).toBeNull();
    expect(screen.queryByText(/TSAT:/)).toBeNull();
    expect(screen.queryByText("READY")).toBeNull();
    expect(screen.queryByTestId("est-ready-background")).toBeNull();
    expect(screen.queryByTestId("est-tobt-background")).toBeNull();
    expect(screen.queryByTestId("est-tsat-background")).toBeNull();
    expect(screen.getByRole("button")).toHaveClass("bg-[#131376]");
    expect(screen.getByRole("button")).toHaveStyle({ boxShadow: "inset 2px 2px 2px rgba(0, 0, 0, 0.25)" });
    expect(screen.getByText("CTOT: 1430")).toBeDefined();
  });

  it("keeps READY, TOBT and TSAT hidden after transfer acceptance while retaining CTOT", () => {
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip({ bay: Bay.Cleared, ctot: "1430", start_req: true })}
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive
        departureTransferred
        ctotImproved={false}
        nowMs={Date.UTC(2026, 6, 14, 14, 25, 0)}
        onClick={() => {}}
      />,
    );

    expect(screen.queryByText(/TOBT:/)).toBeNull();
    expect(screen.queryByText(/TSAT:/)).toBeNull();
    expect(screen.queryByText("READY")).toBeNull();
    expect(screen.queryByTestId("est-ready-background")).toBeNull();
    expect(screen.queryByTestId("est-tobt-background")).toBeNull();
    expect(screen.queryByTestId("est-tsat-background")).toBeNull();
    expect(screen.getByRole("button")).toHaveStyle({ boxShadow: "inset 2px 2px 2px rgba(0, 0, 0, 0.25)" });
    expect(screen.getByText("CTOT: 1430")).toBeDefined();
  });

  it("uses the cleared background before the departure is ready", () => {
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip({ bay: Bay.Cleared })}
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive={false}
        ctotImproved={false}
        nowMs={Date.now()}
        onClick={() => {}}
      />,
    );

    expect(screen.getByRole("button")).toHaveClass("bg-[#73BCF8]");
  });

  it("uses the ready background while the departure is ready", () => {
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip({ bay: Bay.Cleared, start_req: true })}
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive
        ctotImproved={false}
        nowMs={Date.UTC(2026, 6, 14, 14, 21, 0)}
        onClick={() => {}}
      />,
    );

    expect(screen.getByRole("button")).toHaveClass("bg-[#131376]");
    expect(screen.getByTestId("est-ready-background")).toBeDefined();
  });

  it("shows a future CTOT in yellow with black text", () => {
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip({ bay: Bay.Cleared, ctot: "1430" })}
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive={false}
        ctotImproved={false}
        nowMs={Date.UTC(2026, 6, 14, 14, 0, 0)}
        onClick={() => {}}
      />,
    );

    expect(screen.getByTestId("est-ctot-background").style.backgroundColor).toBe("rgb(243, 234, 31)");
    expect(screen.getByText("CTOT: 1430").style.color).toBe("black");
  });

  it("shows the release point instead of READY and times during pushback", () => {
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip({ bay: Bay.Push, release_point: "J4", start_req: false })}
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive={false}
        ctotImproved={false}
        nowMs={Date.now()}
        onClick={() => {}}
      />,
    );

    expect(screen.getByText("J4")).toBeDefined();
    expect(screen.queryByText("READY")).toBeNull();
    expect(screen.queryByText(/TOBT:/)).toBeNull();
    expect(screen.queryByText(/TSAT:/)).toBeNull();
  });

  it("renders no arrival information without an occupying strip", () => {
    render(
      <EstStandCell
        stand={stand}
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive={false}
        ctotImproved={false}
        nowMs={Date.now()}
        onClick={() => {}}
      />,
    );
    expect(screen.queryByText("NAX456")).toBeNull();
    expect(screen.queryByText(/CONFIRMED|AUTOMATIC|ETA|EXP/)).toBeNull();
  });

  it("prioritizes an occupying strip over a stale block", () => {
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip()}
        blocked={true}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive={false}
        ctotImproved={false}
        nowMs={Date.now()}
        onClick={() => {}}
      />,
    );
    expect(screen.getByText("SAS123")).toBeDefined();
    expect(screen.getByRole("button").className).toContain("bg-[#959595]");
  });

  it("shows blocked style when blocked", () => {
    render(
      <EstStandCell
        stand={stand}
        blocked={true}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive={false}
        ctotImproved={false}
        nowMs={Date.now()}
        onClick={() => {}}
      />,
    );
    const button = screen.getByRole("button");
    expect(button.className).toContain("bg-[#959595]");
    expect(button.className).toContain("text-black");
  });

  it("uses subdued vacant-style stand labels for default-blocked stands", () => {
    render(
      <EstStandCell
        stand={{ label: "C10", left: 0, top: 0 }}
        blocked
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive={false}
        ctotImproved={false}
        nowMs={Date.now()}
        onClick={() => {}}
      />,
    );

    const label = screen.getByText("C10");
    expect(label.className).toContain("font-normal");
    expect(label.className).toContain("text-[#333333]");
    expect(label.className).not.toContain("font-bold");
  });

  it("shows departure style for not-cleared strip", () => {
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip({ bay: Bay.NotCleared })}
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive={false}
        ctotImproved={false}
        nowMs={Date.now()}
        onClick={() => {}}
      />,
    );
    const button = screen.getByRole("button");
    expect(button.className).toContain("bg-[#959595]");
  });

  it("shows arrival style for stand bay", () => {
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip({ bay: Bay.Stand })}
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive={false}
        ctotImproved={false}
        nowMs={Date.now()}
        onClick={() => {}}
      />,
    );
    const button = screen.getByRole("button");
    expect(button.className).toContain("bg-[#FFF28E]");
    expect(screen.getByText("A320")).toBeDefined();
    expect(screen.queryByText("22R")).toBeNull();
  });

  it("shows push style even while departure action indicators are still active", () => {
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip({ bay: Bay.Push, start_req: true })}
        blocked={false}
        selected={false}
        actionActive
        blinking
        startReqActive
        ctotImproved={false}
        nowMs={Date.now()}
        onClick={() => {}}
      />,
    );
    const button = screen.getByRole("button");
    expect(button.className).toContain("bg-[#DD6A12]");
  });

  it("shows action active style", () => {
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip()}
        blocked={false}
        selected={false}
        actionActive={true}
        blinking={false}
        startReqActive={false}
        ctotImproved={false}
        nowMs={Date.now()}
        onClick={() => {}}
      />,
    );
    const button = screen.getByRole("button");
    expect(button.className).toContain("bg-[#131376]");
  });

  it("calls onClick with stand label and strip", () => {
    let clicked = false;
    const onClick = (stand: string, strip: FrontendStrip | undefined) => {
      expect(stand).toBe("A18");
      expect(strip?.callsign).toBe("SAS123");
      clicked = true;
    };
    render(
      <EstStandCell
        stand={stand}
        strip={makeStrip()}
        blocked={false}
        selected={false}
        actionActive={false}
        blinking={false}
        startReqActive={false}
        ctotImproved={false}
        nowMs={Date.now()}
        onClick={onClick}
      />,
    );
    screen.getByRole("button").click();
    expect(clicked).toBe(true);
  });
});

describe("EstStandCell PDC validation", () => {
  const validation = { issue_type: "PDC INVALID", message: "", owning_position: "119.905", active: true, activation_key: "a" };

  it.each([
    ["PDC INVALID", true, true],
    ["CUSTOM PDC", true, true],
    ["PDC INVALID", false, false],
    ["DUPLICATE SQUAWK", true, false],
  ])("%s with active=%s flashes: %s", (issue_type, active, flashes) => {
    render(<EstStandCell
      stand={stand}
      strip={makeStrip({ validation_status: { ...validation, issue_type, active } })}
      selected={false}
      blocked={false}
      actionActive={false}
      blinking={false}
      startReqActive={false}
      ctotImproved={false}
      nowMs={0}
      onClick={() => {}}
    />);
    expect(screen.getByRole("button").classList.contains("est-pdc-validation-blink")).toBe(flashes);
  });
});
