import type {ButtonHTMLAttributes, ReactNode} from "react";

import type {AMANFlight} from "@/api/aman";
import {cn} from "@/lib/utils";
import {freezePresentation} from "./freeze-presentation";
import {formatAMANClearedAltitude, formatGainLoss, type AMANGainLossPresentationContext} from "./presentation";

export type AMANAircraftTargetOptionalField =
  | "feeder-fix-eta"
  | "total-delay"
  | "runway"
  | "wtc"
  | "aircraft-type"
  | "feeder-fix";

export interface AMANAircraftTargetField {
  id: AMANAircraftTargetOptionalField;
  label: string;
  value: ReactNode;
}

export interface AMANAircraftTargetProps {
  moveProps?: Pick<ButtonHTMLAttributes<HTMLButtonElement>, "draggable" | "title" | "onDragStart" | "onDragEnd" | "onDragOver" | "onDragLeave" | "onDrop" | "onKeyDown" | "aria-keyshortcuts"> & {dropTarget?: boolean};
  flight: Pick<AMANFlight, "callsign" | "data_status" | "freeze_reason" | "gain_loss_seconds" | "lifecycle_state" | "sequence_disposition" | "expedited" | "runway_gap_exception" | "basic_estimate" | "approach_release_forecast_time" | "cleared_altitude">;
  guidance: Omit<AMANGainLossPresentationContext, "fresh">;
  selected?: boolean;
  disabled?: boolean;
  leadingFields?: readonly AMANAircraftTargetField[];
  trailingFields?: readonly AMANAircraftTargetField[];
  /** Receives the target element so menus can open over the callsign. */
  onSelect?: (target: HTMLElement) => void;
  emphasis?: "primary" | "subdued";
  dimmed?: boolean;
  compact?: boolean;
  delayFirst?: boolean;
  transitionAltitude?: number;
}

function lifecyclePresentation(flight: AMANAircraftTargetProps["flight"]): {label: string; tone: string} {
  if (flight.sequence_disposition === "desequenced") {
    return {label: flight.expedited ? "Expedited" : "Desequenced", tone: "text-violet-300"};
  }
  const freeze = freezePresentation(flight.freeze_reason);
  if (freeze && flight.freeze_reason === "superstable") {
    return {label: freeze.label, tone: "text-[#dcdcdc]"};
  }

  switch (flight.lifecycle_state) {
    case "unstable":
      return {label: "Unstable", tone: "text-[#6e996e]"};
    case "stable":
      return {
        label: freeze?.label ?? "Stable",
        tone: "text-[#96d796]",
      };
    default:
      return {
        label: flight.lifecycle_state.replace("_", " "),
        tone: "text-[#dcdcdc]",
      };
  }
}

function delayTone(delay: string): string {
  if (delay === "Unavailable") return "text-[#dcdcdc]";
  if (!delay.startsWith("L")) return "text-[#96d796]";
  return Number.parseInt(delay.slice(1), 10) >= 4
    ? "text-[#e65b5b]"
    : "text-[#f0e129]";
}

function TargetFields({fields}: {fields: readonly AMANAircraftTargetField[]}): ReactNode {
  return fields.map((field) => (
    <span className="flex items-center truncate px-1" data-field={field.id} key={field.id} title={field.label}>
      {field.value}
    </span>
  ));
}

/** Compact MAESTRO target. Field selection and values remain caller-owned. */
export function AMANAircraftTarget({
  moveProps,
  flight,
  guidance,
  selected = false,
  disabled = false,
  leadingFields = [],
  trailingFields = [],
  onSelect,
  emphasis,
  dimmed = false,
  compact = false,
  delayFirst = false,
  transitionAltitude = 0,
}: AMANAircraftTargetProps) {
  const {dropTarget, ...moveHandlers} = moveProps ?? {};
  const clearedAltitude = formatAMANClearedAltitude(flight.cleared_altitude, transitionAltitude);
  const delay = formatGainLoss(flight.gain_loss_seconds, {
    ...guidance,
    fresh: flight.data_status === "fresh",
  });
  const lifecycle = lifecyclePresentation(flight);
  const retainedGuidance = !guidance.connected || flight.data_status !== "fresh";
  const guidanceTone = retainedGuidance ? "text-[#a0a0a0]" : delayTone(delay);
  const forecastRelease = flight.approach_release_forecast_time;
  const guidanceTitle = retainedGuidance ? "Last known gain/lose; awaiting current prediction"
    : forecastRelease ? `Gain/lose includes forecast approach absorption. Forecast release ${new Date(forecastRelease).toISOString().slice(11, 19)} UTC; release is not committed.` : undefined;
  const displayedDelay = forecastRelease && delay !== "Unavailable" ? `~${delay}` : delay;
  const delayField = flight.gain_loss_seconds === null ? null : (
    <span title={guidanceTitle} data-retained-guidance={retainedGuidance || undefined} className={cn("flex items-center justify-center", compact ? "min-w-7 px-1" : "min-w-10 px-1.5", guidanceTone)}>{displayedDelay}</span>
  );
  return (
    <button
      {...moveHandlers}
      aria-label={`Select ${flight.callsign}; ${lifecycle.label}${delayField ? `; current delay ${delay}` : ""}${forecastRelease ? "; Forecast approach release; not committed" : ""}${flight.basic_estimate ? "; Basic estimate" : ""}${emphasis ? `; ${emphasis === "primary" ? "emphasized STAR family" : "other STAR family"}` : ""}${clearedAltitude ? `; cleared altitude ${clearedAltitude}` : ""}`}
      aria-pressed={selected}
      className={cn(
        "group inline-flex min-h-7 max-w-[358px] items-stretch overflow-hidden rounded border-2 border-transparent bg-transparent text-left font-mono text-[11px] font-semibold leading-none text-[#dcdcdc]",
        // Hover previews the selected box, so it matches the selected style exactly.
        // A plain :hover variant is used because Tailwind's hover: only applies
        // under @media (hover: hover), which touch-capable displays can fail.
        !selected && "[&:hover]:border-white [&:hover]:bg-[#5174B8] focus-visible:border-white focus-visible:bg-[#a3d5e8] focus-visible:text-white [&:focus-visible>span]:!text-white focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-white",
        "disabled:cursor-not-allowed disabled:opacity-60",
        selected && "border-white bg-[#5174B8] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-white",
        emphasis === "primary" && "text-[#96d796] [&>span:not([data-retained-guidance])]:!text-[#96d796]",
        emphasis === "subdued" && "text-[#686868] [&>span:not([data-retained-guidance])]:!text-[#686868]",
        dimmed && "text-[#747474] [&>span]:!text-[#747474]",
        moveHandlers.draggable && "cursor-grab",
        dropTarget && "outline-2 outline-amber-300 bg-[#244477]",
      )}
      data-aman-target={flight.callsign}
      data-dimmed={dimmed || undefined}
      data-emphasis={emphasis}
      disabled={disabled}
      onClick={(event) => onSelect?.(event.currentTarget)}
      type="button"
    >
      <TargetFields fields={leadingFields} />
      {delayFirst && delayField}
      <span className={cn("flex items-center", compact ? "min-w-14 px-1.5" : "min-w-20 px-2", lifecycle.tone)}>
        {flight.callsign}
        {flight.basic_estimate && <span aria-hidden="true" className="ml-0.5 shrink-0 font-normal">≈</span>}
      </span>
      {!delayFirst && delayField}
      {clearedAltitude && <span className="flex shrink-0 items-center px-1 text-[#a9bdc5]" data-field="cfl" title="Cleared flight level (EuroScope)">{clearedAltitude}</span>}
      <TargetFields fields={trailingFields} />
      <span className="sr-only">{lifecycle.label}</span>
      {flight.runway_gap_exception && <span className="flex items-center border-l border-dashed border-amber-200 bg-amber-950 px-1 text-[9px] text-amber-100" title={`Audited manual placement inside GAP ${flight.runway_gap_exception.gap_id}`}>GAP EXCEPTION</span>}
      {selected && <span className="sr-only">Selected</span>}
    </button>
  );
}
