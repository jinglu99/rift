import { HIDDEN_KEY, loadHidden, setHidden } from '@shared/hidden';
import { loadMuted, MUTED_KEY, setMuted } from '@shared/notify';
import { useSyncExternalStore } from 'react';

import { local } from './local';

type Marked = ReadonlySet<string>;

// Projects marked on this phone, by placeKey.
function marks(
  key: string,
  load: (s: typeof local) => Set<string>,
  put: (s: typeof local, now: Marked, key: string, on: boolean) => Set<string>,
) {
  const listeners = new Set<() => void>();
  let from: string | null = null;
  let now: Marked = new Set();
  const get = () => {
    const kept = local.getItem(key);
    if (kept !== from) {
      from = kept;
      now = load(local);
    }
    return now;
  };
  const subscribe = (l: () => void) => {
    listeners.add(l);
    return () => {
      listeners.delete(l);
    };
  };
  return {
    get,
    // Not just "use", which the compiler does not take for a hook.
    useAll: () => useSyncExternalStore(subscribe, get),
    set: (keys: string[], on: boolean) => {
      for (const k of keys) put(local, get(), k, on);
      for (const l of listeners) l();
    },
  };
}

// Not shown in the task list.
export const hiddenProjects = marks(HIDDEN_KEY, loadHidden, setHidden);
// Their tasks send no notifications.
export const mutedProjects = marks(MUTED_KEY, loadMuted, setMuted);
