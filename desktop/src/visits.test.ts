import { describe, expect, it } from 'vitest';
import type { SettingsAt } from '../../shared/settingsnav';
import { begin, type Page, pageKey, step, visit, type Visits } from './visits';

const page = (over: Partial<Page> = {}): Page => ({
  selected: null,
  board: false,
  settings: null,
  ...over,
});
const talk = (selected: string) => page({ selected });
const settings = (at: SettingsAt, selected: string | null = null) =>
  page({ settings: at, selected });
const all = () => true;
const through = (...pages: Page[]): Visits =>
  pages.slice(1).reduce(visit, begin(pages[0]));

describe('pageKey', () => {
  const key = (k: string, over = {}) =>
    pageKey({
      key: k,
      metaKey: true,
      ctrlKey: false,
      altKey: false,
      shiftKey: false,
      ...over,
    });

  it('leads back with ⌘[ and forward with ⌘], whatever brackets are typed', () => {
    expect(['[', '【', '「'].map((k) => key(k))).toEqual([-1, -1, -1]);
    expect([']', '】', '」'].map((k) => key(k))).toEqual([1, 1, 1]);
  });

  it('leaves the brackets themselves and other shortcuts alone', () => {
    expect(key('[', { metaKey: false })).toBeNull();
    expect(key('[', { shiftKey: true })).toBeNull();
    expect(key('[', { altKey: true })).toBeNull();
    expect(key(']', { ctrlKey: true })).toBeNull();
    expect(key('k')).toBeNull();
  });
});

describe('visits', () => {
  it('goes back and forward through conversations, the board and settings', () => {
    const v = through(
      page(),
      talk('a'),
      page({ selected: 'a', board: true }),
      settings({ cat: 'general' }, 'a'),
    );
    expect(step(v, 1, all)).toBeNull();
    expect(step(v, -1, all)).toBe(2);
    expect(step({ ...v, at: 1 }, -1, all)).toBe(0);
    expect(step({ ...v, at: 1 }, 1, all)).toBe(2);
    expect(step({ ...v, at: 0 }, -1, all)).toBeNull();
  });

  it('forgets what was ahead once another page is opened', () => {
    const v = visit({ ...through(talk('a'), talk('b')), at: 0 }, talk('c'));
    expect(v.all.map((p) => p.selected)).toEqual(['a', 'c']);
    expect(step(v, 1, all)).toBeNull();
  });

  it('counts the page that is open once, whatever is behind it', () => {
    const v = through(settings({ cat: 'general' }, 'a'));
    expect(visit(v, settings({ cat: 'general' }, 'b'))).toBe(v);
    expect(visit(v, settings({ cat: 'devices' }, 'a'))).not.toBe(v);
  });

  it('passes over what is gone, and does not come out at the page it left', () => {
    const v = through(talk('a'), talk('gone'), talk('a'));
    const there = (p: Page) => p.selected !== 'gone';
    expect(step(v, -1, there)).toBeNull();
    const w = visit(through(talk('b'), talk('a'), talk('gone')), talk('a'));
    expect(step(w, -1, there)).toBe(0);
  });

  it('does not start an install or a login again on the way back', () => {
    const setup = settings({
      cat: 'providers',
      setup: { device: '', agent: 'claude-code', need: 'install' },
    });
    const v = through(talk('a'), setup);
    expect(v.all[1].settings).toEqual({ cat: 'providers' });
    expect(visit(v, setup)).toBe(v);
  });

  it('keeps the last hundred', () => {
    let v = begin(page());
    for (let i = 0; i < 150; i++) v = visit(v, talk(`t${i}`));
    expect(v.all).toHaveLength(100);
    expect(v.all[v.at].selected).toBe('t149');
  });
});
