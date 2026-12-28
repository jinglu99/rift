import { describe, expect, it } from 'vitest';
import {
  clampWidth,
  DEFAULT_WIDTH,
  loadWidth,
  MIN_WIDTH,
  overWidth,
  roomBeside,
  tightHead,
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

describe('roomBeside', () => {
  const room = (window: number, over = {}) =>
    roomBeside({ window, sidebar: 264, panel: 360, chat: 720, ...over });
  it('is wide only where the conversation keeps its whole width', () => {
    expect(room(1408)).toBe('wide');
    expect(room(1407)).toBe('some');
    expect(room(1200, { sidebar: 0 })).toBe('wide');
    expect(room(1408, { chat: 960 })).toBe('some');
    // One that fills the window always gives way.
    expect(room(3000, { chat: Infinity })).toBe('some');
  });
  it('is none where both would be too narrow', () => {
    expect(room(964)).toBe('some');
    expect(room(963)).toBe('none');
  });
  it('leaves some of the conversation in sight under wide panels', () => {
    expect(overWidth(360, 900)).toBe(360);
    expect(overWidth(900, 700)).toBe(652);
    expect(overWidth(360, 390)).toBe(342);
  });
});

describe('tightHead', () => {
  it('goes by what is left for the head, not by the window', () => {
    // The smallest window of the app with the sidebar as it comes, and one of 800.
    expect(tightHead(720 - 264, true)).toBe(true);
    expect(tightHead(800 - 264, true)).toBe(false);
    // The last button takes less without words.
    expect(tightHead(720 - 264, false)).toBe(false);
    expect(tightHead(420, false)).toBe(true);
  });
});
