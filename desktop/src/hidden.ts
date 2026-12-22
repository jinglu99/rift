import { placeKey, type SameProject } from '../../shared/sameproject';

// Projects hidden from the sidebar, kept only on this desktop (not in riftd) so other clients still show them.
export const HIDDEN_KEY = 'rift.sidebar.hiddenProjects';

type Store = Pick<Storage, 'getItem' | 'setItem'>;

export const hiddenKey = placeKey;

export function loadHidden(s: Store): Set<string> {
  try {
    const v: unknown = JSON.parse(s.getItem(HIDDEN_KEY) ?? '[]');
    if (!Array.isArray(v)) return new Set();
    return new Set(v.filter((k): k is string => typeof k === 'string'));
  } catch {
    return new Set();
  }
}

export function setHidden(
  s: Store,
  current: ReadonlySet<string>,
  key: string,
  hidden: boolean,
): Set<string> {
  const next = new Set(current);
  if (hidden) next.add(key);
  else next.delete(key);
  try {
    s.setItem(HIDDEN_KEY, JSON.stringify([...next]));
  } catch {
    // Hiding still works for this session when storage is full or unavailable.
  }
  return next;
}

// wholeProject is every folder lists show together with this one. Hiding takes them all, and settings lists only some:
// not those of a device shared with the user, or no longer among a device's projects.
export const wholeProject = (
  same: Map<string, SameProject>,
  p: { device: string; path: string },
): { device: string; path: string }[] =>
  same.get(placeKey(p.device, p.path))?.places ?? [p];
