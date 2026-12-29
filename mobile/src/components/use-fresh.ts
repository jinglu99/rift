import { type Held, hold, isUnseen } from '@shared/seen';
import type { DeviceTask } from '@shared/state';
import { useCallback, useState } from 'react';

import { useTaskStore } from '@/rift/tasks';

// useFresh tells which tasks have news for the user, among them the one that shows beside the list until they leave it.
// A list that is out of sight meanwhile has nothing to hold still for.
export function useFresh(beside: string | undefined) {
  const { me, seen, state } = useTaskStore();
  const [was, setHeld] = useState<Held>({ key: '', fresh: false });
  const task = beside === undefined ? undefined : state.tasks[beside];
  const held = hold(was, task?.key ?? '', !!task && isUnseen(task, me, seen));
  if (held !== was) setHeld(held);
  return useCallback(
    (t: DeviceTask) =>
      (held.fresh && held.key === t.key) || isUnseen(t, me, seen),
    [held, me, seen],
  );
}
