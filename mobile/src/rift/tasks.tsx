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
  send(device: string, taskId: string, text: string): Promise<string | null>;
  interrupt(device: string, taskId: string): Promise<string | null>;
};

// Only has to tell retries of one message apart from other messages, so it need not be secret.
function msgId(): string {
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

async function attempt(fn: () => Promise<unknown>): Promise<string | null> {
  try {
    await fn();
    return null;
  } catch (e) {
    return e instanceof Error ? e.message : String(e);
  }
}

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
    ) =>
      client
        ? attempt(() => client.respond(device, taskId, requestId, { decision }))
        : '还没有连上 Rift',
    [client],
  );
  const send = useCallback(
    async (device: string, taskId: string, text: string) =>
      client
        ? attempt(() =>
            client.send(device, taskId, { text, client_msg_id: msgId() }),
          )
        : '还没有连上 Rift',
    [client],
  );
  const interrupt = useCallback(
    async (device: string, taskId: string) =>
      client
        ? attempt(() => client.interrupt(device, taskId))
        : '还没有连上 Rift',
    [client],
  );
  const store = useMemo(
    () => ({ devices, devicesError: error, state, decide, send, interrupt }),
    [devices, error, state, decide, send, interrupt],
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
