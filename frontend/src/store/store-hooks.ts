import { useContext } from 'react';
import { useStore } from 'zustand';
import { useShallow } from 'zustand/react/shallow';
import type { FrontendController } from '@/api/models.ts';
import { type WebSocketState } from './store.ts';
import { WebSocketStoreContext } from './store-context.ts';
export { useUserRating } from './user-rating-context.ts';

const DELIVERY_SECTORS = ['DEL'];
const APRON_SECTORS = ['AA', 'AD'];
const TOWER_SECTORS = ['TE', 'TW', 'GW'];

const normalizeOwnedSector = (sector: string) => {
  if (sector === 'GWA' || sector === 'GWD') {
    return 'GW';
  }

  return sector;
};

const ownsAnySector = (controller: FrontendController | undefined, sectors: string[]) => {
  if (!controller) {
    return false;
  }

  const ownedSectors = new Set((controller.owned_sectors ?? []).map(normalizeOwnedSector));
  return sectors.some((sector) => ownedSectors.has(sector));
};

const controllerOwnsDeliverySector = (controller: FrontendController | undefined) =>
  ownsAnySector(controller, DELIVERY_SECTORS); 

const controllerOwnsApronSector = (controller: FrontendController | undefined) =>
  ownsAnySector(controller, APRON_SECTORS);

export const controllerOwnsTowerSectors = (controller: FrontendController | undefined) =>
  ownsAnySector(controller, TOWER_SECTORS);

const controllerHasEkchCallsignPrefix = (controller: FrontendController | undefined) =>
  controller?.callsign.toUpperCase().startsWith('EKCH_') ?? false;

const isObserverCallsign = (callsign: string) =>
  callsign.trim().toUpperCase().endsWith('_OBS');

const isOtherOperationalController = (
  controller: FrontendController,
  ownPosition: string,
  ownCallsign: string,
) =>
  controller.position !== ownPosition &&
  controller.callsign.toUpperCase() !== ownCallsign.toUpperCase() &&
  controller.observer !== true &&
  !isObserverCallsign(controller.callsign);

export const hasLowerPositionOnline = (
  controllers: FrontendController[],
  ownPosition: string,
  ownCallsign: string,
) =>
  controllers.some(
    (controller) =>
      isOtherOperationalController(controller, ownPosition, ownCallsign) &&
      (controllerOwnsDeliverySector(controller) || controllerOwnsApronSector(controller))
  );

export const hasCtwrOnline = (
  controllers: FrontendController[],
  ownPosition: string,
  ownCallsign: string,
) =>
  controllers.some(
    (controller) =>
      isOtherOperationalController(controller, ownPosition, ownCallsign) &&
      controller.position === '118.580' &&
      controllerHasEkchCallsignPrefix(controller)
  );

export const useWebSocketStore = <T,>(selector: (state: WebSocketState) => T): T => {
  const store = useContext(WebSocketStoreContext);

  if (!store) {
    throw new Error('useWebSocketStore must be used within a WebSocketStoreProvider');
  }

  return useStore(store, selector);
};

export const useControllers = () => useWebSocketStore((state) => state.controllers);

export const useTransferableControllers = () =>
  useWebSocketStore(
    useShallow((state) =>
      state.controllers.filter(
        (c) =>
          c.position !== state.position &&
          (controllerOwnsDeliverySector(c) || controllerOwnsApronSector(c) || controllerOwnsTowerSectors(c))
      )
    )
  );
export const useStrips = () => useWebSocketStore((state) => state.strips);
export const useTacticalStrips = () => useWebSocketStore((state) => state.tacticalStrips);
export const usePosition = () => useWebSocketStore((state) => state.position);
export const useAirport = () => useWebSocketStore((state) => state.airport);
export const useCallsign = () => useWebSocketStore((state) => state.callsign);
export const useLocalIp = () => useWebSocketStore((state) => state.localIp);
export const useRunwaySetup = () => useWebSocketStore((state) => state.runwaySetup);
export const useStrip = (callsign: string) => useWebSocketStore((state) => state.strips.find(strip => strip.callsign === callsign));
export const useSelectedCallsign = () => useWebSocketStore((state) => state.selectedCallsign);
export const useSelectStrip = () => useWebSocketStore((state) => state.selectStrip);
export const useTagRequestArmed = () => useWebSocketStore((state) => state.tagRequestArmed);
export const useSetTagRequestArmed = () => useWebSocketStore((state) => state.setTagRequestArmed);
export const useMarkArmed = () => useWebSocketStore((state) => state.markArmed);
export const useSetMarkArmed = () => useWebSocketStore((state) => state.setMarkArmed);
export const useMessages = () => useWebSocketStore((state) => state.messages);
/** @deprecated use useMessages */
export const useActiveMessages = () => useWebSocketStore((state) => state.messages);
export const useMyPosition = () => useWebSocketStore((state) => state.position);
export const useStripTransfers = () => useWebSocketStore((state) => state.stripTransfers);
export const useMetar = () => useWebSocketStore((state) => state.metar);
export const useArrAtisCode = () => useWebSocketStore((state) => state.arrAtisCode);
export const useDepAtisCode = () => useWebSocketStore((state) => state.depAtisCode);
/** @deprecated use useDepAtisCode or useArrAtisCode */
export const useAtisCode = () => useWebSocketStore((state) => state.depAtisCode);

export const useAvailableSids = () => useWebSocketStore((state) => state.availableSids);
export const useInitialCflByRunway = () => useWebSocketStore((state) => state.initialCflByRunway);
export const useTransitionAltitude = () => useWebSocketStore((state) => state.transitionAltitude);

export const useLowerPositionOnline = () =>
  useWebSocketStore((state) =>
    hasLowerPositionOnline(state.controllers, state.position, state.callsign)
  );

export const useDelOnline = () =>
  useWebSocketStore((state) =>
    state.controllers.some(
      (c) => isOtherOperationalController(c, state.position, state.callsign) && controllerOwnsDeliverySector(c)
    )
  );

export const useApronOnline = () =>
  useWebSocketStore((state) =>
    state.controllers.some(
      (c) => isOtherOperationalController(c, state.position, state.callsign) && controllerOwnsApronSector(c)
    )
  );

export const useCtwrOnline = () =>
  useWebSocketStore((state) =>
    hasCtwrOnline(state.controllers, state.position, state.callsign)
  );

export const useTwrOnline = () =>
  useWebSocketStore((state) =>
    state.controllers.some(
      (c) => isOtherOperationalController(c, state.position, state.callsign) && controllerOwnsTowerSectors(c)
    )
  );

export const useIsTwr = () =>
  useWebSocketStore((state) =>
    controllerOwnsTowerSectors(state.controllers.find((c) => c.position === state.position))
  );

// SEQ PLN is worked from 121.905 or 119.905.
const SEQ_PLN_FREQUENCIES = ['121.905', '119.905'];

const normalizeFrequency = (frequency: string) => {
  const value = Number(frequency);
  return Number.isFinite(value) ? value.toFixed(3) : frequency.trim();
};

export const hasSeqPlnOnline = (
  controllers: FrontendController[],
  ownPosition: string,
  ownCallsign: string,
) =>
  controllers.some(
    (c) =>
      isOtherOperationalController(c, ownPosition, ownCallsign) &&
      normalizeFrequency(ownPosition) !== normalizeFrequency(c.position) &&
      SEQ_PLN_FREQUENCIES.includes(normalizeFrequency(c.position))
  );

/** True when another controller is online on a SEQ PLN frequency (121.905 or 119.905). */
export const useSeqPlnOnline = () =>
  useWebSocketStore((state) => hasSeqPlnOnline(state.controllers, state.position, state.callsign));

// Layouts with a STARTUP bay. APRON ARR and TE + TW have none (TE + TW only offers a popup).
const STARTUP_BAY_LAYOUTS = new Set(["CLX", "SEQPLN", "AAAD", "AD", "GEGW", "TWRGND"]);

export const hasStartupBay = (configuredLayout: string, displayedLayout: string) =>
  STARTUP_BAY_LAYOUTS.has(configuredLayout || displayedLayout);

/**
 * True when the own position has a STARTUP bay to keep a cleared strip in. Uses the layout
 * configured for the position, so browsing another scope does not change who owns a clearance.
 */
export const useHasStartupBay = () =>
  useWebSocketStore((state) => hasStartupBay(state.layout, state.displayedLayout));

export const useIsClrDel = () =>
  useWebSocketStore((state) =>
    state.controllers.find((c) => c.position === state.position)?.section === "DEL"
  );

export const useLayoutChooserOpen = () => useWebSocketStore((state) => state.layoutChooserOpen);
export const useSetLayoutChooserOpen = () => useWebSocketStore((state) => state.setLayoutChooserOpen);
export const useContextMenu = () => useWebSocketStore((state) => state.contextMenu);
export const useOpenStripContextMenu = () => useWebSocketStore((state) => state.openStripContextMenu);
export const useCloseStripContextMenu = () => useWebSocketStore((state) => state.closeStripContextMenu);
export const useValidationDialogCallsign = () => useWebSocketStore((state) => state.validationDialogCallsign);
export const useOpenValidationDialog = () => useWebSocketStore((state) => state.openValidationDialog);
export const useCloseValidationDialog = () => useWebSocketStore((state) => state.closeValidationDialog);

export const useStandAssignments = () => useWebSocketStore((state) => state.standAssignments);
export const useStandBlocks = () => useWebSocketStore((state) => state.standBlocks);
export const useSatEnabled = () => useWebSocketStore((state) => state.satEnabled);
export const useOccupyStand = () => useWebSocketStore((state) => state.occupyStand);
export const useVacateStand = () => useWebSocketStore((state) => state.vacateStand);
export const useRequestManualStand = () => useWebSocketStore((state) => state.requestManualStand);
