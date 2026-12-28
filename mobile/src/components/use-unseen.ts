import type { Block, DeviceTask } from '@shared/state';
import type { Event } from '@shared/types';
import type { Thing } from '@shared/board';
import { asksNew, firstUnseen, seenUntil, unseenIndex } from '@shared/unseen';
import { useCallback, useEffect, useRef, useState } from 'react';

import { useTaskStore } from '@/rift/tasks';

// How long after the user is back on a page that stayed open what they missed may still be coming in.
const CATCH_UP = 5000;

// Visit is one time the page is on screen: what the user knew when it began, and how far leading them on from there is.
type Visit = {
  n: number;
  on: boolean;
  until: number;
  began: number;
  state: 'new' | 'looking' | 'over';
};

// useUnseen finds the block the user has not seen first, each time the page comes on screen: when it is opened, and when
// they come back to it from another page or another app.
export function useUnseen(p: {
  task: DeviceTask | undefined;
  // The page is on screen (useSeeing).
  looking: boolean;
  // The newest of the conversation is loaded.
  ready: boolean;
  complete: boolean;
  events: Event[];
  items: Block[];
  // They were led elsewhere when they opened it.
  led: boolean;
  // They are further up.
  away: boolean;
  loadEarlier(): void;
}) {
  const { task, looking } = p;
  const { me, seen } = useTaskStore();
  const [target, setTarget] = useState<{ key: string; n: number }>();
  const visit = useRef<Visit>({
    n: 0,
    on: false,
    until: 0,
    began: 0,
    state: 'over',
  });
  // Before useSeeing marks it all as seen.
  if (visit.current.on !== looking) {
    const until = looking && task ? seenUntil(task, me, seen) : undefined;
    visit.current =
      until === undefined
        ? { ...visit.current, on: false, state: 'over' }
        : {
            n: visit.current.n + 1,
            on: true,
            until,
            began: Date.now(),
            state: 'new',
          };
  }
  useEffect(() => {
    const v = visit.current;
    if (!task || v.state === 'over' || !p.ready) return;
    const again = v.n > 1;
    // Where they were led, or stopped reading, goes before it.
    if (again ? p.away && v.state === 'new' : p.led)
      return void (v.state = 'over');
    const first = firstUnseen(p.events, v.until, p.complete, task.created_at);
    if (!first) {
      if (!again || Date.now() - v.began > CATCH_UP) v.state = 'over';
      return;
    }
    if (first.more) {
      v.state = 'looking';
      return p.loadEarlier();
    }
    v.state = 'over';
    const block = p.items[unseenIndex(p.items, first.seq)];
    if (block) setTarget({ key: block.key, n: v.n });
  });
  // drop is for when they go somewhere by themselves.
  const drop = useCallback(() => {
    visit.current.state = 'over';
  }, []);
  const clear = useCallback(() => {
    drop();
    setTarget(undefined);
  }, [drop]);
  // waits is whether one of asks is new to them in this visit.
  const waits = useCallback((asks: Thing[]) => {
    const { until, began, state } = visit.current;
    return state === 'over' && asksNew(asks, until, began);
  }, []);
  return {
    target,
    waits,
    searching: visit.current.state === 'looking',
    drop,
    clear,
  };
}
