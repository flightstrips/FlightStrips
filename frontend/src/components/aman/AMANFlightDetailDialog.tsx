import { requireAccessToken } from "@/lib/authenticated-fetch";
import {useAuth0} from "@auth0/auth0-react";
import {useEffect, useMemo, useRef, useState} from "react";
import {divIcon, type LatLngTuple} from "leaflet";
import {CircleMarker, MapContainer, Marker, Polyline, useMap} from "react-leaflet";
import "leaflet/dist/leaflet.css";

import type {AMANCoordinationRequest, AMANFlight, AMANGoAroundConfirmation, AMANMutationBlockReason} from "@/api/aman";
import {fetchAMANFlightDetail, type AMANCalculation, type AMANCalculationLeg, type AMANCalculationSegment, type AMANFlightDetail} from "@/api/aman-detail";
import {Dialog, DialogContent, DialogTitle} from "@/components/ui/dialog";
import {AMANCoordinationRequestDialog} from "./AMANCoordinationRequestDialog";
import {AMANBasemap} from "./AMANBasemap";
import {mapLongitude, mapRouteLegs, type MapRouteLeg} from "./aman-route-map";
import {freezePresentation} from "./freeze-presentation";
import divider130 from "@/assets/aman/divider-130.svg";
import divider129 from "@/assets/aman/divider-129.svg";
import headerDivider from "@/assets/aman/header-divider.svg";
import closeDivider from "@/assets/aman/close-divider.svg";

function displayTime(value: string | null | undefined): string {
  if (!value) return "Unavailable";
  const parsed = new Date(value);
  return Number.isNaN(parsed.valueOf()) ? value : parsed.toISOString().slice(11, 19);
}

const mutationBlockLabels: Record<AMANMutationBlockReason, string> = {
  no_state: "Current AMAN state is unavailable.",
  disconnected: "AMAN is disconnected.",
  observer: "Observer mode cannot modify AMAN.",
  unauthorized: "FMP authority is required.",
  not_authoritative: "AMAN is not in authoritative mode.",
  not_ready: "AMAN health is not ready for mutations.",
};

interface MissedApproachAction {
  blockReason: AMANMutationBlockReason | null;
  confirmation: AMANGoAroundConfirmation | null;
  confirmed: boolean;
  pending: boolean;
  rejection?: {code: string; message: string} | null;
  onConfirm: () => void;
}

interface RemovalAction {
  blockReason: AMANMutationBlockReason | null;
  confirmed: boolean;
  pending: boolean;
  rejection?: {code: string; message: string} | null;
  onConfirm: () => void;
}

function RemovalConfirmation({action, onClose}: {action: RemovalAction; onClose: () => void}) {
  const confirmRef = useRef<HTMLButtonElement>(null);
  useEffect(() => confirmRef.current?.focus(), []);

  return <section aria-labelledby="remove-flight-title" className="grid gap-3 border-b border-red-500 bg-red-950 px-5 py-4 text-sm text-red-50" id="remove-flight-confirmation">
    <h2 className="font-semibold" id="remove-flight-title">Confirm AMAN removal</h2>
    <p>This marks the flight as removed, clears its committed slot and recalculates the remaining sequence.</p>
    <p>You can add the flight back from the Excluded tab during this session.</p>
    <p className="text-xs text-red-200">The authoritative server applies and audits the removal. There is no client-side sequence mutation.</p>
    {action.blockReason && <div role="status">Unavailable: {mutationBlockLabels[action.blockReason]}</div>}
    {action.pending && <div aria-live="polite" role="status">Waiting for server confirmation</div>}
    {action.rejection && <div className="rounded border border-red-300 bg-red-950 p-2 text-red-50" role="alert">
      Rejected: {action.rejection.message} ({action.rejection.code})
    </div>}
    {action.confirmed && <div aria-live="polite" className="font-semibold text-emerald-200" role="status">
      Server confirmed removal from AMAN and updated the authoritative sequence.
    </div>}
    <div className="flex gap-2">
      <button
        className="rounded border border-red-200 bg-red-900 px-3 py-1 font-semibold disabled:cursor-not-allowed disabled:opacity-50"
        disabled={action.blockReason !== null || action.pending || action.confirmed}
        onClick={action.onConfirm}
        ref={confirmRef}
        type="button"
      >Confirm removal</button>
      <button className="rounded border border-red-200 px-3 py-1 disabled:opacity-50" disabled={action.pending} onClick={onClose} type="button">Cancel</button>
    </div>
  </section>;
}

function MissedApproachConfirmation({action, onClose}: {action: MissedApproachAction; onClose: () => void}) {
  const confirmRef = useRef<HTMLButtonElement>(null);
  useEffect(() => confirmRef.current?.focus(), []);
  const detected = action.confirmation?.status === "pending" ? action.confirmation : null;

  return <section aria-labelledby="missed-approach-title" className="grid gap-3 border-b border-amber-500 bg-amber-950 px-5 py-4 text-sm text-amber-50">
    <h2 className="font-semibold" id="missed-approach-title">Confirm missed approach</h2>
    <p>{detected
      ? `This confirms the detected episode at ${displayTime(detected.detected_at)} from ${detected.evidence_times.length} surveillance samples.`
      : "This applies the configured ten-minute go-around model, reinserts the aircraft at the earliest feasible slot, and may shift downstream movable traffic."}</p>
    <p className="text-xs text-amber-200">The authoritative server applies and audits the change. There is no client-side sequence mutation.</p>
    {action.blockReason && <div role="status">Unavailable: {mutationBlockLabels[action.blockReason]}</div>}
    {action.pending && <div aria-live="polite" role="status">Waiting for server confirmation</div>}
    {action.rejection && <div className="rounded border border-red-400 bg-red-950 p-2 text-red-100" role="alert">
      Rejected: {action.rejection.message} ({action.rejection.code})
    </div>}
    {action.confirmed && <div aria-live="polite" className="font-semibold text-emerald-200" role="status">
      Server confirmed missed approach and updated the authoritative sequence.
    </div>}
    <div className="flex gap-2">
      <button
        className="rounded border border-amber-200 bg-amber-900 px-3 py-1 font-semibold disabled:cursor-not-allowed disabled:opacity-50"
        disabled={action.blockReason !== null || action.pending || action.confirmed}
        onClick={action.onConfirm}
        ref={confirmRef}
        type="button"
      >Confirm missed approach</button>
      <button className="rounded border border-amber-200 px-3 py-1 disabled:opacity-50" disabled={action.pending} onClick={onClose} type="button">Cancel</button>
    </div>
  </section>;
}

function duration(seconds: number): string {
  const absolute = Math.abs(seconds);
  return `${Math.floor(absolute / 60)}:${String(absolute % 60).padStart(2, "0")}`;
}

function number(value: number | null, suffix = ""): string {
  return value === null ? "Unavailable" : `${value.toFixed(1)}${suffix}`;
}

function FreezeDetail({reason}: {reason: NonNullable<AMANFlightDetail["teta_basis"]>["freeze_reason"]}) {
  const presentation = freezePresentation(reason);
  if (!presentation) return <>Not protected</>;
  return <span className={`inline-flex rounded px-2 py-1 font-semibold ${presentation.tone}`}>{presentation.label}</span>;
}

// The custom aircraft glyph faces true north at zero rotation. AMAN supplies
// a derived true ground track, also clockwise from north.
function aircraftIconRotation(trackTrueDegrees: number | null): number {
  return (trackTrueDegrees ?? 0) % 360;
}

function escapeHTML(value: string): string {
  return value.replace(/[&<>'"]/g, (character) => ({"&": "&amp;", "<": "&lt;", ">": "&gt;", "'": "&#39;", "\"": "&quot;"})[character] ?? character);
}

function routeLabelIcon(name: string) {
  return divIcon({
    className: "aman-route-label",
    html: `<div style="position:relative;width:124px;height:30px;pointer-events:none"><svg aria-hidden="true" width="18" height="18" viewBox="0 0 18 18" style="position:absolute;left:0;top:0;overflow:visible"><path d="M2 2 L13 15" fill="none" stroke="#64748b" stroke-width="1.5"/><circle cx="2" cy="2" r="2" fill="#94a3b8"/></svg><span style="position:absolute;left:19px;top:10px;max-width:104px;overflow:hidden;color:#a8b1be;font:500 10px/1.1 system-ui,sans-serif;letter-spacing:.025em;text-overflow:ellipsis;text-shadow:0 1px 2px #111827;white-space:nowrap">${escapeHTML(name)}</span></div>`,
    iconAnchor: [2, 2],
  });
}

function FitRoute({coordinates}: {coordinates: LatLngTuple[]}) {
  const map = useMap();
  useEffect(() => {
    if (coordinates.length > 1) map.fitBounds(coordinates, {padding: [34, 34], maxZoom: 9});
    else if (coordinates.length === 1) map.setView(coordinates[0], 9);
  }, [coordinates, map]);
  useEffect(() => {
    const refresh = () => map.invalidateSize({pan: false});
    const observer = new ResizeObserver(refresh);
    observer.observe(map.getContainer());
    refresh();
    return () => observer.disconnect();
  }, [map]);
  return null;
}

function RouteLabels({legs}: {legs: MapRouteLeg[]}) {
  const map = useMap();
  const [viewportRevision, setViewportRevision] = useState(0);

  useEffect(() => {
    const refresh = () => setViewportRevision((revision) => revision + 1);
    map.on("moveend zoomend resize", refresh);
    refresh();
    return () => {
      map.off("moveend zoomend resize", refresh);
    };
  }, [map]);

  const visibleLegs = useMemo(() => {
    void viewportRevision;
    const mapSize = map.getSize();
    const occupied: Array<{bottom: number; left: number; right: number; top: number}> = [];
    const visible: MapRouteLeg[] = [];

    for (const leg of legs) {
      const point = map.latLngToContainerPoint(leg.end);
      const width = Math.max(44, Math.min(104, leg.to.length * 6.25 + 8));
      const bounds = {bottom: point.y + 25, left: point.x + 17, right: point.x + 17 + width, top: point.y + 7};
      const onMap = bounds.right >= 0 && bounds.left <= mapSize.x && bounds.bottom >= 0 && bounds.top <= mapSize.y;
      const overlaps = occupied.some((other) => bounds.left < other.right && bounds.right > other.left && bounds.top < other.bottom && bounds.bottom > other.top);
      if (!onMap || overlaps) continue;
      occupied.push(bounds);
      visible.push(leg);
    }

    return visible;
  }, [legs, map, viewportRevision]);

  return <>{visibleLegs.map((leg) => <Marker icon={routeLabelIcon(leg.to)} key={`fix-label-${leg.id}`} position={leg.end} />)}</>;
}

function RouteMap({detail}: {detail: AMANFlightDetail}) {
  const legs = detail.calculation?.legs ?? detail.route_estimate?.legs ?? [];
  const filedRouteLegs = detail.filed_route_geometry?.legs ?? [];
  const filedMapLegs = mapRouteLegs(filedRouteLegs);
  const routeMapLegs = mapRouteLegs(legs, filedMapLegs.at(-1)?.end[1]);
  const filedRouteCoordinates = filedMapLegs.flatMap((leg) => [leg.start, leg.end]);
  const routeCoordinates = routeMapLegs.flatMap((leg) => [leg.start, leg.end]);
  const referenceLongitude = routeMapLegs[0]?.start[1] ?? filedMapLegs[0]?.start[1] ?? detail.position?.longitude;
  const aircraftPosition = detail.position ? [detail.position.latitude, mapLongitude(referenceLongitude, detail.position.longitude)] as LatLngTuple : undefined;
  const allCoordinates = [
    ...(aircraftPosition ? [aircraftPosition] : []),
    ...(routeCoordinates.length > 0 ? routeCoordinates : filedRouteCoordinates),
  ];
  if (allCoordinates.length === 0) return <div className="grid min-h-72 place-items-center bg-slate-950 text-sm text-slate-400">Route geometry is not available for this prediction.</div>;
  const initialCenter = allCoordinates[0];
  const aircraftIcon = detail.position ? divIcon({
    className: "",
    html: `<svg aria-label="Aircraft" viewBox="0 0 24 24" width="30" height="30" style="display:block;filter:drop-shadow(0 1px 2px #000);transform:rotate(${aircraftIconRotation(detail.position.track_true_degrees)}deg)"><path d="M12 1 15 10 21 14 21 16 14 14 14 21 17 23 17 24 7 24 7 23 10 21 10 14 3 16 3 14 9 10Z" fill="#f3d02e" stroke="#111827" stroke-width="1.4" stroke-linejoin="round"/></svg>`,
    iconAnchor: [15, 15],
  }) : undefined;

  return (
    <div className="relative min-h-[360px] overflow-hidden border border-slate-600 bg-slate-950" data-testid="aman-route-map">
      <MapContainer aria-label="OpenStreetMap aircraft route" center={initialCenter} className="h-full min-h-[360px] w-full" scrollWheelZoom worldCopyJump zoom={8}>
        <AMANBasemap />
        <FitRoute coordinates={allCoordinates} />
        {filedMapLegs.map((leg) => <Polyline key={`filed-${leg.id}`} pathOptions={{color: "#94a3b8", dashArray: "7 9", weight: 2.5, opacity: 0.8}} positions={[leg.start, leg.end]} />)}
        {routeMapLegs.map((leg, index) => <Polyline key={leg.id} pathOptions={{color: index === 0 ? "#f3d02e" : "#0891b2", weight: 4, opacity: 0.9}} positions={[leg.start, leg.end]} />)}
        {routeMapLegs.map((leg) => <CircleMarker center={leg.end} key={`fix-${leg.id}`} pathOptions={{color: "#0f172a", fillColor: "#dbe4ef", fillOpacity: 1, weight: 1}} radius={3.5} />)}
        <RouteLabels legs={routeMapLegs} />
        {aircraftPosition && <Marker icon={aircraftIcon} position={aircraftPosition} />}
      </MapContainer>
      <div className="pointer-events-none absolute bottom-6 left-2 z-[500] grid gap-1 rounded bg-slate-950/90 px-2 py-1 text-xs text-slate-100"><span>Aircraft: {detail.position ? `${number(detail.position.altitude_feet, " ft")} · ${number(detail.position.groundspeed_knots, " kt")}` : "unavailable"}</span><span className="text-slate-300">Dashed grey: filed route · solid: operational prediction</span></div>
    </div>
  );
}

function LegTable({legs}: {legs: AMANCalculationLeg[]}) {
  const rows = legs.map((leg, index) => ({
    leg,
    cumulative: legs.slice(0, index + 1).reduce((total, current) => total + current.duration_seconds, 0),
  }));
  return <div className="overflow-auto border border-slate-700"><table className="w-full min-w-[760px] text-left text-xs"><thead className="sticky top-0 bg-slate-800 text-slate-300"><tr><th className="p-2">Section</th><th className="p-2">Distance</th><th className="p-2">Course</th><th className="p-2">No wind</th><th className="p-2">Wind model</th><th className="p-2">Wind delta</th><th className="p-2">Cumulative</th></tr></thead><tbody>{rows.map(({leg, cumulative}) => { const delta = leg.no_wind_duration_seconds === null ? null : leg.duration_seconds - leg.no_wind_duration_seconds; return <tr className="border-t border-slate-800" key={leg.id}><td className="p-2 font-medium text-white">{leg.from} → {leg.to}</td><td className="p-2">{leg.distance_nm.toFixed(1)} NM</td><td className="p-2">{Math.round(leg.course_true_degrees).toString().padStart(3, "0")}°T</td><td className="p-2">{leg.no_wind_duration_seconds === null ? "Unavailable" : duration(leg.no_wind_duration_seconds)}</td><td className="p-2">{duration(leg.duration_seconds)}</td><td className={delta === null || delta === 0 ? "p-2" : delta < 0 ? "p-2 text-emerald-300" : "p-2 text-amber-300"}>{delta === null ? "—" : <>{delta > 0 ? "+" : delta < 0 ? "−" : ""}{duration(Math.abs(delta))}</>}</td><td className="p-2">{duration(cumulative)}</td></tr>; })}</tbody></table></div>;
}

function PhaseTable({legs, segments}: {legs: AMANCalculationLeg[]; segments: AMANCalculationSegment[]}) {
  const phases = new Map<string, {formula: string; name: string; segments: AMANCalculationSegment[]}>();
  for (const segment of segments) {
    const phaseID = segment.phase_id || "legacy";
    const phase = phases.get(phaseID) ?? {name: segment.phase_name || "Legacy model segment", formula: segment.phase_formula || "Phase metadata was not retained", segments: []};
    phase.segments.push(segment);
    phases.set(phaseID, phase);
  }
  if (phases.size === 0) return <div className="rounded bg-slate-800 p-3 text-sm text-slate-300">Phase-level inputs were not retained for this prediction.</div>;
  const phaseEntries = [...phases.entries()];
  return <table className="w-full table-fixed border-collapse text-left text-xs"><thead className="bg-slate-800 text-slate-300"><tr><th className="w-[19%] p-2">Calculation phase</th><th className="w-[16%] p-2">Source geometry</th><th className="w-[15%] p-2">Altitude / distance</th><th className="w-[16%] p-2">Speed model</th><th className="w-[14%] p-2">Wind effect</th><th className="w-[20%] p-2">Time contribution</th></tr></thead><tbody>{phaseEntries.map(([phaseID, {formula, name, segments: phaseSegments}], index) => {
    const distance = phaseSegments.reduce((total, segment) => total + segment.distance_nm, 0);
    const noWindDuration = phaseSegments.reduce((total, segment) => total + segment.no_wind_duration_seconds, 0);
    const durationSeconds = phaseSegments.reduce((total, segment) => total + segment.duration_seconds, 0);
    const delta = durationSeconds - noWindDuration;
    const sourceLegs = [...new Set(phaseSegments.map((segment) => legs[segment.route_leg_index]?.id).filter((id): id is string => Boolean(id)))];
    const ias = [...new Set(phaseSegments.map((segment) => segment.indicated_airspeed_knots === null ? "Observed GS" : `${Math.round(segment.indicated_airspeed_knots)} kt IAS`))].join(", ");
    const windSegments = phaseSegments.filter((segment) => segment.tailwind_knots !== null);
    const windDistance = windSegments.reduce((total, segment) => total + segment.distance_nm, 0);
    const averageWind = windDistance === 0 ? null : windSegments.reduce((total, segment) => total + (segment.tailwind_knots ?? 0) * segment.distance_nm, 0) / windDistance;
    const averageNoWindGS = phaseSegments.reduce((total, segment) => total + segment.no_wind_groundspeed_knots * segment.distance_nm, 0) / distance;
    const averageGS = phaseSegments.reduce((total, segment) => total + segment.groundspeed_knots * segment.distance_nm, 0) / distance;
    const cumulativeDuration = phaseEntries.slice(0, index + 1).reduce((total, [, phase]) => total + phase.segments.reduce((phaseTotal, segment) => phaseTotal + segment.duration_seconds, 0), 0);
    return <tr className="border border-slate-700 align-top" key={phaseID}><td className="break-words p-2"><span className="font-medium text-white">{name}</span><br /><span className="text-slate-400">{formula}</span></td><td className="break-words p-2">{sourceLegs.join(", ") || "Unavailable"}<br /><span className="text-slate-400">{phaseSegments.length} model slice{phaseSegments.length === 1 ? "" : "s"}</span></td><td className="break-words p-2">{Math.round(phaseSegments[0].start_altitude_feet / 100) * 100} → {Math.round(phaseSegments.at(-1)!.end_altitude_feet / 100) * 100} ft<br /><span className="text-slate-400">{distance.toFixed(1)} NM</span></td><td className="break-words p-2">{ias}<br /><span className="text-slate-400">GS {Math.round(averageNoWindGS)} → {Math.round(averageGS)} kt</span></td><td className={averageWind === null || averageWind === 0 ? "break-words p-2" : averageWind > 0 ? "break-words p-2 text-emerald-300" : "break-words p-2 text-amber-300"}>{averageWind === null ? "Not applied" : `${averageWind > 0 ? "+" : ""}${Math.round(averageWind)} kt ${averageWind >= 0 ? "tailwind" : "headwind"}`}</td><td className="break-words p-2">{duration(noWindDuration)} → {duration(durationSeconds)}{delta !== 0 && <><br /><span className={delta < 0 ? "text-emerald-300" : "text-amber-300"}>{delta > 0 ? "+" : "−"}{duration(Math.abs(delta))}</span></>}<br /><span className="text-slate-400">Cumulative: {duration(cumulativeDuration)}</span></td></tr>;
  })}</tbody></table>;
}

function SegmentTable({legs, segments}: {legs: AMANCalculationLeg[]; segments: AMANCalculationSegment[]}) {
  if (segments.length === 0) return <div className="rounded bg-slate-800 p-3 text-sm text-slate-300">Segment-level inputs were not retained for this prediction.</div>;
  return <table className="w-full table-fixed border-collapse text-left text-xs"><thead className="bg-slate-800 text-slate-300"><tr><th className="w-[20%] p-2">Model segment / source</th><th className="w-[16%] p-2">Altitude / track</th><th className="w-[18%] p-2">Speed</th><th className="w-[17%] p-2">Wind</th><th className="w-[16%] p-2">Time</th><th className="w-[13%] p-2">Distance</th></tr></thead><tbody>{segments.map((segment, index) => {
    const routeLeg = legs[segment.route_leg_index];
    const delta = segment.duration_seconds - segment.no_wind_duration_seconds;
    const wind = segment.tailwind_knots;
    const windLabel = wind === null ? "Not applied" : `${wind > 0 ? "+" : ""}${Math.round(wind)} kt ${wind >= 0 ? "tailwind" : "headwind"}`;
    const cumulativeDuration = segments.slice(0, index + 1).reduce((total, current) => total + current.duration_seconds, 0);
    const cumulativeDistance = segments.slice(0, index + 1).reduce((total, current) => total + current.distance_nm, 0);
    const legCoverage = routeLeg ? Math.round((segment.distance_nm / routeLeg.distance_nm) * 100) : null;
    return <tr className="border border-slate-700 align-top" key={`${segment.route_leg_index}-${index}`}><td className="break-words p-2"><span className="font-medium text-white">{index + 1}. {segment.pre_tod ? "Cruise to TOD" : "Descent"}</span><br /><span className="text-slate-400">{routeLeg ? `${routeLeg.from} → ${routeLeg.to}` : "Route unavailable"}</span><br /><span className="text-slate-500">Geometry leg: {routeLeg?.id ?? "unavailable"}</span></td><td className="break-words p-2">{Math.round(segment.start_altitude_feet / 100) * 100} → {Math.round(segment.end_altitude_feet / 100) * 100} ft<br />Sample: FL{Math.round(segment.altitude_feet / 100)} · {Math.round(segment.course_true_degrees).toString().padStart(3, "0")}°T</td><td className="break-words p-2">IAS: {segment.indicated_airspeed_knots === null ? "Observed" : `${Math.round(segment.indicated_airspeed_knots)} kt`}<br />GS: {Math.round(segment.no_wind_groundspeed_knots)} → {Math.round(segment.groundspeed_knots)} kt</td><td className={`break-words p-2 ${wind === null || wind === 0 ? "" : wind > 0 ? "text-emerald-300" : "text-amber-300"}`}>{windLabel}</td><td className="break-words p-2">{duration(segment.no_wind_duration_seconds)} → {duration(segment.duration_seconds)}{delta !== 0 && <><br /><span className={delta < 0 ? "text-emerald-300" : "text-amber-300"}>{delta > 0 ? "+" : "−"}{duration(Math.abs(delta))}</span></>}<br /><span className="text-slate-400">Cum. {duration(cumulativeDuration)}</span></td><td className="break-words p-2">{segment.distance_nm.toFixed(1)} NM<br /><span className="text-slate-400">Cum. {cumulativeDistance.toFixed(1)} NM{legCoverage === null ? "" : ` · ${legCoverage}% leg`}</span></td></tr>;
  })}</tbody></table>;
}

function PredictionSections({calculation}: {calculation: AMANCalculation | null}) {
  const [traceView, setTraceView] = useState<"phases" | "raw">("phases");
  if (!calculation) return <section className="min-w-0"><h3 className="mb-3 font-semibold">Prediction sections</h3><div className="rounded bg-slate-800 p-3 text-sm text-slate-300">No publishable route calculation is available.</div></section>;
  const windDelta = calculation.duration_seconds - calculation.no_wind_duration_seconds;
  return <section className="min-w-0"><h3 className="mb-3 font-semibold">Prediction sections</h3><div className="mb-3 grid gap-3 sm:grid-cols-4 text-sm"><span className="rounded bg-slate-800 p-3">Distance <b>{number(calculation.distance_to_go_nm, " NM")}</b></span><span className="rounded bg-slate-800 p-3">No wind <b>{duration(calculation.no_wind_duration_seconds)}</b></span><span className="rounded bg-slate-800 p-3">Wind model <b>{duration(calculation.duration_seconds)}</b></span><span className="rounded bg-slate-800 p-3">Wind delta <b className={windDelta > 0 ? "text-amber-300" : windDelta < 0 ? "text-emerald-300" : ""}>{windDelta > 0 ? "+" : windDelta < 0 ? "−" : ""}{duration(Math.abs(windDelta))}</b></span></div><LegTable legs={calculation.legs} /><div className="mb-3 mt-6 flex flex-wrap items-end justify-between gap-3"><div><h4 className="font-semibold">Descent-model inner workings</h4><p className="mt-1 text-xs text-slate-400">The phase view groups the persisted model slices; raw mode exposes every individual calculation slice.</p></div><div className="flex overflow-hidden rounded border border-slate-600 text-xs"><button className={traceView === "phases" ? "bg-slate-600 px-3 py-2 text-white" : "bg-slate-900 px-3 py-2 text-slate-300 hover:bg-slate-800"} onClick={() => setTraceView("phases")} type="button">Calculation phases</button><button className={traceView === "raw" ? "bg-slate-600 px-3 py-2 text-white" : "bg-slate-900 px-3 py-2 text-slate-300 hover:bg-slate-800"} onClick={() => setTraceView("raw")} type="button">Raw model segments</button></div></div>{traceView === "phases" ? <PhaseTable legs={calculation.legs} segments={calculation.segments} /> : <SegmentTable legs={calculation.legs} segments={calculation.segments} />}</section>;
}

function stripTime(value: string | null | undefined): string {
  if (!value) return "";
  const parsed = new Date(value);
  return Number.isNaN(parsed.valueOf()) ? "" : parsed.toISOString().slice(11, 19);
}

function stripDifference(left: string | null | undefined, right: string | null | undefined): string {
  if (!left || !right) return "";
  const seconds = Math.round((new Date(left).valueOf() - new Date(right).valueOf()) / 1000);
  if (!Number.isFinite(seconds)) return "";
  const absolute = Math.abs(seconds);
  const sign = seconds > 0 ? "+" : seconds < 0 ? "−" : "";
  return `${sign}${Math.floor(absolute / 60)}′${String(absolute % 60).padStart(2, "0")}″`;
}

function runwayLabel(value: string | null): string {
  return value?.replace(/^ARRIVAL-/, "") || "";
}

function FlightInformationSummary({detail, callsign, estimate, onClose, onToggleTechnical, technicalOpen}: {
  detail: AMANFlightDetail | null;
  callsign: string;
  estimate?: Pick<AMANFlight, "basic_estimate" | "prediction_reason">;
  onClose: () => void;
  onToggleTechnical: () => void;
  technicalOpen: boolean;
}) {
  const flight = detail?.flight;
  const sequence = detail?.slot_basis?.sequence;
  const runway = runwayLabel(flight?.runway_group_id ?? null);
  const runwayAndSequence = sequence ? `${runway}/${sequence}` : runway;
  const callsignAndSequence = sequence ? `${flight?.callsign ?? callsign} / ${sequence}` : flight?.callsign ?? callsign;
  const feeder = flight?.feeder ?? flight?.feeder_fix ?? "";
  const initialRunwayETA = detail?.initial_timing?.runway_eta;
  const initialRunwaySTA = detail?.initial_timing?.runway_sta;
  const currentRunwayETA = detail?.teta_basis?.operational_teta;
  const currentRunwaySTA = detail?.slot_basis?.time;
  const currentRETA = detail?.teta_basis?.raw_reta;
  const feederSTA = flight?.feeder_sta;
  const currentFeederETA = flight?.feeder_eta;
  const route = (detail?.star_route ?? []).map(({fix, eta}) => ({fix, time: stripTime(eta).slice(0, 5)}));
  const directTo = flight?.direct_to;
  const trajectory = detail?.calculation ?? detail?.route_estimate;
  const trajectoryKind = directTo ? "DCT" : trajectory?.legs.length ? "ROUTE" : "";
  const trajectoryFix = directTo ?? trajectory?.legs[0]?.to ?? "";
  const distanceToGo = trajectory?.distance_to_go_nm;
  const plan = detail?.holding_plan;
  const legacyEAT = plan?.eat === undefined;
  const holdingEAT = stripTime(legacyEAT ? plan?.approach_release_time : plan.eat);
  const eatFix = legacyEAT ? flight?.holding_fix : flight?.feeder_fix;
  // Prefer live board quality so recovery is reflected before refreshed HTTP detail arrives.
  const basicEstimate = estimate ? estimate.basic_estimate : detail?.teta_basis?.prediction_basis === "basic_terminal";
  const estimateReason = estimate ? estimate.prediction_reason : detail?.teta_basis?.degradation_reason;

  const headerCell = "grid min-w-0 place-items-center overflow-hidden bg-[#8ae1d9] text-center font-semibold leading-normal";
  const accentHeaderCell = `${headerCell} !bg-[#2dd3cc]`;
  const bodyCell = "grid min-w-0 place-items-center overflow-hidden bg-[#eff1e9] text-center font-semibold leading-normal";
  const shadedBodyCell = `${bodyCell} !bg-[#c1d4c8]`;

  return <section aria-label="Flight information summary" className="[container-type:inline-size] grid w-full grid-cols-[minmax(0,1578fr)_minmax(0,80fr)] bg-[#313131] font-['Rubik',sans-serif] text-black">
    <DialogTitle className="col-span-2 grid h-[2.111cqw] min-h-5 place-items-center bg-[#313131] pr-[4.825cqw] text-[clamp(11px,1.206cqw,20px)] font-semibold leading-normal tracking-normal text-white">
      <span aria-hidden="true">Flight Information</span><span className="sr-only">{flight?.callsign ?? callsign} — route &amp; prediction detail</span>
    </DialogTitle>
    <span className="sr-only">state revision {detail?.revision ?? ""}</span>
    <div
      className="relative col-start-1 row-start-2 grid h-[7.841cqw] bg-[linear-gradient(to_bottom,#8ae1d9_31.538%,#eff1e9_31.538%)]"
      style={{gridTemplateColumns: "139fr 492fr 102fr 86fr 88fr 102fr 86fr 95fr 102fr 86fr 90fr 110fr", gridTemplateRows: "41fr 43fr 46fr"}}
    >
      <div className={`${accentHeaderCell} text-[clamp(9px,1.206cqw,20px)]`} style={{gridColumn: 1, gridRow: 1}}>{callsignAndSequence}</div>
      <div className={`${bodyCell} text-[clamp(9px,1.206cqw,20px)]`} style={{gridColumn: 1, gridRow: 2}}>{flight ? `${flight.origin || ""} ${flight.destination || detail?.airport || ""}` : ""}</div>
      <div className={`${bodyCell} text-[clamp(9px,1.206cqw,20px)]`} style={{gridColumn: 1, gridRow: 3}}>{flight && <span className="whitespace-nowrap"><span>{flight.aircraft_type}</span>{flight.aircraft_type && flight.wake_category && " / "}{flight.wake_category}</span>}</div>

      <div className={`${headerCell} text-[clamp(9px,1.206cqw,20px)]`} style={{gridColumn: 2, gridRow: 1}}>ROUTE</div>
      <div aria-label="STAR waypoint estimates" className="flex min-w-0 overflow-x-auto overflow-y-hidden bg-[#eff1e9] text-center leading-normal focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-black [scrollbar-width:none] [&::-webkit-scrollbar]:hidden" style={{gridColumn: 2, gridRow: "2 / 4"}} tabIndex={0}>
        {route.map(({fix, time}, index) => <div className="grid h-full min-w-[4.945cqw] shrink-0 basis-1/6 grid-rows-[43fr_46fr] place-items-center px-[0.15cqw]" key={`${index}-${fix}`}>
          <span className="max-w-full truncate text-[clamp(8px,1.206cqw,20px)] font-semibold">{fix}</span>
          <span className="text-[clamp(8px,1.086cqw,18px)] font-normal">{time}</span>
        </div>)}
      </div>

      <div className={`${accentHeaderCell} text-[clamp(9px,1.206cqw,20px)]`} style={{gridColumn: 3, gridRow: 1}}>{feeder}</div>
      <div className={`${shadedBodyCell} grid-rows-[43fr_46fr] text-[clamp(9px,1.206cqw,20px)]`} style={{gridColumn: 3, gridRow: "2 / 4"}}><span>ETA-FF</span><span>STA-FF</span></div>

      <div className={`${headerCell} text-[clamp(8px,1.086cqw,18px)]`} style={{gridColumn: 4, gridRow: 1}}>INITIAL</div>
      <div aria-label="Initial ETA-FF" className={`${bodyCell} text-[clamp(8px,1.086cqw,18px)] tabular-nums`} style={{gridColumn: 4, gridRow: 2}}>{stripTime(detail?.initial_timing?.feeder_eta)}</div>
      <div aria-label="Initial STA-FF" className={`${bodyCell} text-[clamp(8px,1.086cqw,18px)] tabular-nums`} style={{gridColumn: 4, gridRow: 3}}>{stripTime(detail?.initial_timing?.feeder_sta)}</div>
      <div className={`${headerCell} text-[clamp(8px,1.086cqw,18px)]`} style={{gridColumn: 5, gridRow: 1}}>CURRENT</div>
      <div aria-label="Current ETA-FF" className={`${bodyCell} text-[clamp(8px,1.086cqw,18px)] tabular-nums`} style={{gridColumn: 5, gridRow: 2}}>{stripTime(currentFeederETA)}</div>
      <div aria-label="Current STA-FF" className={`${bodyCell} text-[clamp(8px,1.086cqw,18px)] tabular-nums`} style={{gridColumn: 5, gridRow: 3}}>{stripTime(feederSTA)}</div>

      <div className={`${accentHeaderCell} text-[clamp(9px,1.206cqw,20px)]`} style={{gridColumn: 6, gridRow: 1}}>{runwayAndSequence}</div>
      <div className={`${shadedBodyCell} grid-rows-[43fr_46fr] text-[clamp(9px,1.206cqw,20px)]`} style={{gridColumn: 6, gridRow: "2 / 4"}}><span>ETA</span><span>STA</span></div>

      <div className={`${headerCell} text-[clamp(8px,1.086cqw,18px)]`} style={{gridColumn: 7, gridRow: 1}}>INITIAL</div>
      <div aria-label="Initial runway ETA" className={`${bodyCell} text-[clamp(8px,1.086cqw,18px)] tabular-nums`} style={{gridColumn: 7, gridRow: 2}}>{stripTime(initialRunwayETA)}</div>
      <div aria-label="Initial runway STA" className={`${bodyCell} text-[clamp(8px,1.086cqw,18px)] tabular-nums`} style={{gridColumn: 7, gridRow: 3}}>{stripTime(initialRunwaySTA)}</div>
      <div className={`${headerCell} text-[clamp(8px,1.086cqw,18px)]`} style={{gridColumn: 8, gridRow: 1}}>CURRENT</div>
      <div aria-label="Current runway ETA" className={`${bodyCell} text-[clamp(8px,1.086cqw,18px)] tabular-nums`} style={{gridColumn: 8, gridRow: 2}}>{stripTime(currentRunwayETA)}</div>
      <div aria-label="Current runway STA" title="Committed runway slot (UTC)" className={`${bodyCell} text-[clamp(8px,1.086cqw,18px)] tabular-nums`} style={{gridColumn: 8, gridRow: 3}}>{stripTime(currentRunwaySTA)}</div>

      <div className={`${accentHeaderCell} text-[clamp(9px,1.206cqw,20px)]`} style={{gridColumn: 9, gridRow: 1}}>{runwayAndSequence}</div>
      <div className={`${bodyCell} text-[clamp(9px,1.206cqw,20px)]`} style={{gridColumn: 9, gridRow: 2}}>TOTAL</div>
      <div className={`${bodyCell} text-[clamp(9px,1.206cqw,20px)]`} style={{gridColumn: 9, gridRow: 3}}>ACC</div>

      <div className={`${headerCell} text-[clamp(8px,1.086cqw,18px)]`} style={{gridColumn: 10, gridRow: 1}}>INITIAL</div>
      <div aria-label="Initial total delay" title="STA − ETA" className={`${bodyCell} text-[clamp(8px,1.086cqw,18px)] tabular-nums`} style={{gridColumn: 10, gridRow: 2}}>{stripDifference(initialRunwaySTA, initialRunwayETA)}</div>
      <div aria-label="Initial accumulated delay" className={`${bodyCell} text-[clamp(8px,1.086cqw,18px)]`} style={{gridColumn: 10, gridRow: 3}} />
      <div className={`${headerCell} text-[clamp(8px,1.086cqw,18px)]`} style={{gridColumn: 11, gridRow: 1}}>CURRENT</div>
      <div aria-label="Current total delay" title="STA − ETA" className={`${bodyCell} text-[clamp(8px,1.086cqw,18px)] tabular-nums`} style={{gridColumn: 11, gridRow: 2}}>{stripDifference(currentRunwaySTA, currentRunwayETA)}</div>
      <div aria-label="Current accumulated delay" title="RETA − TETA" className={`${bodyCell} text-[clamp(8px,1.086cqw,18px)] tabular-nums`} style={{gridColumn: 11, gridRow: 3}}>{stripDifference(currentRETA, currentRunwayETA)}</div>

      <button aria-expanded={technicalOpen} aria-label="Technical evidence" className={`${accentHeaderCell} text-[clamp(9px,1.206cqw,20px)] hover:brightness-110 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-3px] focus-visible:outline-black`} onClick={onToggleTechnical} style={{gridColumn: 12, gridRow: 1}} type="button">Trajectory</button>
      <div aria-label={directTo ? `Direct to ${trajectoryFix}` : `Route via ${trajectoryFix}`} className={`${bodyCell} grid-rows-3 text-[clamp(8px,1.086cqw,18px)]`} style={{gridColumn: 12, gridRow: "2 / 4"}}><span>{trajectoryKind}</span><span className="font-normal">{distanceToGo == null ? "" : `${Math.round(distanceToGo)}nm`}</span><span>{trajectoryFix}</span></div>

      {/* Firefox includes unscaled divider dimensions in scroll overflow unless the decorative layer is clipped. */}
      <div aria-hidden="true" className="pointer-events-none absolute inset-0 overflow-clip">
        <div className="absolute left-0 top-0 h-[130px] w-[1658px] origin-top-left [zoom:calc(100cqw/1658px)]">
          {[139, 631, 733, 1190, 1292, 1468].map((left) => <img alt="" className="absolute max-w-none origin-top-left -rotate-90" key={left} src={divider130} style={{left, top: 130}} />)}
          {[907, 1011].map((left) => <img alt="" className="absolute max-w-none origin-top-left -rotate-90" key={left} src={divider129} style={{left, top: 129}} />)}
          <img alt="" className="absolute left-0 top-[40px] max-w-none" src={headerDivider} />
        </div>
      </div>
    </div>
    <dl aria-label="Holding information" className="col-start-1 row-start-3 flex min-h-[2.594cqw] flex-wrap items-stretch border-r-[0.121cqw] border-t-[0.121cqw] border-white bg-[#eff1e9] text-[clamp(9px,1.206cqw,20px)] font-semibold leading-normal">
      <div className="flex min-h-[2.473cqw] shrink-0 items-center gap-[0.724cqw] border-r-[0.121cqw] border-white bg-[#c1d4c8] px-[0.965cqw]"><dt>HOLDING</dt><dd aria-label="Holding fix">{flight?.holding_fix || ""}</dd></div>
      <div className="flex min-h-[2.473cqw] shrink-0 items-center gap-[0.724cqw] border-r-[0.121cqw] border-white bg-[#2dd3cc] px-[0.965cqw]" title={legacyEAT ? "Expected approach time at the holding fix" : "Expected approach time at the feeder fix"}><dt>EAT{holdingEAT && eatFix ? ` ${eatFix}` : ""}</dt><dd className="whitespace-nowrap tabular-nums"><span aria-label="Holding EAT">{holdingEAT}</span>{holdingEAT && <> <span className="text-[clamp(8px,0.965cqw,16px)] font-normal">UTC</span></>}</dd></div>
      <div className="flex min-h-[2.473cqw] shrink-0 items-center gap-[0.724cqw] px-[0.965cqw]"><dt className="font-normal">Expected hold</dt><dd aria-label="Expected holding duration" className="tabular-nums">{detail?.holding_plan ? duration(detail.holding_plan.expected_holding_seconds) : ""}</dd></div>
      {basicEstimate && <div className="flex min-w-[min(100%,24rem)] flex-1 items-center gap-[0.724cqw] border-l-[0.121cqw] border-white px-[0.965cqw] py-[0.24cqw] text-[clamp(9px,0.965cqw,16px)] font-normal">
        <dt className="shrink-0 font-semibold"><span aria-hidden="true">≈ </span>Basic estimate</dt>
        <dd aria-label="Basic estimate reason" className="min-w-0 [overflow-wrap:anywhere]">{estimateReason || "Prediction reason unavailable."}</dd>
      </div>}
    </dl>
    <div data-testid="flight-detail-close-panel" className="relative col-start-2 row-span-2 row-start-2 grid bg-[#555355] pb-[0.784cqw] pl-[0.362cqw] pr-[0.422cqw] pt-[0.603cqw]">
      <button aria-label="Close flight detail" className="grid place-items-center bg-[#313131] text-[clamp(9px,1.206cqw,20px)] font-semibold text-white outline-none hover:bg-[#3b3b3b] focus-visible:underline focus-visible:decoration-2 focus-visible:underline-offset-4" onClick={onClose} type="button">Close</button>
      <div aria-hidden="true" className="pointer-events-none absolute inset-0 overflow-clip"><div className="absolute left-0 top-0 h-[130px] w-[80px] origin-top-left [zoom:calc(100cqw/1658px)]"><img alt="" className="absolute left-0 top-[130px] max-w-none origin-top-left -rotate-90" src={closeDivider} /></div></div>
    </div>
  </section>;
}

export function AMANFlightDetailDialog({airport, callsign, revision, board, estimate, coordination, initialAction, missedApproach, removal, recompute, onClose, restoreFocus}: {airport: string; callsign: string; revision?: number; board?: import("@/api/sessions").BoardContext; estimate?: Pick<AMANFlight, "basic_estimate" | "prediction_reason">; coordination?: {
  requests: AMANCoordinationRequest[]; canSubmit: boolean; submitting: boolean; rejection?: string | null;
  onSubmit: (submission: {kind: "route_direct"; route?: string; direct_to?: string} | {kind: "speed"; requested: string}) => void;
}; initialAction?: "missed-approach" | "removal"; missedApproach?: MissedApproachAction; removal?: RemovalAction; recompute?: {
  disabled: boolean; pending: boolean; rejection?: string; onRecompute: () => void;
}; onClose: () => void; restoreFocus?: () => void}) {
  const {getAccessTokenSilently} = useAuth0();
  const [detail, setDetail] = useState<AMANFlightDetail | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [coordinationOpen, setCoordinationOpen] = useState(false);
  const [missedApproachOpen, setMissedApproachOpen] = useState(false);
  const [removalOpen, setRemovalOpen] = useState(false);
  const [technicalOpen, setTechnicalOpen] = useState(false);
  const returnFocusRef = useRef(document.activeElement instanceof HTMLElement ? document.activeElement : null);
  const dialogRef = useRef<HTMLDivElement>(null);
  const detailKey = useMemo(() => `${airport}/${callsign}`, [airport, callsign]);
  const loadedDetailKey = useRef<string | null>(null);

  useEffect(() => {
    setCoordinationOpen(false);
    setMissedApproachOpen(initialAction === "missed-approach");
    setRemovalOpen(initialAction === "removal");
    setTechnicalOpen(false);
  }, [detailKey, initialAction]);

  useEffect(() => {
    const abort = new AbortController();
    void (async () => {
      if (loadedDetailKey.current !== detailKey) {
        setLoading(true);
        setDetail(null);
      }
      setError(null);
      try {
        const token = requireAccessToken(await getAccessTokenSilently());
        const value = await fetchAMANFlightDetail(token, airport, callsign, abort.signal, board);
        if (!abort.signal.aborted) {
          loadedDetailKey.current = detailKey;
          setDetail(value);
        }
      } catch (reason) {
        if (!abort.signal.aborted) setError(reason instanceof Error ? reason.message : "Unable to load AMAN flight detail.");
      } finally {
        if (!abort.signal.aborted) setLoading(false);
      }
    })();
    return () => abort.abort();
  }, [airport, callsign, revision, getAccessTokenSilently, detailKey, board]);

  const openMissedApproach = () => {
    setCoordinationOpen(false);
    setRemovalOpen(false);
    setMissedApproachOpen(true);
  };
  const openRemoval = () => {
    setCoordinationOpen(false);
    setMissedApproachOpen(false);
    setRemovalOpen(true);
  };
  const openCoordination = () => {
    setMissedApproachOpen(false);
    setRemovalOpen(false);
    setCoordinationOpen(true);
  };

  return <Dialog onOpenChange={(open) => !open && onClose()} open>
    <DialogContent
      ref={dialogRef}
      onOpenAutoFocus={(event) => {event.preventDefault(); dialogRef.current?.focus();}}
      onCloseAutoFocus={(event) => {
        event.preventDefault();
        if (restoreFocus) restoreFocus();
        else returnFocusRef.current?.focus();
      }}
      className="flex max-h-[calc(100dvh-1rem)] w-[min(1658px,calc(100vw-1rem))] max-w-none flex-col gap-0 overflow-hidden border-0 bg-[#555355] p-0 text-white shadow-2xl outline-none [&>button]:hidden"
    >
      <FlightInformationSummary callsign={callsign} detail={detail} estimate={estimate} onClose={onClose} onToggleTechnical={() => setTechnicalOpen((open) => !open)} technicalOpen={technicalOpen} />
      {(missedApproach || removal || coordination || recompute) && <header className="flex items-center justify-between border-t-2 border-[#dcdcdc] bg-[#555355] px-3 py-2 font-['Rubik',sans-serif]">
        <span className="text-xs">state revision {detail?.revision ?? "—"}</span>
        <div className="flex gap-2">
          {recompute && <button className="rounded border border-cyan-400 px-3 py-1 text-sm hover:bg-slate-700 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white disabled:opacity-50" disabled={recompute.disabled || recompute.pending} onClick={recompute.onRecompute} type="button">{recompute.pending ? "Recomputing…" : "Recompute"}</button>}
          {missedApproach && <button aria-expanded={missedApproachOpen} className="rounded border border-amber-400 px-3 py-1 text-sm hover:bg-slate-700 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white" disabled={missedApproach.confirmed} onClick={openMissedApproach} type="button">{missedApproach.confirmed ? "Missed approach confirmed" : "Missed approach"}</button>}
          {removal && <button
            aria-controls="remove-flight-confirmation"
            aria-expanded={removalOpen}
            className="rounded border border-red-400 px-3 py-1 text-sm hover:bg-slate-700 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white"
            disabled={removal.confirmed}
            onClick={openRemoval}
            type="button"
          >{removal.confirmed ? "Removed from AMAN" : "Remove from AMAN"}</button>}
          {coordination && <button aria-expanded={coordinationOpen} className="rounded border border-cyan-400 px-3 py-1 text-sm hover:bg-slate-700 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white" onClick={openCoordination} type="button">Coordinate</button>}
        </div>
      </header>}
      {recompute?.rejection && <p className="border-t border-red-500 bg-red-950 px-3 py-2 text-sm text-red-100" role="alert">{recompute.rejection}</p>}
      {missedApproachOpen && missedApproach && <MissedApproachConfirmation action={missedApproach} onClose={() => setMissedApproachOpen(false)} />}
      {removalOpen && removal && <RemovalConfirmation action={removal} onClose={() => setRemovalOpen(false)} />}
      {technicalOpen && <div className="min-h-0 overflow-x-hidden overflow-y-auto p-3 sm:p-5">
        {loading && <div className="grid min-h-80 place-items-center text-slate-300">Loading current AMAN detail…</div>}
        {error && <div role="alert" className="rounded border border-red-500 bg-red-950 p-4 text-red-100">{error}</div>}
        {detail && <div className="grid gap-6 2xl:grid-cols-[minmax(0,1fr)_minmax(360px,0.8fr)]">
          <div className="grid min-w-0 gap-6"><RouteMap detail={detail} /><section className="min-w-0 rounded border border-slate-700 p-4"><h3 className="mb-2 font-semibold">Filed flight plan route</h3><p className="mb-3 text-xs text-slate-400">Filed routing is shown separately from the operational geometry and has not been treated as a flown track.</p>{detail.flight.filed_route ? <code className="block whitespace-pre-wrap break-words rounded bg-slate-950 p-3 font-mono text-xs leading-5 text-slate-200">{detail.flight.filed_route}</code> : <p className="text-sm text-slate-400">No filed route is available from the flight plan.</p>}</section></div>
          <div className="grid min-w-0 content-start gap-6"><section className="rounded border border-slate-700 p-4"><h3 className="mb-3 font-semibold">Aircraft & performance input</h3><dl className="grid grid-cols-[1fr_auto] gap-x-6 gap-y-3 text-sm"><dt>Controller STAR</dt><dd>{detail.flight.controller_star_family ?? "Automatic"}</dd><dt>Aircraft ICAO</dt><dd>{detail.flight.aircraft_type ?? "Unavailable"}</dd><dt>Wake category</dt><dd>{detail.flight.wake_category ?? "Unavailable"}</dd><dt>Observed altitude</dt><dd>{number(detail.position?.altitude_feet ?? null, " ft")}</dd><dt>Observed groundspeed</dt><dd>{number(detail.position?.groundspeed_knots ?? null, " kt")}</dd><dt>Derived true track</dt><dd>{number(detail.position?.track_true_degrees ?? null, "°T")}</dd><dt>Performance profile</dt><dd>{detail.teta_basis?.performance_profile_id ?? "Unavailable"}</dd><dt>Wind source</dt><dd>{detail.teta_basis?.weather_source ?? "Unavailable"}</dd></dl></section><section className="rounded border border-slate-700 p-4"><h3 className="mb-3 font-semibold">Operational TETA basis</h3>{detail.teta_basis ? <><dl className="grid grid-cols-[1fr_auto] gap-x-6 gap-y-3 text-sm"><dt>Raw TETA</dt><dd>{displayTime(detail.teta_basis.raw_teta)}</dd><dt>Accepted raw RETA</dt><dd>{displayTime(detail.teta_basis.raw_reta)}</dd><dt>Operational TETA</dt><dd className="font-semibold text-amber-300">{displayTime(detail.teta_basis.operational_teta)}</dd><dt>Prediction basis</dt><dd>{detail.teta_basis.prediction_basis || "Legacy/unspecified"}</dd><dt>Operational rule</dt><dd>{detail.teta_basis.operational_reason}</dd><dt>Freeze protection</dt><dd><FreezeDetail reason={detail.teta_basis.freeze_reason} /></dd><dt>Prediction input</dt><dd>{displayTime(detail.teta_basis.input_observed_at)}</dd></dl><div className="mt-4 border-t border-slate-700 pt-3 text-xs text-slate-300">Model {detail.teta_basis.model_version} · config {detail.teta_basis.config_version} · confidence {detail.teta_basis.confidence}<br />Profile {detail.teta_basis.performance_profile_id ?? "unavailable"} · weather {detail.teta_basis.weather_source ?? "unavailable"}<br />Sources: {detail.teta_basis.sources.join(", ") || "none"}{detail.teta_basis.degradation_reason && <><br /><span className="text-amber-300">Degraded: {detail.teta_basis.degradation_reason}</span></>}</div></> : <p className="text-sm text-slate-400">No publishable TETA calculation.</p>}</section>
            <section className="rounded border border-slate-700 p-4"><h3 className="mb-3 font-semibold">Operational slot basis</h3>{detail.slot_basis ? <dl className="grid grid-cols-[1fr_auto] gap-x-6 gap-y-3 text-sm"><dt>Committed slot</dt><dd className="font-semibold text-cyan-300">{displayTime(detail.slot_basis.time)}</dd><dt>Runway group / sequence</dt><dd>{detail.slot_basis.runway_group_id} / {detail.slot_basis.sequence}</dd><dt>Slot reason</dt><dd>{detail.slot_basis.reason}</dd><dt>Feasibility</dt><dd className={detail.slot_basis.infeasible ? "font-semibold text-red-300" : "text-emerald-300"}>{detail.slot_basis.infeasible ? "Infeasible — controller action required" : "Feasible"}</dd><dt>Active rate</dt><dd>{detail.slot_basis.rate_per_hour || "Unavailable"} / hour</dd><dt>Preceding slot</dt><dd>{detail.slot_basis.previous_flight ? `${detail.slot_basis.previous_flight.callsign} ${displayTime(detail.slot_basis.previous_flight.slot_time)}` : "None"}</dd><dt>Protected by freeze</dt><dd>{detail.slot_basis.frozen ? "Yes" : "No"}</dd></dl> : <p className="text-sm text-slate-400">No committed operational slot.</p>}</section>
            {detail.holding_plan && <section className="rounded border border-slate-700 p-4"><h3 className="mb-3 font-semibold">Expected holding & approach release</h3><dl className="grid grid-cols-[1fr_auto] gap-x-6 gap-y-3 text-sm"><dt>Hold entry</dt><dd>{displayTime(detail.holding_plan.holding_entry_time)}</dd><dt>Expected holding</dt><dd className="font-semibold text-cyan-300">{duration(detail.holding_plan.expected_holding_seconds)}</dd><dt>Release for approach</dt><dd className="font-semibold text-amber-300">{displayTime(detail.holding_plan.approach_release_time)}</dd><dt>Accepted transit</dt><dd>{duration(detail.holding_plan.post_holding_transit_seconds)}</dd>{(detail.holding_plan.additional_approach_seconds ?? 0) > 0 && <><dt>Additional approach time</dt><dd>{duration(detail.holding_plan.additional_approach_seconds!)}</dd></>}</dl><p className="mt-3 text-xs text-slate-400">Accepted transit and any additional approach time are planned against the landing slot. The current trajectory calculation is shown separately.</p></section>}
            {detail.teta_basis?.baseline && <section className="rounded border border-slate-700 p-4 text-sm"><h3 className="mb-3 font-semibold">Initial baseline & review</h3><div>Baseline: {displayTime(detail.teta_basis.baseline.arrival_at)} ({detail.teta_basis.baseline.source})</div>{detail.teta_basis.eta_review && <div className="mt-3 rounded bg-amber-950/60 p-3">Review: {detail.teta_basis.eta_review.status}; selected {displayTime(detail.teta_basis.eta_review.selected_teta)}.</div>}</section>}
            {detail.teta_basis && <section className="rounded border border-slate-700 p-4 text-sm"><h3 className="mb-3 font-semibold">Raw prediction samples</h3>{detail.teta_basis.raw_samples.length ? <ul className="space-y-2 text-slate-300">{detail.teta_basis.raw_samples.map((sample) => <li key={sample.generated_at}>{displayTime(sample.generated_at)} → {displayTime(sample.teta)}</li>)}</ul> : <p className="text-slate-400">No smoothing samples retained.</p>}</section>}
          </div>
          <div className="min-w-0 2xl:col-span-2"><PredictionSections calculation={detail.calculation} /></div>
        </div>}
      </div>}
      {coordinationOpen && detail && coordination && <AMANCoordinationRequestDialog
        callsign={detail.flight.callsign}
        canSubmit={coordination.canSubmit}
        onClose={() => setCoordinationOpen(false)}
        onSubmit={coordination.onSubmit}
        rejection={coordination.rejection}
        requests={coordination.requests}
        submitting={coordination.submitting}
      />}
    </DialogContent>
  </Dialog>;
}
