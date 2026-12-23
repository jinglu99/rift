import { describe, expect, it } from 'vitest';
import {
  clampWidth,
  DEFAULT_WIDTH,
  loadWidth,
  MIN_WIDTH,
  saveWidth,
  WIDTH_KEY,
} from './sidewidth';

const store = (v: string | null) => {
  const m = new Map<string, string>();
  if (v !== null) m.set(WIDTH_KEY, v);
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, x: string) => void m.set(k, x),
    m,
  };
};

describe('clampWidth', () => {
  it.each([
    ['inside the range', 500, 1280, 500],
    ['below the minimum', 100, 1280, MIN_WIDTH],
    // 1280 − 264 sidebar − 420 conversation = 596
    ['above what leaves the conversation 420px', 900, 1280, 596],
    ['a narrow window shrinks it', 500, 1100, 1100 - 264 - 420],
    ['never below the minimum, even in a tiny window', 500, 700, MIN_WIDTH],
    ['rounds fractional drags', 400.6, 1280, 401],
    ['not a number falls back to the default', Number.NaN, 1280, 360],
  ])('%s', (_, w, win, want) => {
    expect(clampWidth(w, win, 264)).toBe(want);
  });

  it('may be wider while the sidebar is folded', () => {
    expect(clampWidth(900, 1280, 0)).toBe(1280 - 420);
  });
});

describe('loadWidth', () => {
  it.each([
    ['nothing saved', null, DEFAULT_WIDTH],
    ['a saved width', '480', 480],
    ['garbage', 'wide', DEFAULT_WIDTH],
    ['empty', '', DEFAULT_WIDTH],
    ['out of range is kept for clampWidth', '9999', 9999],
    ['negative', '-5', DEFAULT_WIDTH],
  ])('%s', (_, saved, want) => {
    expect(loadWidth(store(saved))).toBe(want);
  });

  it('survives storage that throws', () => {
    expect(
      loadWidth({
        getItem: () => {
          throw new Error('denied');
        },
      }),
    ).toBe(DEFAULT_WIDTH);
  });
});

describe('saveWidth', () => {
  it('writes the width so loadWidth reads it back', () => {
    const s = store(null);
    saveWidth(s, 420);
    expect(s.m.get(WIDTH_KEY)).toBe('420');
    expect(loadWidth(s)).toBe(420);
  });

  it('ignores storage that throws', () => {
    expect(() =>
      saveWidth(
        {
          setItem: () => {
            throw new Error('full');
          },
        },
        420,
      ),
    ).not.toThrow();
  });
});
