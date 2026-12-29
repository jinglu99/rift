import { bossy } from '@shared/bosses';
import type { DeviceTask } from '@shared/state';
import type { Event } from '@shared/types';
import { asOf } from '@shared/unseen';
import { useEffect, useRef, useState } from 'react';
import { AppState } from 'react-native';

import { usePanes } from '@/layout/panes';
import { useTaskStore } from '@/rift/tasks';

// useSeeing marks the task as looked at when it comes to its end with its page on screen, and when the user leaves it,
// with all of events there. read tells how far they got, when that is not to the end. It answers whether the page is on
// screen.
export function useSeeing(
  task: DeviceTask | undefined,
  events: Event[] | undefined,
  read: { current: () => number | undefined },
): boolean {
  const { see, seen } = useTaskStore();
  const [active, setActive] = useState(AppState.currentState !== 'background');
  useEffect(() => {
    const sub = AppState.addEventListener('change', (s) =>
      setActive(s === 'active'),
    );
    return () => sub.remove();
  }, []);
  // Its page stays below others that are opened on top.
  const { task: shown } = usePanes();
  const looking = !!task && !!seen && active && shown === task.key;
  const latest = useRef(task);
  latest.current = task && asOf(task, events);
  // While it runs there is a change with every step, and none of them is its end.
  const end =
    task && task.status !== 'running' && task.status !== 'waiting'
      ? task.updated_at
      : '';
  useEffect(() => {
    if (looking && end && latest.current) see(latest.current, read.current());
  }, [looking, see, end, read]);
  // How far they got with a boss is told while they read on, for its number to go down with it (decision 0235).
  const counts = !!task && bossy(task);
  useEffect(() => {
    if (!looking || !counts) return;
    let last = read.current();
    const timer = setInterval(() => {
      const to = read.current();
      if (!latest.current || to === last) return;
      last = to;
      see(latest.current, to);
    }, 1000);
    return () => clearInterval(timer);
  }, [looking, counts, see, read]);
  useEffect(() => {
    if (!looking) return;
    return () => {
      if (latest.current) see(latest.current, read.current());
    };
  }, [looking, see, read]);
  return looking;
}
