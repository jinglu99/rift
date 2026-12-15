import AsyncStorage from '@react-native-async-storage/async-storage';
import { useCallback, useEffect, useRef, useState } from 'react';

// Which task list groups are folded, kept so they stay folded after the app restarts.
export const COLLAPSED_KEY = 'rift.tasklist.collapsed';

export type KeyStore = {
  getItem(key: string): Promise<string | null>;
  setItem(key: string, value: string): Promise<void>;
};

function decode(raw: string | null): Set<string> {
  try {
    const v: unknown = JSON.parse(raw ?? '[]');
    if (!Array.isArray(v)) return new Set();
    return new Set(v.filter((k): k is string => typeof k === 'string'));
  } catch {
    return new Set();
  }
}

// Storage failures never block folding: a failed read starts unfolded, a failed write only
// forgets the change at the next launch.
export function useCollapsed(store: KeyStore = AsyncStorage) {
  const [folded, setFolded] = useState<ReadonlySet<string>>(() => new Set());
  const current = useRef(folded);
  current.current = folded;
  // Once the user folds something, the saved state that arrives later is out of date.
  const touched = useRef(false);
  useEffect(() => {
    let live = true;
    store.getItem(COLLAPSED_KEY).then(
      (raw) => {
        if (live && !touched.current) setFolded(decode(raw));
      },
      () => {},
    );
    return () => {
      live = false;
    };
  }, [store]);
  const toggle = useCallback(
    (key: string) => {
      touched.current = true;
      const next = new Set(current.current);
      if (!next.delete(key)) next.add(key);
      current.current = next;
      setFolded(next);
      store.setItem(COLLAPSED_KEY, JSON.stringify([...next])).catch(() => {});
    },
    [store],
  );
  return { folded, toggle };
}
