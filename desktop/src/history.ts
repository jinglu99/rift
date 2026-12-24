import { useEffect, useReducer, useRef, useState } from 'react';
import { HistoryLoader, type HistoryStatus } from '../../shared/history';
import type { DeviceTask } from '../../shared/state';

export type TaskHistory = HistoryStatus & { retry: () => void };

// useHistories loads the history of the tasks given that are not in memory yet (decision 0095), and tells how that goes.
export function useHistories(
  tasks: DeviceTask[],
  loaded: (key: string) => boolean,
): (key: string | undefined) => TaskHistory {
  const [, changed] = useReducer((n: number) => n + 1, 0);
  const [loader] = useState(
    () => new HistoryLoader((d, id) => window.rift.loadHistory(d, id), changed),
  );
  const now = useRef({ tasks, loaded });
  now.current = { tasks, loaded };
  // Not with every render: a load can be over a moment before its history counts as loaded, and would start again.
  const wanted = JSON.stringify(tasks.map((t) => [t.key, loaded(t.key)]));
  useEffect(() => {
    for (const { key, device, id } of now.current.tasks)
      loader.ensure({ key, device, id }, now.current.loaded(key));
  }, [loader, wanted]);
  return (key) => ({
    ...(key ? loader.status(key) : { loading: false, error: '' }),
    retry: () => {
      const t = tasks.find((x) => x.key === key);
      if (t) loader.retry({ key: t.key, device: t.device, id: t.id });
    },
  });
}

export function useHistory(
  task: DeviceTask | undefined,
  loaded: boolean,
): TaskHistory {
  return useHistories(task ? [task] : [], () => loaded)(task?.key);
}
