import type { State } from '@shared/state';
import type { Decision, Device } from '@shared/types';
import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useMemo,
} from 'react';

import { useRiftClient } from './context';
import { useDevices } from './use-devices';
import { useTasks } from './use-tasks';

export type TaskStore = {
  devices: Device[] | null;
  devicesError: string | null;
  state: State;
  // Resolves with an error message to show, or null when the answer was accepted.
  decide(
    device: string,
    taskId: string,
    requestId: string,
    decision: Decision,
  ): Promise<string | null>;
};

const TasksContext = createContext<TaskStore | null>(null);

// One device list and one event stream per device, shared by the task list and task detail screens.
export function TasksProvider({ children }: { children: ReactNode }) {
  const client = useRiftClient();
  const { devices, error } = useDevices(client);
  const state = useTasks(client, devices);
  const decide = useCallback(
    async (
      device: string,
      taskId: string,
      requestId: string,
      decision: Decision,
    ) => {
      if (!client) return '还没有连上 Rift';
      try {
        await client.respond(device, taskId, requestId, { decision });
        return null;
      } catch (e) {
        return e instanceof Error ? e.message : String(e);
      }
    },
    [client],
  );
  const store = useMemo(
    () => ({ devices, devicesError: error, state, decide }),
    [devices, error, state, decide],
  );
  return (
    <TasksContext.Provider value={store}>{children}</TasksContext.Provider>
  );
}

export function useTaskStore(): TaskStore {
  const s = useContext(TasksContext);
  if (!s) throw new Error('useTaskStore needs a TasksProvider');
  return s;
}
