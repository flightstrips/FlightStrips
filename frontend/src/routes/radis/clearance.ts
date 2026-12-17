import type {FrontendStrip} from "@/api/models";

// ICAO item 15 speed/level groups (N0450F350, K0800S1200, M082F390, N0120VFR)
// and the plain route keywords that are not points to fly to.
const SPEED_LEVEL = /^(?:[NK]\d{4}|M\d{3})(?:[FA]\d{3}|[SM]\d{4}|VFR)?$/;
const KEYWORDS = new Set(["DCT", "SID", "STAR", "IFR", "VFR", "OAT", "GAT", "IFPSTOP", "IFPSTART"]);

/** The first point of the filed route, skipping speed/level groups and keywords. */
export function firstRouteWaypoint(route: string, origin = ""): string {
  for (const raw of route.toUpperCase().split(/\s+/)) {
    const token = raw.split("/")[0];
    if (!token || token === origin || KEYWORDS.has(token) || SPEED_LEVEL.test(token)) continue;
    return token;
  }
  return "";
}

/**
 * What the paper SID/POINT box shows: nothing until the clearance is marked
 * CLD, then the SID, or the first filed waypoint when no SID is filed. The
 * point CLD recorded on the strip, where one is, takes its place.
 */
export function clearedSidOrPoint(strip: Pick<FrontendStrip, "sid" | "route" | "origin">, cleared: boolean): string {
  if (!cleared) return "";
  return strip.sid || firstRouteWaypoint(strip.route ?? "", strip.origin);
}
