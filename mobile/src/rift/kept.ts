import { useCallback, useLayoutEffect, useState } from 'react';

// Android can take the screens down and build them again in the same process (another display density, Back and
// reopening), so what the user has not sent yet lives outside of them. Never written to disk.
const kept = new Map<string, unknown>();
// Who shows what is under a key, so that a change from one place shows in all.
const shown = new Map<string, Set<(value: unknown) => void>>();

// useKept is state that outlives the screen it is on, by key.
export function useKept<T>(
  key: string,
  initial: () => T,
): [T, (to: T | ((old: T) => T)) => void] {
  const read = (): T => (kept.has(key) ? (kept.get(key) as T) : initial());
  const [held, hold] = useState(() => ({ key, value: read() }));
  let now = held;
  if (held.key !== key) {
    now = { key, value: read() };
    hold(now);
  }
  const { value: first } = now;
  // Kept even when the screen has gone by the time it is called, as when a message was sent and then left.
  const set = useCallback(
    (to: T | ((old: T) => T)) => {
      const old = kept.has(key) ? (kept.get(key) as T) : first;
      const value = typeof to === 'function' ? (to as (old: T) => T)(old) : to;
      kept.set(key, value);
      hold({ key, value });
      for (const tell of shown.get(key) ?? []) tell(value);
    },
    [key, first],
  );
  useLayoutEffect(() => {
    const tell = (value: unknown) => hold({ key, value: value as T });
    const all = shown.get(key) ?? new Set();
    shown.set(key, all.add(tell));
    return () => {
      all.delete(tell);
    };
  }, [key]);
  return [now.value, set];
}

export const peekKept = <T>(key: string) => kept.get(key) as T | undefined;
export const keep = (key: string, value: unknown) => void kept.set(key, value);
export const drop = (key: string) => void kept.delete(key);

let whose: string | undefined;

// keepFor says whose it all is, '' for nobody: the next account must not find what the last one wrote.
export function keepFor(user: string) {
  if (whose !== undefined && whose !== user) kept.clear();
  whose = user;
}

export function forgetKept() {
  kept.clear();
  whose = undefined;
}
