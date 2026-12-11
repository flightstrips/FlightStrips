import {useRef} from "react";
import type {FrontendStrip} from "@/api/models";
import type {StripFieldEdit, StripRevision} from "@/api/strip-board";
import {SidRnavDialog} from "@/components/strip/SidRnavDialog";
import {buildRnavUpdate, effectiveRnavCapability} from "@/lib/rnav";
import {useWebSocketStore} from "@/store/store-hooks";

// The EKCH SID / RNAV picker. It lists only the SIDs EuroScope offers for the
// strip's runway, and NON RNAV edits the flight plan's equipment and PBN remarks
// as on EKCH. RADIS writes carry the strip revision, so everything chosen goes
// out as one edit when the picker closes.
export function RADISSidRnavDialog({strip, revision, close}: {strip: FrontendStrip; revision?: StripRevision; close: () => void}) {
  const readOnly = useWebSocketStore(s => s.readOnly);
  const sids = useWebSocketStore(s => s.availableSids);
  const update = useWebSocketStore(s => s.updateBoardStrip);
  const pending = useRef<StripFieldEdit>({});
  const finish = (open: boolean) => {
    if (open) return;
    if (!readOnly && Object.keys(pending.current).length) update(strip.callsign, pending.current, revision);
    pending.current = {};
    close();
  };
  return <SidRnavDialog
    open
    onOpenChange={finish}
    sid={strip.sid}
    sids={sids.filter(sid => sid.runway === strip.runway).map(sid => sid.name)}
    capabilities={effectiveRnavCapability(strip.aircraft_type ?? "", strip.remarks ?? "")}
    rnavFault={false}
    onSelectSid={sid => Object.assign(pending.current, {sid, heading: 0})}
    onSelectRnav={capability => {
      const {aircraft_type, remarks} = buildRnavUpdate(strip.aircraft_type ?? "", strip.remarks ?? "", capability);
      Object.assign(pending.current, {aircraft_type, remarks});
    }}
    onErase={() => Object.assign(pending.current, {sid: ""})}
    closeLabel="OK"
  />;
}
