import AsyncStorage from '@react-native-async-storage/async-storage';
import { asSeen, isUnseen, type Seen, see as mark } from '@shared/seen';
import type { DeviceTask } from '@shared/state';
import { useCallback, useEffect, useRef, useState } from 'react';

const KEY = 'rift.seen';
// The answer to a renaming comes before the change itself does.
const OWN = 60_000;

const parse = (raw: string | null): unknown => {
  try {
    return JSON.parse(raw ?? 'null');
  } catch {
    return null;
  }
};

export type SeenStore = {
  // undefined until it is read; nothing is unseen before.
  seen: Seen | undefined;
  // The task is before the user now, who read up to to when that is not all of it.
  see(t: DeviceTask, to?: number): void;
  // These need no looking at.
  dismiss(tasks: DeviceTask[]): void;
  // The user is about to change it from outside of it, which is no news to them.
  changing(t: DeviceTask): void;
};

// useSeen keeps on this phone which tasks the user has looked at. user is undefined until known, '' for nobody.
export function useSeen(user: string | undefined): SeenStore {
  const [seen, setSeen] = useState<Seen>();
  const current = useRef<Seen>(undefined);
  useEffect(() => {
    if (user === undefined) return;
    current.current = undefined;
    setSeen(undefined);
    if (!user) return void AsyncStorage.removeItem(KEY).catch(() => {});
    let live = true;
    const use = (raw: string | null) => {
      if (!live) return;
      current.current = asSeen(parse(raw), user, Date.now());
      setSeen(current.current);
      // From here on it is known what is new.
      AsyncStorage.setItem(KEY, JSON.stringify(current.current)).catch(
        () => {},
      );
    };
    AsyncStorage.getItem(KEY).then(use, () => use(null));
    return () => {
      live = false;
    };
  }, [user]);
  const change = useCallback((to: (s: Seen) => Seen) => {
    if (!current.current) return;
    current.current = to(current.current);
    setSeen(current.current);
    AsyncStorage.setItem(KEY, JSON.stringify(current.current)).catch(() => {});
  }, []);
  const see = useCallback(
    (t: DeviceTask, to?: number) =>
      change((s) => mark(s, [t], Date.now(), { to })),
    [change],
  );
  const dismiss = useCallback(
    (tasks: DeviceTask[]) =>
      change((s) => mark(s, tasks, Date.now(), { opened: false })),
    [change],
  );
  const changing = useCallback(
    (t: DeviceTask) =>
      change((s) =>
        isUnseen(t, s.user, s)
          ? s
          : mark(s, [t], Date.now(), { opened: false, own: OWN }),
      ),
    [change],
  );
  return { seen, see, dismiss, changing };
}
