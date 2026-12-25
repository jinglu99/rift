import { describe, expect, it } from 'vitest';
import { fitting } from './fitchips';

const row = (over: Partial<Parameters<typeof fitting>[0]> = {}) =>
  fitting({
    room: 200,
    gap: 4,
    all: 40,
    more: 28,
    widths: [40, 40, 40, 40],
    picked: -1,
    ...over,
  });

describe('fitting', () => {
  it('shows every device when they fit exactly, without keeping room for "…"', () => {
    expect(row({ room: 216 })).toEqual([0, 1, 2, 3]);
  });

  it('keeps room for "…" once one does not fit', () => {
    expect(row({ room: 215 })).toEqual([0, 1, 2]);
    expect(row({ room: 203 })).toEqual([0, 1]);
  });

  it('does not skip a wide one to show a narrow one after it', () => {
    expect(row({ widths: [40, 90, 40, 40] })).toEqual([0]);
  });

  it('keeps the picked one in the row, in its own place', () => {
    expect(row({ room: 203, picked: 3 })).toEqual([0, 3]);
    expect(row({ room: 215, picked: 1 })).toEqual([0, 1, 2]);
  });

  it('shows the picked one even when nothing else fits', () => {
    expect(row({ room: 80, picked: 2 })).toEqual([2]);
    expect(row({ room: 80 })).toEqual([]);
  });
});
