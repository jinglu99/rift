import { type BulkOutcome, runBulk } from '@shared/bulkrun';
import { routes } from '@shared/routes';
import type { BulkPlan, BulkVerb } from '@shared/sessiontable';
import type { DeviceTask } from '@shared/state';
import type { DeleteTaskResponse } from '@shared/types';
import { useSyncExternalStore } from 'react';

import { useUser } from './session';
import { useAsk } from './use-ask';

type Run = {
  // Whose it is: the next to log in has nothing to do with it.
  user: string;
  running: { verb: BulkVerb; finished: number; total: number } | null;
  // What came of the last one, until the next or until it is put away.
  last: BulkOutcome | null;
};

const none: Run = { user: '', running: null, last: null };
let now = none;
const listeners = new Set<() => void>();
const set = (next: Run) => {
  now = next;
  for (const l of listeners) l();
};
const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => {
    listeners.delete(l);
  };
};

// useBulk does one thing to many tasks; it goes on when the page that asked for it is left.
export function useBulk() {
  const ask = useAsk();
  const user = useUser() ?? '';
  const all = useSyncExternalStore(subscribe, () => now);
  const { running, last } = all.user === user ? all : none;
  const start = async (
    verb: BulkVerb,
    plan: BulkPlan,
    worktree: (t: DeviceTask) => boolean = () => false,
  ): Promise<BulkOutcome> => {
    const total = plan.take.length;
    set({ user, running: { verb, finished: 0, total }, last: null });
    const o = await runBulk(
      {
        setArchived: (device, id, archived) =>
          ask(routes.setArchived(device, id, archived)),
        deleteTask: (device, id, opt) =>
          ask<DeleteTaskResponse>(routes.deleteTask(device, id, opt)),
      },
      verb,
      plan,
      worktree,
      (finished) =>
        set({ user, running: { verb, finished, total }, last: null }),
    );
    set({ user, running: null, last: o });
    return o;
  };
  return {
    running,
    last,
    start,
    putAway: () => set({ user, running: null, last: null }),
  };
}
export function resetBulk() {
  now = none;
}
