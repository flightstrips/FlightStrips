import {act, fireEvent, render, screen, waitFor} from "@testing-library/react";
import {useState} from "react";
import {describe, expect, it, vi} from "vitest";

import type {AMANFlightDetail} from "@/api/aman-detail";
import {AMANFlightDetailDialog} from "./AMANFlightDetailDialog";

const {fetchDetail, getToken} = vi.hoisted(() => ({fetchDetail: vi.fn(), getToken: vi.fn().mockResolvedValue("token")}));

vi.mock("@auth0/auth0-react", () => ({
  useAuth0: () => ({getAccessTokenSilently: getToken}),
}));

vi.mock("@/api/aman-detail", async (importOriginal) => ({
  ...await importOriginal<typeof import("@/api/aman-detail")>(),
  fetchAMANFlightDetail: fetchDetail,
}));

const detail: AMANFlightDetail = {
  airport: "EKCH",
  revision: 17,
  generated_at: "2026-07-22T10:00:00.000Z",
  flight: {
    callsign: "SAS123",
    origin: "ESSA",
    destination: "EKCH",
    lifecycle_state: "stable",
    data_status: "fresh",
    runway_group_id: "ARRIVAL-22",
    feeder: "ROSBI",
    star: "ROSBI1A",
    feeder_fix: "TNO",
    feeder_eta: "2026-07-22T10:12:00.000Z",
    derived_feeder_eta: "2026-07-22T10:11:00.000Z",
    feeder_sta: "2026-07-22T10:14:00.000Z",
    direct_to: "TNO",
    holding_fix: null,
    aircraft_type: "A320",
    wake_category: "M",
    filed_route: null,
  },
  position: null,
  calculation: null,
  filed_route_geometry: null,
  teta_basis: null,
  slot_basis: null,
  holding_plan: null,
};

function Harness() {
  const [open, setOpen] = useState(false);
  return <><button onClick={() => setOpen(true)} type="button">Open SAS123</button>{open && <AMANFlightDetailDialog airport="EKCH" callsign="SAS123" onClose={() => setOpen(false)} />}</>;
}

describe("AMAN flight detail dialog integration", () => {
  it("shows the live basic estimate reason beside holding information without opening technical evidence", async () => {
    fetchDetail.mockResolvedValue(detail);
    const props = {airport: "EKCH", callsign: "SAS123", onClose: vi.fn()};
    const {rerender} = render(<AMANFlightDetailDialog {...props} estimate={{basic_estimate: true, prediction_reason: "Provider unavailable; using terminal geometry"}} />);
    await screen.findByText("A320");
    expect(screen.getByLabelText("Holding information")).toHaveTextContent("≈ Basic estimateProvider unavailable; using terminal geometry");
    expect(screen.getByLabelText("Basic estimate reason")).toBeVisible();
    expect(screen.getByRole("button", {name: "Technical evidence"})).toHaveAttribute("aria-expanded", "false");
    rerender(<AMANFlightDetailDialog {...props} estimate={{basic_estimate: true, prediction_reason: "Updated provider reason"}} />);
    expect(screen.getByLabelText("Basic estimate reason")).toHaveTextContent("Updated provider reason");
    rerender(<AMANFlightDetailDialog {...props} estimate={{basic_estimate: false}} />);
    expect(screen.queryByLabelText("Basic estimate reason")).not.toBeInTheDocument();
  });

  it("keeps the basic estimate label when a reason is missing", async () => {
    fetchDetail.mockResolvedValue(detail);
    render(<AMANFlightDetailDialog airport="EKCH" callsign="SAS123" estimate={{basic_estimate: true}} onClose={vi.fn()} />);
    await screen.findByText("A320");
    expect(screen.getByLabelText("Basic estimate reason")).toHaveTextContent("Prediction reason unavailable.");
  });

  it("ignores an old API result after rebinding the same airport and callsign", async () => {
    let resolveOld!: (value: AMANFlightDetail) => void;
    fetchDetail.mockImplementationOnce(() => new Promise<AMANFlightDetail>(resolve => {resolveOld = resolve;}));
    fetchDetail.mockResolvedValueOnce({...detail, revision: 99});
    const board = {session_id:1,airport:"EKCH",environment:"LIVE",instance_id:"own",membership_id:"m",transport_generation:"1",generation:"2",definition_revision:"revision",subscription_id:"old"};
    const view = render(<AMANFlightDetailDialog airport="EKCH" callsign="SAS123" board={board} onClose={() => {}}/>);
    await waitFor(() => expect(resolveOld).toBeDefined());
    view.rerender(<AMANFlightDetailDialog airport="EKCH" callsign="SAS123" board={{...board,generation:"3",subscription_id:"new"}} onClose={() => {}}/>);
    const summary = await screen.findByLabelText("Flight information summary");
    await waitFor(() => expect(summary).toHaveTextContent("state revision 99"));
    await act(async () => resolveOld({...detail,revision:17}));
    expect(summary).toHaveTextContent("state revision 99");
  });

  it("refreshes an open flight on AMAN revisions while retaining the displayed detail until the response arrives", async () => {
    fetchDetail.mockResolvedValueOnce(detail);
    let resolveRefresh!: (value: AMANFlightDetail) => void;
    fetchDetail.mockImplementationOnce(() => new Promise<AMANFlightDetail>((resolve) => { resolveRefresh = resolve; }));
    const onClose = vi.fn();
    const {rerender} = render(<AMANFlightDetailDialog airport="EKCH" callsign="SAS123" revision={17} onClose={onClose} />);
    const summary = await screen.findByLabelText("Flight information summary");
    await waitFor(() => expect(summary).toHaveTextContent("state revision 17"));
    fireEvent.click(screen.getByRole("button", {name: "Technical evidence"}));
    rerender(<AMANFlightDetailDialog airport="EKCH" callsign="SAS123" revision={18} onClose={onClose} />);
    await waitFor(() => expect(resolveRefresh).toBeDefined());
    expect(summary).toHaveTextContent("state revision 17");
    expect(screen.queryByText("Loading current AMAN detail…")).not.toBeInTheDocument();
    await act(async () => resolveRefresh({...detail, revision: 18, flight: {...detail.flight, direct_to: "DOSUR"}}));
    expect(summary).toHaveTextContent("state revision 18");
    expect(screen.getByLabelText("Direct to DOSUR")).toBeInTheDocument();
    expect(screen.getByRole("button", {name: "Technical evidence"})).toHaveAttribute("aria-expanded", "true");
  });

  it("labels and focuses the modal, shows current backend detail, and restores focus on close", async () => {
    fetchDetail.mockResolvedValue(detail);
    render(<Harness />);
    const opener = screen.getByRole("button", {name: "Open SAS123"});

    opener.focus();
    fireEvent.click(opener);
    const dialog = await screen.findByRole("dialog", {name: "SAS123 — route & prediction detail"});
    expect(dialog).toHaveFocus();
    await waitFor(() => expect(dialog).toHaveTextContent("state revision 17"));
    expect(dialog).toHaveTextContent("A320");
    fireEvent.click(screen.getByRole("button", {name: "Technical evidence"}));
    expect(dialog).toHaveTextContent("Wake categoryM");

    fireEvent.keyDown(document, {key: "Escape"});
    await waitFor(() => expect(opener).toHaveFocus());
    expect(dialog).not.toBeInTheDocument();
  });

  it("maps operational flight data into the Figma flight-information strip", async () => {
    fetchDetail.mockResolvedValue({
      ...detail,
      initial_timing: {feeder_eta: "2026-07-22T10:10:00.000Z", feeder_sta: "2026-07-22T10:13:00.000Z", runway_eta: "2026-07-22T10:18:00.000Z", runway_sta: "2026-07-22T10:20:00.000Z"},
      star_route: [{fix: "CH626", eta: "2026-07-22T10:02:00.000Z"}],
      calculation: {
        no_wind_duration_seconds: 120, duration_seconds: 120, distance_to_go_nm: 35, segments: [],
        legs: [
          {id: "leg-1", from: "AIRCRAFT", to: "CH626", start_latitude: 55.7, start_longitude: 12.2, end_latitude: 55.6, end_longitude: 12.4, distance_nm: 8, course_true_degrees: 120, no_wind_duration_seconds: 120, duration_seconds: 120},
          {id: "leg-2", from: "CH626", to: "APPROACH-FIX", start_latitude: 55.6, start_longitude: 12.4, end_latitude: 55.5, end_longitude: 12.5, distance_nm: 8, course_true_degrees: 120, no_wind_duration_seconds: 120, duration_seconds: 120},
        ],
      },
      teta_basis: {
        raw_teta: "2026-07-22T10:20:00.000Z", raw_reta: "2026-07-22T10:18:00.000Z", operational_teta: "2026-07-22T10:19:00.000Z", generated_at: detail.generated_at,
        input_observed_at: "2026-07-22T10:00:00.000Z", operational_reason: "predicted", freeze_reason: null, frozen_at: null, confidence: "high", model_version: "model-v1", config_version: "config-v1",
        prediction_basis: "performance_wind", performance_profile_id: "A320", weather_source: "metar", sources: ["surveillance"], degradation_reason: null, raw_samples: [], baseline: null, eta_review: null,
      },
      slot_basis: {time: "2026-07-22T10:24:00.000Z", runway_group_id: "ARRIVAL-22L", reason: "rate_wtc", sequence: 2, revision: 17, rate_per_hour: 30, rate_effective_at: null, previous_flight: null, frozen: false, infeasible: false},
      flight: {...detail.flight, runway_group_id: "ARRIVAL-22L", direct_to: null},
    });
    render(<Harness />);
    fireEvent.click(screen.getByRole("button", {name: "Open SAS123"}));

    const summary = await screen.findByLabelText("Flight information summary");
    expect(summary).toHaveTextContent("SAS123 / 2");
    expect(summary).toHaveTextContent("ESSA EKCH");
    expect(summary).toHaveTextContent("CH626");
    expect(screen.getByLabelText("STAR waypoint estimates")).not.toHaveTextContent("APPROACH-FIX");
    expect(summary).toHaveTextContent("22L/2");
    expect(summary).toHaveTextContent("35nm");
    expect(summary).toHaveTextContent("ROSBI");
    expect(screen.getByLabelText("Current ETA-FF")).toHaveTextContent("10:12:00");
    expect(screen.getByLabelText("Initial ETA-FF")).toHaveTextContent("10:10:00");
    expect(screen.getByLabelText("Initial STA-FF")).toHaveTextContent("10:13:00");
    expect(screen.getByLabelText("Initial runway ETA")).toHaveTextContent("10:18:00");
    expect(screen.getByLabelText("Initial runway STA")).toHaveTextContent("10:20:00");
    expect(screen.getByLabelText("Current STA-FF")).toHaveTextContent("10:14:00");
    expect(screen.getByLabelText("Current runway ETA")).toHaveTextContent("10:19:00");
    expect(screen.getByLabelText("Current runway STA")).toHaveTextContent("10:24:00");
    expect(screen.getByLabelText("Initial total delay")).toHaveTextContent("+2′00″");
    expect(screen.getByLabelText("Initial accumulated delay")).toBeEmptyDOMElement();
    expect(screen.getByLabelText("Current total delay")).toHaveTextContent("+5′00″");
    expect(screen.getByLabelText("Current accumulated delay")).toHaveTextContent("−1′00″");
    expect(screen.getByLabelText("Route via CH626")).toHaveTextContent("ROUTE35nmCH626");
    expect(screen.getByRole("button", {name: "Technical evidence"})).toHaveTextContent("Trajectory");
  });

  it("presents TMA slot protection with a visible non-color label", async () => {
    fetchDetail.mockResolvedValue({
      ...detail,
      teta_basis: {
        raw_teta: "2026-07-22T10:20:00.000Z", raw_reta: "2026-07-22T10:20:00.000Z",
        operational_teta: "2026-07-22T10:19:00.000Z", generated_at: detail.generated_at,
        input_observed_at: detail.generated_at, operational_reason: "tma_freeze", freeze_reason: "tma",
        frozen_at: detail.generated_at, confidence: "high", model_version: "model-v1", config_version: "config-v1",
        prediction_basis: "performance_wind", performance_profile_id: "A320", weather_source: "metar",
        sources: ["surveillance"], degradation_reason: null, raw_samples: [], baseline: null, eta_review: null,
      },
    });
    render(<Harness />);
    fireEvent.click(screen.getByRole("button", {name: "Open SAS123"}));

    const dialog = await screen.findByRole("dialog");
    fireEvent.click(screen.getByRole("button", {name: "Technical evidence"}));
    expect(dialog).toHaveTextContent("Freeze protectionTMA entry protection");
    expect(screen.getByText("TMA entry protection")).toHaveClass("bg-cyan-950", "text-cyan-200");
    expect(screen.getByLabelText("Current runway ETA")).toHaveTextContent("10:19:00");
    expect(screen.getByLabelText("Current runway STA")).toBeEmptyDOMElement();
    expect(screen.getByLabelText("Current total delay")).toBeEmptyDOMElement();
  });

  it("retains every STAR waypoint and its time on longer arrivals", async () => {
    const star_route = Array.from({length: 8}, (_, index) => ({fix: `CH${600 + index}`, eta: `2026-07-22T10:${String(index + 1).padStart(2, "0")}:00.000Z`}));
    fetchDetail.mockResolvedValue({...detail, star_route});
    render(<Harness />);
    fireEvent.click(screen.getByRole("button", {name: "Open SAS123"}));
    await screen.findByText("CH607");
    const route = screen.getByLabelText("STAR waypoint estimates");
    for (const {fix, eta} of star_route) {
      expect(route).toHaveTextContent(fix);
      expect(route).toHaveTextContent(eta.slice(11, 16));
    }
  });

  it("leaves unavailable historical clocks blank rather than substituting current estimates", async () => {
    fetchDetail.mockResolvedValue(detail);
    render(<Harness />);
    fireEvent.click(screen.getByRole("button", {name: "Open SAS123"}));
    await screen.findByText("A320");
    expect(screen.getByLabelText("Initial ETA-FF")).toBeEmptyDOMElement();
    expect(screen.getByLabelText("Initial runway ETA")).toBeEmptyDOMElement();
    expect(screen.getByLabelText("Current ETA-FF")).toHaveTextContent("10:12:00");
    expect(screen.getByLabelText("Current STA-FF")).toHaveTextContent("10:14:00");
    expect(screen.getByLabelText("Initial total delay")).toBeEmptyDOMElement();
    expect(screen.getByLabelText("Current total delay")).toBeEmptyDOMElement();
    expect(screen.getByLabelText("Holding EAT")).toBeEmptyDOMElement();
  });

  it("shows holding EAT in UTC without opening technical evidence and refreshes or clears it with the plan", async () => {
    const holdingDetail = {
      ...detail,
      flight: {...detail.flight, holding_fix: "ROSBI"},
      holding_plan: {
        holding_entry_time: "2026-07-22T10:06:00.000Z", approach_release_time: "2026-07-22T23:15:15Z", eat: "2026-07-23T01:18:30+02:00",
        expected_holding_seconds: 750, post_holding_transit_seconds: 600,
      },
    };
    fetchDetail.mockResolvedValue(holdingDetail);
    const props = {airport: "EKCH", callsign: "SAS123", onClose: vi.fn()};
    const {rerender} = render(<AMANFlightDetailDialog {...props} revision={17} />);
    await waitFor(() => expect(screen.getByLabelText("Holding EAT")).toHaveTextContent("23:18:30"));
    expect(screen.getByLabelText("Holding fix")).toHaveTextContent("ROSBI");
    expect(screen.getByLabelText("Holding information")).toHaveTextContent("UTC");
    expect(screen.getByLabelText("Holding information")).toHaveTextContent("EAT TNO");
    expect(screen.getByLabelText("Expected holding duration")).toHaveTextContent("12:30");
    expect(screen.getByRole("button", {name: "Technical evidence"})).toHaveAttribute("aria-expanded", "false");
    fetchDetail.mockResolvedValue({...holdingDetail, revision: 18, holding_plan: {...holdingDetail.holding_plan, eat: "2026-07-22T23:20:00Z"}});
    rerender(<AMANFlightDetailDialog {...props} revision={18} />);
    await waitFor(() => expect(screen.getByLabelText("Holding EAT")).toHaveTextContent("23:20:00"));
    fetchDetail.mockResolvedValue({...holdingDetail, revision: 19, holding_plan: {...holdingDetail.holding_plan, eat: null}});
    rerender(<AMANFlightDetailDialog {...props} revision={19} />);
    await waitFor(() => expect(screen.getByLabelText("Holding EAT")).toBeEmptyDOMElement());
    expect(screen.getByLabelText("Holding fix")).toHaveTextContent("ROSBI");
    expect(screen.getByLabelText("Expected holding duration")).toHaveTextContent("12:30");
    fetchDetail.mockResolvedValue({...holdingDetail, revision: 20, holding_plan: {...holdingDetail.holding_plan, eat: undefined}});
    rerender(<AMANFlightDetailDialog {...props} revision={20} />);
    await waitFor(() => expect(screen.getByLabelText("Holding EAT")).toHaveTextContent("23:15:15"));
    expect(screen.getByLabelText("Holding information")).toHaveTextContent("EAT ROSBI");
    fetchDetail.mockResolvedValue({...holdingDetail, revision: 21, holding_plan: null});
    rerender(<AMANFlightDetailDialog {...props} revision={21} />);
    await waitFor(() => expect(screen.getByLabelText("Holding EAT")).toBeEmptyDOMElement());
    expect(screen.getByLabelText("Expected holding duration")).toBeEmptyDOMElement();
  });

  it("requires confirmation before reporting a missed approach", async () => {
    fetchDetail.mockResolvedValue(detail);
    const onConfirm = vi.fn();
    render(<AMANFlightDetailDialog airport="EKCH" callsign="SAS123" missedApproach={{
      blockReason: null, confirmation: null, confirmed: false, pending: false, onConfirm,
    }} onClose={vi.fn()} />);
    await screen.findByRole("dialog", {name: /SAS123/});
    await screen.findByText("A320");

    fireEvent.click(screen.getByRole("button", {name: "Missed approach"}));
    const confirm = screen.getByRole("button", {name: "Confirm missed approach"});
    expect(confirm).toHaveFocus();
    expect(screen.getByText(/configured ten-minute go-around model/)).toBeInTheDocument();
    expect(onConfirm).not.toHaveBeenCalled();
    fireEvent.click(confirm);
    expect(onConfirm).toHaveBeenCalledOnce();
  });

  it("shows detector evidence and pending, rejected, and server-confirmed states without relying on color", async () => {
    fetchDetail.mockResolvedValue(detail);
    const props = {
      blockReason: null, confirmed: false, pending: true, onConfirm: vi.fn(),
      confirmation: {episode_id: "episode-1", reason: "climb", detected_at: "2026-07-22T12:00:00.000Z", evidence_times: ["2026-07-22T11:59:58.000Z"], status: "pending" as const, decided_at: null, decided_by: null, decision_command_id: null, resulting_revision: null},
      rejection: {code: "stale_revision", message: "state changed"},
    };
    const {rerender} = render(<AMANFlightDetailDialog airport="EKCH" callsign="SAS123" missedApproach={props} onClose={vi.fn()} />);
    await screen.findByRole("dialog", {name: /SAS123/});
    await screen.findByText("A320");
    fireEvent.click(screen.getByRole("button", {name: "Missed approach"}));

    expect(screen.getByText(/detected episode at 12:00:00 from 1 surveillance samples/)).toBeInTheDocument();
    expect(screen.getByRole("status", {name: ""})).toHaveTextContent("Waiting for server confirmation");
    expect(screen.getByRole("alert")).toHaveTextContent("Rejected: state changed (stale_revision)");

    rerender(<AMANFlightDetailDialog airport="EKCH" callsign="SAS123" missedApproach={{...props, pending: false, rejection: null, confirmed: true}} onClose={vi.fn()} />);
    expect(screen.getByText(/Server confirmed missed approach/)).toBeInTheDocument();
    expect(screen.getByRole("button", {name: "Missed approach confirmed"})).toBeDisabled();
  });

  it("exposes the server-backed authorization reason and disables confirmation", async () => {
    fetchDetail.mockResolvedValue(detail);
    render(<AMANFlightDetailDialog airport="EKCH" callsign="SAS123" missedApproach={{
      blockReason: "unauthorized", confirmation: null, confirmed: false, pending: false, onConfirm: vi.fn(),
    }} onClose={vi.fn()} />);
    await screen.findByRole("dialog", {name: /SAS123/});
    await screen.findByText("A320");
    fireEvent.click(screen.getByRole("button", {name: "Missed approach"}));

    expect(screen.getByText("Unavailable: FMP authority is required.")).toBeInTheDocument();
    expect(screen.getByRole("button", {name: "Confirm missed approach"})).toBeDisabled();
  });

  it("requires a focused, explicitly labeled confirmation before removal", async () => {
    fetchDetail.mockResolvedValue(detail);
    const onConfirm = vi.fn();
    render(<AMANFlightDetailDialog airport="EKCH" callsign="SAS123" removal={{
      blockReason: null, confirmed: false, pending: false, onConfirm,
    }} onClose={vi.fn()} />);
    await screen.findByRole("dialog", {name: /SAS123/});
    await screen.findByText("A320");

    fireEvent.click(screen.getByRole("button", {name: "Remove from AMAN"}));
    expect(screen.getByRole("heading", {name: "Confirm AMAN removal"})).toBeInTheDocument();
    const confirm = screen.getByRole("button", {name: "Confirm removal"});
    expect(confirm).toHaveFocus();
    expect(screen.getByText(/authoritative server applies and audits the removal/)).toBeInTheDocument();
    expect(onConfirm).not.toHaveBeenCalled();
    fireEvent.click(confirm);
    expect(onConfirm).toHaveBeenCalledOnce();
  });

  it("shows authorization, pending, rejection, and server confirmation without relying on color", async () => {
    fetchDetail.mockResolvedValue(detail);
    const props = {
      blockReason: "unauthorized" as const, confirmed: false, pending: false, onConfirm: vi.fn(),
      rejection: null,
    };
    const {rerender} = render(<AMANFlightDetailDialog airport="EKCH" callsign="SAS123" removal={props} onClose={vi.fn()} />);
    await screen.findByRole("dialog", {name: /SAS123/});
    await screen.findByText("A320");
    fireEvent.click(screen.getByRole("button", {name: "Remove from AMAN"}));

    expect(screen.getByText("Unavailable: FMP authority is required.")).toBeInTheDocument();
    expect(screen.getByRole("button", {name: "Confirm removal"})).toBeDisabled();

    rerender(<AMANFlightDetailDialog airport="EKCH" callsign="SAS123" removal={{...props, blockReason: null, pending: true, rejection: {code: "stale_revision", message: "state changed"}}} onClose={vi.fn()} />);
    expect(screen.getByText("Waiting for server confirmation")).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent("Rejected: state changed (stale_revision)");

    rerender(<AMANFlightDetailDialog airport="EKCH" callsign="SAS123" removal={{...props, blockReason: null, confirmed: true}} onClose={vi.fn()} />);
    expect(screen.getByText(/Server confirmed removal from AMAN/)).toBeInTheDocument();
    expect(screen.getByRole("button", {name: "Removed from AMAN"})).toBeDisabled();
  });
});
