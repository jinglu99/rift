import {
  defaultView,
  type Grouping,
  type ListView,
  type Sorting,
} from '../../shared/sessionlist';
import type { MenuEntry } from './Menu';

// How this client groups and sorts the sidebar, and which groups are folded; other clients keep their own.
export const VIEW_KEY = 'rift.sidebar.view';
export const FOLDED_KEY = 'rift.sidebar.folded';

type Store = Pick<Storage, 'getItem' | 'setItem'>;

const groupings: Record<Grouping, string> = {
  project: '按项目',
  device: '按设备',
  none: '不分组',
};
const sortings: Record<Sorting, string> = {
  activity: '最近活动',
  created: '创建时间',
  name: '名称',
};

export const viewLabel = (v: ListView) =>
  `${groupings[v.group]} · ${sortings[v.sort]}`;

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

export function loadView(s: Store): ListView {
  const v = (readJSON(s, VIEW_KEY) ?? {}) as Partial<ListView>;
  return {
    group: v.group && v.group in groupings ? v.group : defaultView.group,
    sort: v.sort && v.sort in sortings ? v.sort : defaultView.sort,
  };
}

export function saveView(s: Store, v: ListView): ListView {
  writeJSON(s, VIEW_KEY, v);
  return v;
}

export function loadFolded(s: Store): Set<string> {
  const v = readJSON(s, FOLDED_KEY);
  return new Set(
    Array.isArray(v) ? v.filter((k): k is string => typeof k === 'string') : [],
  );
}

export function toggleFolded(
  s: Store,
  current: ReadonlySet<string>,
  key: string,
): Set<string> {
  const next = toggled(current, key);
  writeJSON(s, FOLDED_KEY, [...next]);
  return next;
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
