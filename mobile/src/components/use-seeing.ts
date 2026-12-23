import type { DeviceTask } from '@shared/state';
import { useEffect, useRef, useState } from 'react';
import { AppState } from 'react-native';

import { usePanes } from '@/layout/panes';
import { useTaskStore } from '@/rift/tasks';

// useSeeing marks the task as looked at when it comes to its end with its page on screen, and when the user leaves it.
export function useSeeing(task: DeviceTask | undefined) {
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
  latest.current = task;
  // While it runs there is a change with every step, and none of them is its end.
  const end =
    task && task.status !== 'running' && task.status !== 'waiting'
      ? task.updated_at
      : '';
  useEffect(() => {
    if (looking && end && latest.current) see(latest.current);
  }, [looking, see, end]);
  useEffect(() => {
    if (!looking) return;
    return () => {
      if (latest.current) see(latest.current);
    };
  }, [looking, see]);
}
