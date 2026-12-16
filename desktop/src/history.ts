import { useEffect, useReducer, useState } from 'react';
import { HistoryLoader, type HistoryStatus } from '../../shared/history';
import type { DeviceTask } from '../../shared/state';

export type TaskHistory = HistoryStatus & { retry: () => void };

// useHistory loads the shown task's history when it is not in memory yet (decision 0095).
export function useHistory(
  task: DeviceTask | undefined,
  loaded: boolean,
): TaskHistory {
  const [, changed] = useReducer((n: number) => n + 1, 0);
  const [loader] = useState(
    () => new HistoryLoader((d, id) => window.rift.loadHistory(d, id), changed),
  );
  const key = task?.key;
  const device = task?.device ?? '';
  const id = task?.id ?? '';
  useEffect(() => {
    if (key) loader.ensure({ key, device, id }, loaded);
  }, [loader, key, device, id, loaded]);
  const status = key ? loader.status(key) : { loading: false, error: '' };
  return {
    ...status,
    retry: () => {
      if (key) loader.retry({ key, device, id });
    },
  };
}
