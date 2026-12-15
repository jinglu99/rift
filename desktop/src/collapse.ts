// Which sidebar groups are folded, kept in localStorage so they stay folded after a restart.
export const COLLAPSED_KEY = 'rift.sidebar.collapsed';

type Store = Pick<Storage, 'getItem' | 'setItem'>;

export function loadCollapsed(s: Store): Set<string> {
  try {
    const v: unknown = JSON.parse(s.getItem(COLLAPSED_KEY) ?? '[]');
    if (!Array.isArray(v)) return new Set();
    return new Set(v.filter((k): k is string => typeof k === 'string'));
  } catch {
    return new Set();
  }
}

export function toggleCollapsed(
  s: Store,
  current: ReadonlySet<string>,
  key: string,
): Set<string> {
  const next = new Set(current);
  if (!next.delete(key)) next.add(key);
  try {
    s.setItem(COLLAPSED_KEY, JSON.stringify([...next]));
  } catch {
    // Folding still works for this session when storage is full or unavailable.
  }
  return next;
}
