import { describe, expect, it } from 'vitest';
import type { FrontendController } from '@/api/models.ts';
import { hasCtwrOnline, hasLowerPositionOnline, hasSeqPlnOnline, hasStartupBay } from './store-hooks.ts';

const controller = (
  callsign: string,
  position: string,
  ownedSectors: string[],
  observer = false,
): FrontendController => ({
  callsign,
  position,
  identifier: '',
  section: '',
  owned_sectors: ownedSectors,
  observer,
});

describe('hasLowerPositionOnline', () => {
  const ownCallsign = 'EKCH_A_TWR';
  const ownPosition = '118.100';

  it('ignores cross-coupled lower-sector coverage from the same controller', () => {
    expect(hasLowerPositionOnline([
      controller(ownCallsign, '121.900', ['DEL']),
    ], ownPosition, ownCallsign)).toBe(false);
  });

  it('ignores observer positions with lower-sector coverage', () => {
    expect(hasLowerPositionOnline([
      controller('EKCH_OBS', '121.900', ['DEL']),
      controller('FR_OBS', '121.600', ['AA']),
      controller('EKCH_OBS_APP', '121.700', ['AD'], true),
    ], ownPosition, ownCallsign)).toBe(false);
  });

  it('ignores an observer using the CTWR frequency', () => {
    expect(hasCtwrOnline([
      controller('EKCH_OBS_APP', '118.580', [], true),
    ], ownPosition, ownCallsign)).toBe(false);
  });

  it('detects a distinct operational controller on the CTWR frequency', () => {
    expect(hasCtwrOnline([
      controller('EKCH_C_TWR', '118.580', []),
    ], ownPosition, ownCallsign)).toBe(true);
  });

  it('detects a distinct operational controller on a lower position', () => {
    expect(hasLowerPositionOnline([
      controller('EKCH_CL_DEL', '121.900', ['DEL']),
    ], ownPosition, ownCallsign)).toBe(true);
  });
});

describe('hasSeqPlnOnline', () => {
  const apron = '121.730';
  const apronCallsign = 'EKCH_AD_GND';

  it('detects another controller on 121.905', () => {
    expect(hasSeqPlnOnline([controller('EKCH_SP_GND', '121.905', [])], apron, apronCallsign)).toBe(true);
  });

  it('detects another controller on 119.905', () => {
    expect(hasSeqPlnOnline([controller('EKCH_CL_DEL', '119.905', [])], apron, apronCallsign)).toBe(true);
  });

  it('ignores other frequencies, observers and the own position', () => {
    expect(hasSeqPlnOnline([
      controller('EKCH_AA_GND', '121.630', []),
      controller('EKCH_OBS', '119.905', [], true),
      controller(apronCallsign, apron, []),
    ], apron, apronCallsign)).toBe(false);
  });

  it('does not count the own frequency when apron works from 121.905', () => {
    expect(hasSeqPlnOnline([controller('EKCH_SP_GND', '121.905', [])], '121.905', 'EKCH_SP_GND')).toBe(false);
  });
});

describe('hasStartupBay', () => {
  it.each(['CLX', 'SEQPLN', 'AAAD', 'AD', 'GEGW', 'TWRGND'])('%s has a STARTUP bay', (layout) => {
    expect(hasStartupBay(layout, layout)).toBe(true);
  });

  it.each(['AA', 'TWTE', 'EST', 'AMAN', ''])('"%s" has no STARTUP bay', (layout) => {
    expect(hasStartupBay(layout, layout)).toBe(false);
  });

  it('follows the configured layout, not the scope being viewed', () => {
    expect(hasStartupBay('AA', 'AAAD')).toBe(false);
    expect(hasStartupBay('AD', 'AA')).toBe(true);
  });

  it('falls back to the chosen scope when no layout is configured', () => {
    expect(hasStartupBay('', 'AAAD')).toBe(true);
  });
});
