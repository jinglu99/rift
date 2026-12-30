import { doingNow } from '@shared/board';
import type { Boss } from '@shared/bosses';
import type { About } from '@shared/bosspanel';
import { type BossWork, bossWork } from '@shared/bosswork';
import { pendingRequests } from '@shared/state';
import { useMemo } from 'react';

import { useTaskStore } from './tasks';
import { useNow } from './use-now';

export type Work = {
  work: BossWork;
  // What it takes to say how each of it stands.
  facts: About;
  // The devices that are away, by name: what is on them may not be here.
  away: string[];
};

// useWork is what a boss gave away, by the rules all clients share (decision 0228); nothing without one.
export function useWork(boss: Boss | undefined): Work | undefined {
  const {
    boards,
    deviceName,
    deviceOnline: online,
    ended,
    order,
    state,
  } = useTaskStore();
  const now = useNow();
  return useMemo(
    () =>
      boss && {
        work: bossWork(boss, boards, online, ended),
        facts: {
          boss,
          online,
          deviceName,
          doing: (id) => doingNow(boards, id),
          asks: (t) => pendingRequests(state.events[t.key] ?? [])[0],
          now,
        },
        away: order.filter((d) => !online(d)).map(deviceName),
      },
    [boss, boards, online, ended, deviceName, state.events, now, order],
  );
}
