import {
  asRecentHours,
  asView,
  type Grouping,
  groupings,
  type ListView,
  type Sorting,
  sortings,
} from '../../shared/sessionlist';
import { asSidePage, type SidePage } from '../../shared/sidepages';
import type { MenuEntry } from './Menu';

// How this client groups and sorts the sidebar, and which groups are folded; other clients keep their own.
export const VIEW_KEY = 'rift.sidebar.view';
export const FOLDED_KEY = 'rift.sidebar.folded';
export const RECENT_KEY = 'rift.sidebar.recent_hours';
export const PAGE_KEY = 'rift.sidebar.page';

type Store = Pick<Storage, 'getItem' | 'setItem'>;

function readJSON(s: Store, key: string): unknown {
  try {
    return JSON.parse(s.getItem(key) ?? 'null');
  } catch {
    return null;
  }
}

function writeJSON(s: Store, key: string, v: unknown) {
  try {
    s.setItem(key, JSON.stringify(v));
  } catch {
    // It still applies for this session when storage is full or unavailable.
  }
}

export const loadView = (s: Store) => asView(readJSON(s, VIEW_KEY));

export function saveView(s: Store, v: ListView): ListView {
  writeJSON(s, VIEW_KEY, v);
  return v;
}

export const loadPage = (s: Store) => asSidePage(readJSON(s, PAGE_KEY));

export function savePage(s: Store, page: SidePage): SidePage {
  writeJSON(s, PAGE_KEY, page);
  return page;
}

export const loadRecentHours = (s: Store) =>
  asRecentHours(readJSON(s, RECENT_KEY));

export function saveRecentHours(s: Store, hours: number): number {
  writeJSON(s, RECENT_KEY, hours);
  return hours;
}

export function loadFolded(s: Store): Set<string> {
  const v = readJSON(s, FOLDED_KEY);
  return new Set(
    Array.isArray(v) ? v.filter((k): k is string => typeof k === 'string') : [],
  );
}

export function saveFolded(s: Store, folded: Set<string>): Set<string> {
  writeJSON(s, FOLDED_KEY, [...folded]);
  return folded;
}

export function toggled(
  current: ReadonlySet<string>,
  key: string,
): Set<string> {
  const next = new Set(current);
  if (!next.delete(key)) next.add(key);
  return next;
}

// viewMenu offers every grouping and order, with the current ones marked.
export function viewMenu(
  v: ListView,
  onPick: (v: ListView) => void,
): MenuEntry[] {
  return [
    { heading: '分组' },
    ...Object.entries(groupings).map(([group, label]) => ({
      label,
      checked: v.group === group,
      onPick: () => onPick({ ...v, group: group as Grouping }),
    })),
    { heading: '排序' },
    ...Object.entries(sortings).map(([sort, label]) => ({
      label,
      checked: v.sort === sort,
      onPick: () => onPick({ ...v, sort: sort as Sorting }),
    })),
  ];
}
