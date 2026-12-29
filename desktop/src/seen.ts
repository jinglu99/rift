import { useCallback, useEffect, useRef, useState } from 'react';
import { bossy } from '../../shared/bosses';
import {
  asSeen,
  type Held,
  hold,
  isUnseen,
  type Seen,
  see as mark,
} from '../../shared/seen';
import type { DeviceTask } from '../../shared/state';
import type { Event } from '../../shared/types';
import { asOf } from '../../shared/unseen';

type Store = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>;

const KEY = 'rift.seen';
// The answer to a renaming comes before the change itself does.
const OWN = 60_000;

function read(s: Store): unknown {
  try {
    return JSON.parse(s.getItem(KEY) ?? 'null');
  } catch {
    return null;
  }
}

function write(s: Store, seen: Seen): Seen {
  try {
    s.setItem(KEY, JSON.stringify(seen));
  } catch {
    // It still works for this run when storage is full or unavailable.
  }
  return seen;
}

// openSeen is what the user has looked at on this computer (decision 0149), kept from here on; '' is nobody.
export function openSeen(s: Store, user: string, now: number) {
  if (user) return write(s, asSeen(read(s), user, now));
  try {
    s.removeItem(KEY);
  } catch {
    // Nothing was stored then.
  }
  return undefined;
}

// changeSeen changes it on top of what another window stored since.
export function changeSeen(
  s: Store,
  seen: Seen,
  now: number,
  to: (s: Seen) => Seen,
): Seen {
  const stored = read(s) as Partial<Seen> | null;
  return write(
    s,
    to(stored?.user === seen.user ? asSeen(stored, seen.user, now) : seen),
  );
}

export type SeenStore = {
  // undefined until it is known whose it is; nothing is unseen before.
  seen: Seen | undefined;
  // The task is before the user now, who read up to to when that is not all of it.
  see: (t: DeviceTask, to?: number) => void;
  // These need no looking at.
  dismiss: (tasks: DeviceTask[]) => void;
  // The user is about to change it from outside of it, which is no news to them.
  changing: (t: DeviceTask) => void;
};

// useSeen keeps which tasks the user has looked at. user is undefined until known, '' for nobody.
export function useSeen(user: string | undefined): SeenStore {
  const [seen, setSeen] = useState<Seen>();
  const current = useRef<Seen>(undefined);
  useEffect(() => {
    if (user === undefined) return;
    const open = () => {
      current.current = openSeen(window.localStorage, user, Date.now());
      setSeen(current.current);
    };
    open();
    if (!user) return;
    const changed = (e: StorageEvent) => {
      if (e.key !== KEY || !e.newValue) return;
      current.current = asSeen(read(window.localStorage), user, Date.now());
      setSeen(current.current);
    };
    window.addEventListener('storage', changed);
    return () => window.removeEventListener('storage', changed);
  }, [user]);
  const change = useCallback((to: (s: Seen) => Seen) => {
    if (!current.current) return;
    current.current = changeSeen(
      window.localStorage,
      current.current,
      Date.now(),
      to,
    );
    setSeen(current.current);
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

// useFresh tells which tasks have news for the user, among them the one before them until they leave it.
export function useFresh(
  task: DeviceTask | undefined,
  me: string,
  seen?: Seen,
): (t: DeviceTask) => boolean {
  const [was, setHeld] = useState<Held>({ key: '', fresh: false });
  const held = hold(was, task?.key ?? '', !!task && isUnseen(task, me, seen));
  if (held !== was) setHeld(held);
  return useCallback(
    (t) => (held.fresh && held.key === t.key) || isUnseen(t, me, seen),
    [held, me, seen],
  );
}

function useFocused(): boolean {
  const [focused, setFocused] = useState(() => document.hasFocus());
  useEffect(() => {
    const check = () => setFocused(document.hasFocus());
    check();
    window.addEventListener('focus', check);
    window.addEventListener('blur', check);
    return () => {
      window.removeEventListener('focus', check);
      window.removeEventListener('blur', check);
    };
  }, []);
  return focused;
}

// useSeeing marks the task on screen as looked at when it comes to its end there, and when the user leaves it, with
// all of events there. read tells how far they got, by the task's key.
export function useSeeing(
  task: DeviceTask | undefined,
  store: SeenStore,
  events?: Event[],
  read?: ReadonlyMap<string, number>,
) {
  const { seen, see } = store;
  const focused = useFocused();
  const looking = task && seen && focused ? task.key : '';
  // Set with the commit, so that while the cleanup below runs it is still the task the user leaves.
  const latest = useRef(task);
  useEffect(() => {
    latest.current = task && asOf(task, events);
  });
  // While it runs there is a change with every step, and none of them is its end.
  const end =
    task && task.status !== 'running' && task.status !== 'waiting'
      ? task.updated_at
      : '';
  useEffect(() => {
    const t = latest.current;
    if (looking && end && t) see(t, read?.get(t.key));
  }, [looking, see, end, read]);
  // How far they got with a boss is told while they read on, for its number to go down with it (decision 0235).
  const counts = !!task && bossy(task);
  useEffect(() => {
    if (!looking || !counts || !read) return;
    let last = read.get(looking);
    const timer = setInterval(() => {
      const [t, to] = [latest.current, read.get(looking)];
      if (!t || to === last) return;
      last = to;
      see(t, to);
    }, 1_000);
    return () => clearInterval(timer);
  }, [looking, counts, see, read]);
  useEffect(() => {
    if (!looking) return;
    return () => {
      const t = latest.current;
      if (t) see(t, read?.get(t.key));
    };
  }, [looking, see, read]);
}
