import type { SettingsAt } from '../../shared/settingsnav';

// Page is what the window shows: settings, else the board, else a conversation, or the new-task page when none is
// selected. What lies behind is kept with it, to be there when settings are closed.
export type Page = {
  selected: string | null;
  board: boolean;
  settings: SettingsAt | null;
};

// Visits are the pages the user has been at, in order, and which of them they are at.
export type Visits = { all: Page[]; at: number };

const LIMIT = 100;

const named = (p: Page) =>
  JSON.stringify(p.settings ?? (p.board ? 'board' : [p.selected]));

// An install or a login that was started from a page is not to start again when the user comes back to it.
const calm = (p: Page): Page =>
  p.settings && 'setup' in p.settings
    ? { ...p, settings: { cat: 'providers' } }
    : p;

export const begin = (p: Page): Visits => ({ all: [calm(p)], at: 0 });

// visit adds the page the user went to, unless they are there already.
export function visit(v: Visits, to: Page): Visits {
  const p = calm(to);
  if (named(p) === named(v.all[v.at])) return v;
  const all = [...v.all.slice(0, v.at + 1), p].slice(-LIMIT);
  return { all, at: all.length - 1 };
}

// pageKey is which way a key leads through the pages: ⌘[ back and ⌘] forward. Typing Chinese can turn the brackets into
// others.
export function pageKey(
  e: Pick<KeyboardEvent, 'key' | 'metaKey' | 'ctrlKey' | 'altKey' | 'shiftKey'>,
): -1 | 1 | null {
  if (!e.metaKey || e.ctrlKey || e.altKey || e.shiftKey) return null;
  if (['[', '【', '「'].includes(e.key)) return -1;
  if ([']', '】', '」'].includes(e.key)) return 1;
  return null;
}

// step is where going back (-1) or forward (1) leads: to the nearest other page that is still there.
export function step(
  v: Visits,
  by: -1 | 1,
  there: (p: Page) => boolean,
): number | null {
  const here = named(v.all[v.at]);
  for (let i = v.at + by; i >= 0 && i < v.all.length; i += by)
    if (there(v.all[i]) && named(v.all[i]) !== here) return i;
  return null;
}
