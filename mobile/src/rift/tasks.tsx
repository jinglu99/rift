import { HistoryLoader, type HistoryStatus } from '@shared/history';
import { resolvedText, taskKey, type State } from '@shared/state';
import type {
  Device,
  PermissionDecisionRequest,
  PermissionDecisionResponse,
  Project,
  SendMode,
} from '@shared/types';
import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
} from 'react';

import { type QueueOp, RiftError, type StepAction } from './client';
import { useRiftClient } from './context';
import { useDevices } from './use-devices';
import { useProjects } from './use-projects';
import { useResumeGrace } from './use-resume-grace';
import { useTasks } from './use-tasks';

// Each action resolves with an error message to show, or null when it was accepted.
type Done = Promise<string | null>;

export type TaskStore = {
  devices: Device[] | null;
  devicesError: string | null;
  state: State;
  // Devices whose event stream is reconnecting; their tasks may be behind.
  syncing: string[];
  // Projects per device; missing while unknown or when the device's riftd has none to offer.
  projects: Record<string, Project[] | undefined>;
  reloadProjects(device: string): void;
  // Loading of an opened task's history (decision 0095): openHistory starts it once if needed.
  history(device: string, taskId: string): HistoryStatus;
  openHistory(device: string, taskId: string): void;
  retryHistory(device: string, taskId: string): void;
  decide(
    device: string,
    taskId: string,
    requestId: string,
    req: PermissionDecisionRequest,
  ): Done;
  send(device: string, taskId: string, text: string, mode?: SendMode): Done;
  interrupt(device: string, taskId: string): Done;
  rename(device: string, taskId: string, title: string): Done;
  archive(device: string, taskId: string): Done;
  stepAction(
    device: string,
    taskId: string,
    toolUseId: string,
    action: StepAction,
  ): Done;
  queued(device: string, taskId: string, qid: string, op: QueueOp): Done;
  resumeQueue(device: string, taskId: string): Done;
};

// Only has to tell retries of one message apart from other messages, so it need not be secret.
function msgId(): string {
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

async function attempt(fn: () => Promise<unknown>): Done {
  try {
    await fn();
    return null;
  } catch (e) {
    // A late answer gets back the decision that won, which says more than "already handled".
    if (
      e instanceof RiftError &&
      e.status === 409 &&
      (e.body as PermissionDecisionResponse)?.decision
    ) {
      return resolvedText(e.body as PermissionDecisionResponse);
    }
    return e instanceof Error ? e.message : String(e);
  }
}

const idle: HistoryStatus = { loading: false, error: '' };

const TasksContext = createContext<TaskStore | null>(null);

// One device list and one event stream per device, shared by the task list and task detail screens.
export function TasksProvider({ children }: { children: ReactNode }) {
  const client = useRiftClient();
  const { devices: listed, error } = useDevices(client);
  const devices = useResumeGrace(listed);
  const { state, syncing, loadHistory } = useTasks(client, devices);
  const [histories, setHistories] = useState<Record<string, HistoryStatus>>({});
  const [loader] = useState(() => {
    const l = new HistoryLoader(loadHistory, (key) =>
      setHistories((h) => ({ ...h, [key]: l.status(key) })),
    );
    return l;
  });
  // A request waiting for you shows in the list, so such tasks need their history at once.
  useEffect(() => {
    for (const t of Object.values(state.tasks))
      if (t.status === 'waiting')
        loader.ensure(
          { key: t.key, device: t.device, id: t.id },
          !!state.loaded[t.key],
        );
  }, [loader, state.tasks, state.loaded]);
  const { projects, reload: reloadProjects } = useProjects(client, devices);
  const with_ = useCallback(
    (fn: (c: NonNullable<typeof client>) => Promise<unknown>): Done =>
      client ? attempt(() => fn(client)) : Promise.resolve('还没有连上 Rift'),
    [client],
  );
  const store = useMemo(
    (): TaskStore => ({
      devices,
      devicesError: error,
      state,
      syncing,
      projects,
      reloadProjects,
      history: (device, taskId) => histories[taskKey(device, taskId)] ?? idle,
      openHistory: (device, taskId) => {
        const key = taskKey(device, taskId);
        loader.ensure({ key, device, id: taskId }, !!state.loaded[key]);
      },
      retryHistory: (device, taskId) =>
        loader.retry({ key: taskKey(device, taskId), device, id: taskId }),
      decide: (device, taskId, requestId, req) =>
        with_((c) => c.respond(device, taskId, requestId, req)),
      send: (device, taskId, text, mode) =>
        with_((c) =>
          c.send(device, taskId, {
            text,
            client_msg_id: msgId(),
            ...(mode ? { mode } : {}),
          }),
        ),
      interrupt: (device, taskId) => with_((c) => c.interrupt(device, taskId)),
      rename: (device, taskId, title) =>
        with_((c) => c.setTitle(device, taskId, title)),
      archive: (device, taskId) => with_((c) => c.archive(device, taskId)),
      stepAction: (device, taskId, toolUseId, action) =>
        with_((c) => c.stepAction(device, taskId, toolUseId, action)),
      queued: (device, taskId, qid, op) =>
        with_((c) => c.queued(device, taskId, qid, op)),
      resumeQueue: (device, taskId) =>
        with_((c) => c.resumeQueue(device, taskId)),
    }),
    [
      devices,
      error,
      state,
      syncing,
      projects,
      reloadProjects,
      with_,
      loader,
      histories,
    ],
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
