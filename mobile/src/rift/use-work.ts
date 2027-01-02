import { doingNow } from '@shared/board';
import { apart, type Boss, within } from '@shared/bosses';
import type { About } from '@shared/bosspanel';
import { type BossWork, bossWork } from '@shared/bosswork';
import { pendingRequests } from '@shared/state';
import {
  boardsApart,
  type HereWork,
  inWorks,
  standsApart,
} from '@shared/workview';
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

// useWork is what a boss gave away, by the rules all clients share (decision 0228); nothing without one. Listed leaves out
// what is done in works, which stand by themselves; with a work there is only what is done in that (decision 0296).
export function useWork(
  all: Boss | undefined,
  of?: 'listed' | HereWork,
): Work | undefined {
  const {
    boards,
    deviceName,
    deviceOnline: online,
    ended,
    order,
    state,
    works,
  } = useTaskStore();
  const now = useNow();
  const boss = useMemo(
    () =>
      !all || !of
        ? all
        : of === 'listed'
          ? apart(all, standsApart(works.list, works.lost), online)
          : within(all, inWorks([of]), online),
    [all, of, works.list, works.lost, online],
  );
  return useMemo(
    () =>
      boss && {
        work: bossWork(
          boss,
          of === 'listed'
            ? boardsApart(boards, standsApart(works.list, works.lost))
            : boards,
          online,
          ended,
        ),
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
    [
      boss,
      of,
      boards,
      works.list,
      works.lost,
      online,
      ended,
      deviceName,
      state.events,
      now,
      order,
    ],
  );
}
