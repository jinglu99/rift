import AsyncStorage from '@react-native-async-storage/async-storage';
import { useCallback, useEffect, useRef, useState } from 'react';

export type KeyStore = {
  getItem(key: string): Promise<string | null>;
  setItem(key: string, value: string): Promise<void>;
};

function parse(raw: string | null): unknown {
  try {
    return JSON.parse(raw ?? 'null');
  } catch {
    return null;
  }
}

// asKeys takes a stored list of keys, such as the groups that are folded.
export const asKeys = (stored: unknown): string[] =>
  Array.isArray(stored)
    ? stored.filter((k): k is string => typeof k === 'string')
    : [];

// useStored is state that is still there after the app restarts. Storage failures never block it: a failed read starts
// over, a failed write only forgets the change at the next launch.
export function useStored<T>(
  key: string,
  as: (stored: unknown) => T,
  store: KeyStore = AsyncStorage,
): [T, (change: (old: T) => T) => void] {
  const [value, setValue] = useState(() => as(null));
  const current = useRef(value);
  // Once the user changes something, the stored state that arrives later is out of date.
  const touched = useRef(false);
  useEffect(() => {
    let live = true;
    store.getItem(key).then(
      (raw) => {
        if (!live || touched.current) return;
        current.current = as(parse(raw));
        setValue(current.current);
      },
      () => {},
    );
    return () => {
      live = false;
    };
  }, [store, key, as]);
  const change = useCallback(
    (to: (old: T) => T) => {
      touched.current = true;
      current.current = to(current.current);
      setValue(current.current);
      store.setItem(key, JSON.stringify(current.current)).catch(() => {});
    },
    [store, key],
  );
  return [value, change];
}
