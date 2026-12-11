import { isTextPilot, textTaxiActions } from "@/lib/text-pilot";
import { useWebSocketStore, useApronOnline, useTwrOnline, useIsTwr, useMyPosition, useStrip } from "@/store/store-hooks";
import { APRON_TAXI_POINTS, COORDINATION_APRON_TAXI_POINTS } from "@/config/ekch";
import { MAP_BTN_BASE, MapDialogShell, MapEraseControls } from "./MapDialogShell";
import { Bay } from "@/api/models";
import { getAircraftMapRestrictions, isRestrictedMapPoint } from "./aircraftMapRestrictions";

interface ApronTaxiMapDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onStripMoved?: () => void;
  callsign: string;
  noMove?: boolean;
  coordinationMode?: boolean;
}

// Sizes expressed as % of image container (1859×903 reference) so they scale with the dialog.
const BTN_STYLE: React.CSSProperties = {
  ...MAP_BTN_BASE,
  width: "4.03%",      // 75px at 1859px wide
  height: "4.98cqh",   // 45px at 903px tall
  fontSize: "2.44cqh", // 22px at 903px tall
};

// Hold short points that correspond to the final hold (TWY DEP-LWR / TAXI_LWR).
const LWR_HOLD_POINTS = new Set(["B", "D", "F", "A", "K3", "K2", "K1", "V2", "V1"]);

export function ApronTaxiMapDialog({
  open,
  onOpenChange,
  onStripMoved,
  callsign,
  noMove = false,
  coordinationMode = false,
}: ApronTaxiMapDialogProps) {
  const openTextPilotMenu = useWebSocketStore(s => s.openTextPilotMenu);
  const setReleasePoint = useWebSocketStore((s) => s.setReleasePoint);
  const acknowledgeUnexpectedChange = useWebSocketStore((s) => s.acknowledgeUnexpectedChange);
  const move = useWebSocketStore((s) => s.move);
  const displayedLayout = useWebSocketStore((s) => s.displayedLayout);
  const apronOnline = useApronOnline();
  const twrOnline = useTwrOnline();
  const isTwr = useIsTwr();
  const strip = useStrip(callsign);
  const airport = useWebSocketStore(s => s.airport);
  const myPosition = useMyPosition();
  const isNotOwner = !!myPosition && !!strip?.owner && strip.owner !== myPosition;
  const restrictions = getAircraftMapRestrictions(strip?.aircraft_type, strip?.aircraft_category, "apron-taxi");
  const isPointDisabled = (label: string) => isRestrictedMapPoint(label, restrictions);
  const disabledMessage = "Aircraft type not approved for this Taxiway";

  const shouldAcknowledgeReleasePoint =
    strip?.unexpected_change_fields?.includes("release_point") && !!myPosition && strip.owner === myPosition;

  const handleSelect = (label: string) => {
    if (isPointDisabled(label)) return;
    const preserveLowerBay = strip?.bay === Bay.TaxiLwr;
    if (!isNotOwner && isTextPilot(strip)) {
      const splitOps = apronOnline || twrOnline;
      const soloTwr = isTwr && !apronOnline;
      const targetBay = noMove ? undefined : (preserveLowerBay || soloTwr || (splitOps && LWR_HOLD_POINTS.has(label))) ? Bay.TaxiLwr : Bay.Taxi;
      openTextPilotMenu({ callsign, variant: strip?.destination === airport && strip?.origin !== airport ? "apron-in" : "apron-out", point: label, actions: textTaxiActions(callsign, label, targetBay, shouldAcknowledgeReleasePoint), onSubmitted: () => { onOpenChange(false); if (targetBay) onStripMoved?.(); } });
      return;
    }
    setReleasePoint(callsign, label);

    if (!isNotOwner && !noMove) {
      // AUTO-LOCAL routing:
      // - Solo TWR (no separate apron): all points → TWY DEP-LWR so TWR can see them.
      // - Apron scopes or split ops: final hold points → TWY DEP-LWR, others → TWY DEP-UPR.
      const splitOps = displayedLayout === "AAAD" || displayedLayout === "AD" || apronOnline || twrOnline;
      const soloTwr = isTwr && !apronOnline;
      const targetBay = (preserveLowerBay || soloTwr || (splitOps && LWR_HOLD_POINTS.has(label)))
        ? Bay.TaxiLwr
        : Bay.Taxi;
      move(callsign, targetBay);
      onStripMoved?.();
    }

    if (shouldAcknowledgeReleasePoint) {
      acknowledgeUnexpectedChange(callsign, "release_point");
    }

    onOpenChange(false);
  };

  const handleErase = () => {
    // Erase only clears the stored route; it intentionally leaves the strip in its current bay.
    setReleasePoint(callsign, "");

    if (shouldAcknowledgeReleasePoint) {
      acknowledgeUnexpectedChange(callsign, "release_point");
    }

    onOpenChange(false);
  };

  return (
    <MapDialogShell
      open={open}
      onOpenChange={onOpenChange}
      title="Select Taxi Route"
      imageSrc="/apron_taxi.webp"
      imageAlt="Apron taxi map"
      imgWidth={1859}
      imgHeight={903}
        points={coordinationMode ? COORDINATION_APRON_TAXI_POINTS : APRON_TAXI_POINTS}
        btnStyle={BTN_STYLE}
        onSelect={handleSelect}
        isPointDisabled={isPointDisabled}
        disabledPointMessage={disabledMessage}
        selectedPoint={strip?.release_point}
      >
      {/* Controls panel — bottom-left */}
      <div
        style={{
          position: "absolute",
          bottom: "30%",
          left: "10%",
          zIndex: 20,
          display: "flex",
          flexDirection: "column",
          width: "fit-content",
          gap: "0.44cqh",
        }}
      >
        <MapEraseControls onOk={handleSelect} onErase={handleErase} onClose={() => onOpenChange(false)} btnStyle={BTN_STYLE}
          canSelect={label => !isPointDisabled(label)} disabledMessage={disabledMessage} />
      </div>
    </MapDialogShell>
  );
}
