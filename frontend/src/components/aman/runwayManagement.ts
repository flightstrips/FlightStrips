import type {AMANCommandIntent, AMANFlight, AMANRunwayGroup} from "@/api/aman";
import {quickGapIntent, type GapPlacement} from "./quickGapIntent";

export const runwayTabs = ["GAP", "Closure", "Extra Flight", "Arrival rate"] as const;
export type RunwayTab = (typeof runwayTabs)[number];
export type RunwayMode = "Time block" | "Slot count" | "Aircraft" | "After aircraft";

export interface RunwayDraft {
  tab: RunwayTab;
  mode: RunwayMode;
  anchor: string;
  placement: GapPlacement;
  start: string;
  end: string;
  count: string;
  minutes: string;
  indefinite: boolean;
  reason: string;
  label: string;
  rate: string;
}

export interface ScheduleItem {
  id: string;
  tab: RunwayTab;
  start: string;
  end?: string | null;
  label: string;
}

export function schedule(group: AMANRunwayGroup): ScheduleItem[] {
  const items: ScheduleItem[] = [
    ...(group.gaps ?? []).map((item) => ({...item, tab: "GAP" as const})),
    ...(group.closures ?? []).map((item) => ({...item, tab: "Closure" as const, label: item.reason})),
    ...(group.capacity_reservations ?? []).map((item) => ({...item, tab: "Extra Flight" as const})),
    ...(group.scheduled_rates ?? []).map((rate) => ({
      id: rate.effective_at,
      start: rate.effective_at,
      tab: "Arrival rate" as const,
      label: rate.arrivals_per_hour + " arrivals/h",
    })),
  ];
  return items.sort((a, b) => Date.parse(a.start) - Date.parse(b.start));
}

export function removal(group: AMANRunwayGroup, item: ScheduleItem, reason: string): AMANCommandIntent | null {
  const runway_group_id = group.id;
  if (item.tab === "GAP") return {type: "aman.remove_gap", runway_group_id, gap_id: item.id};
  if (!reason.trim()) return null;
  if (item.tab === "Closure") return {type: "aman.remove_runway_closure", runway_group_id, closure_id: item.id, reason: reason.trim()};
  if (item.tab === "Extra Flight")
    return {type: "aman.remove_capacity_reservation", runway_group_id, reservation_id: item.id, reason: reason.trim()};
  return null;
}

function utc(value: string) {
  const ms = Date.parse(value + "Z");
  return Number.isFinite(ms) ? new Date(ms).toISOString() : null;
}

export type Proposal = {
  intent: AMANCommandIntent;
  start: number;
  end?: number;
  // Only an explicit interval can identify exact overlaps. AMAN resolves the next
  // grid opportunity for after-aircraft commands, accounting for rates and GAPs.
  after?: string;
  estimate?: boolean;
};

export function protection(flight: AMANFlight) {
  // Older publishers expose stable and frozen slots, but not manual order.
  return (
    flight.slot_protection_reason ??
    (flight.freeze_reason !== "none" ? flight.freeze_reason : flight.lifecycle_state === "stable" ? "stable" : "none")
  );
}

export function previewInterval(proposal: Proposal, group: AMANRunwayGroup) {
  let {start, end} = proposal;
  let merged = false;
  // Published GAPs are already disjoint and non-touching. Include adjacent
  // blocks so the preview also shows any aircraft placed inside by exception.
  if (proposal.intent.type === "aman.create_gap" && end !== undefined) {
    for (const gap of group.gaps ?? []) {
      const from = Date.parse(gap.start);
      const until = Date.parse(gap.end);
      if (until < start || from > end) continue;
      start = Math.min(start, from);
      end = Math.max(end, until);
      merged = true;
    }
  }
  return {start, end, merged};
}

export function propose(d: RunwayDraft, group: AMANRunwayGroup, anchor?: AMANFlight): Proposal | string {
  const runway_group_id = group.id;
  const start = utc(d.start);
  const end = utc(d.end);
  const reason = d.reason.trim();
  const slot = anchor?.slot;
  const anchorTime = Date.parse(slot?.time ?? "");
  if (d.tab === "Arrival rate") {
    if (!start) return "Enter an effective time.";
    if (!Number.isSafeInteger(+d.rate) || +d.rate < 1) return "Enter a positive whole arrival rate.";
    const at = Date.parse(start);
    // Superseded points are absent from the controller's schedule.
    const activeAt = group.rate_effective_at ? Date.parse(group.rate_effective_at) : undefined;
    if (activeAt !== undefined && at < activeAt) return "Choose a time at or after the current rate took effect.";
    // Repeating a rate point is a no-op with no new revision to acknowledge it.
    const active = activeAt === at && group.active_rate_per_hour === +d.rate;
    const scheduled = group.scheduled_rates?.some((rate) => Date.parse(rate.effective_at) === at && rate.arrivals_per_hour === +d.rate);
    if (active || scheduled) return "This arrival rate is already scheduled at that time.";
    return {start: at, intent: {type: "aman.set_rate", runway_group_id, arrivals_per_hour: +d.rate, effective_at: start}};
  }
  if (d.tab === "Extra Flight") {
    if (!anchor || !slot) return "Select an aircraft with a current runway slot.";
    return {
      start: anchorTime,
      after: anchor.callsign,
      intent: {
        type: "aman.create_capacity_reservation",
        runway_group_id,
        after_callsign: anchor.callsign,
        ...(d.label.trim() ? {label: d.label.trim()} : {}),
        reason,
      },
    };
  }
  if (d.tab === "Closure") {
    const until = d.indefinite ? undefined : end;
    if (until === null) return "Enter an end time or select no end time.";
    const common = {type: "aman.create_runway_closure" as const, runway_group_id, reason, ...(until ? {end: until} : {})};
    if (d.mode === "After aircraft") {
      if (!anchor || !slot) return "Select an aircraft with a current runway slot.";
      if (until && Date.parse(until) <= anchorTime) return "The closure must end after the selected aircraft.";
      return {
        start: anchorTime,
        after: anchor.callsign,
        end: until ? Date.parse(until) : undefined,
        intent: {...common, after_callsign: anchor.callsign},
      };
    }
    if (!start || (until && until <= start)) return "Enter a valid closure interval.";
    return {start: Date.parse(start), end: until ? Date.parse(until) : undefined, intent: {...common, start}};
  }
  if (d.mode === "Aircraft") {
    if (!anchor || !slot) return "Select an aircraft with a current runway slot.";
    if (!Number.isSafeInteger(+d.minutes) || +d.minutes < 1) return "Enter a valid whole number of minutes.";
    const gap = quickGapIntent(anchor, runway_group_id, d.placement, +d.minutes);
    if (gap?.type !== "aman.create_gap" || !gap.end) return "Invalid GAP interval.";
    return {start: Date.parse(gap.start), end: Date.parse(gap.end), intent: {...gap, label: reason || gap.label}};
  }
  if (!start) return "Enter a start time.";
  const common = {type: "aman.create_gap" as const, runway_group_id, start, label: reason};
  if (d.mode === "Slot count") {
    if (!Number.isSafeInteger(+d.count) || +d.count < 1) return "Enter a positive whole slot count.";
    const rate = group.active_rate_per_hour;
    const estimate = rate ? Date.parse(start) + (+d.count * 3600000) / rate : undefined;
    if (estimate && !Number.isFinite(new Date(estimate).valueOf())) return "Slot count is too large.";
    return {start: Date.parse(start), end: estimate, estimate: true, intent: {...common, slot_count: +d.count}};
  }
  if (!end || end <= start) return "End time must be after start time.";
  return {start: Date.parse(start), end: Date.parse(end), intent: {...common, end}};
}
