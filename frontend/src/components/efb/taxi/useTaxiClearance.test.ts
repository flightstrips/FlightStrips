import { describe, expect, it } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import { useTaxiClearance } from './useTaxiClearance';

type Props = { runway: string | null; stand: string | null };

describe('useTaxiClearance', () => {
  const render = (initial: Props) => renderHook((props: Props) => useTaxiClearance({
    callsign: 'SAS123', mode: 'arrival', atcReleasePoint: null, runway: props.runway, stand: props.stand,
  }), { initialProps: initial });

  it('follows a new assignment after the pilot clears the landing runway or stand', () => {
    const hook = render({ runway: '22L', stand: 'A21' });
    act(() => { hook.result.current.setLandingRunway(''); hook.result.current.setArrivalStand('  '); });
    hook.rerender({ runway: '04L', stand: 'F98' });
    expect(hook.result.current.landingRunway).toBe('04L');
    expect(hook.result.current.arrivalStand).toBe('F98');
  });

  it('keeps a runway or stand the pilot typed', () => {
    const hook = render({ runway: '22L', stand: 'A21' });
    act(() => { hook.result.current.setLandingRunway('04l'); hook.result.current.setArrivalStand('b5'); });
    hook.rerender({ runway: '12', stand: 'F98' });
    expect(hook.result.current.landingRunway).toBe('04L');
    expect(hook.result.current.arrivalStand).toBe('B5');
  });
});
