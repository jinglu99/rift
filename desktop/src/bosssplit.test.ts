import { describe, expect, it } from 'vitest';
import { loadSplit, saveSplit, SPLIT_KEY } from './bosssplit';

const store = (v?: string) => {
  const m = new Map<string, string>();
  if (v !== undefined) m.set(SPLIT_KEY, v);
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, x: string) => void m.set(k, x),
    removeItem: (k: string) => void m.delete(k),
  };
};
const denied = () => {
  throw new Error('denied');
};

describe('where the user put the line', () => {
  it.each([
    ['nothing kept', undefined, null],
    ['a share', '0.42', 0.42],
    ['garbage', 'high', null],
    ['empty', '', null],
    ['none of it', '0', null],
    ['all of it', '1', null],
    ['less than nothing', '-0.3', null],
    ['no number', 'NaN', null],
  ])('reads %s', (_, kept, want) => {
    expect(loadSplit(store(kept))).toBe(want);
  });

  it('is there again, until it divides itself again', () => {
    const s = store();
    saveSplit(s, 0.318);
    expect(loadSplit(s)).toBe(0.318);
    saveSplit(s, null);
    expect(s.getItem(SPLIT_KEY)).toBeNull();
    expect(loadSplit(s)).toBeNull();
  });

  it('survives storage that throws', () => {
    expect(loadSplit({ getItem: denied })).toBeNull();
    for (const at of [0.5, null])
      expect(() =>
        saveSplit({ setItem: denied, removeItem: denied }, at),
      ).not.toThrow();
  });
});
