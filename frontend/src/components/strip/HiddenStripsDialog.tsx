import { StripListPopup } from "@/components/StripListPopup.tsx";
import { arrivalSortModes } from "@/lib/stripSortModes";
import { useLocalHiddenStrips, useLocallyHiddenArrivals } from "@/store/localHiddenStrips";
import { useMyPosition } from "@/store/store-hooks";

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/** HIDDEN list: every locally hidden arrival. Picking one brings it back into its bay. */
export function HiddenStripsDialog({ open, onOpenChange }: Props) {
  const hiddenArrivals = useLocallyHiddenArrivals();
  const myPosition = useMyPosition();
  const unhide = useLocalHiddenStrips((state) => state.unhide);

  if (!open) return null;

  return (
    <StripListPopup
      title="HIDDEN"
      rowHalfStripVariant="LOCKED-ARR"
      strips={hiddenArrivals}
      sortModes={arrivalSortModes}
      // Unhiding is local only: an active validation must not block it, and it must not change the selection.
      localOnlyRowAction
      onRowClick={(strip) => {
        unhide([strip.callsign]);
        onOpenChange(false);
      }}
      onDismiss={() => onOpenChange(false)}
      myPosition={myPosition}
    />
  );
}
