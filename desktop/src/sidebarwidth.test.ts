import { describe, expect, it } from 'vitest';
import {
  dragged,
  loadSidebar,
  saveSidebar,
  SIDEBAR,
  sidebarWidth,
} from './sidebarwidth';

const open = { width: 300, folded: false };

describe('sidebarWidth', () => {
  it.each([
    ['as set', open, 1280, 300],
    ['folded', { ...open, folded: true }, 1280, 0],
    ['narrower in a small window', { ...open, width: 420 }, 800, 380],
    ['never below its minimum', { ...open, width: 420 }, 500, SIDEBAR.min],
  ])('%s', (_, s, win, want) => {
    expect(sidebarWidth(s, win)).toBe(want);
  });
});

describe('dragged', () => {
  it.each([
    [350.4, { width: 350, folded: false }],
    [150, { width: SIDEBAR.min, folded: false }],
    [900, { width: SIDEBAR.max, folded: false }],
    [139, { width: 300, folded: true }],
    [-5, { width: 300, folded: true }],
  ])('to %d', (x, want) => {
    expect(dragged(open, x)).toEqual(want);
  });

  it('unfolds again when pulled back in the same drag', () => {
    expect(dragged({ width: 300, folded: true }, 220)).toEqual({
      width: 220,
      folded: false,
    });
  });
});

describe('the saved sidebar', () => {
  it('comes back as it was, and as usual for anything else', () => {
    let kept: string | null = null;
    const s = {
      getItem: () => kept,
      setItem: (_: string, v: string) => void (kept = v),
    };
    expect(loadSidebar(s)).toEqual({ width: SIDEBAR.usual, folded: false });
    saveSidebar(s, { width: 333, folded: true });
    expect(loadSidebar(s)).toEqual({ width: 333, folded: true });
    for (const bad of ['{', 'null', '{"width":9999,"folded":"yes"}']) {
      kept = bad;
      expect(loadSidebar(s)).toEqual({ width: SIDEBAR.usual, folded: false });
    }
  });
});
