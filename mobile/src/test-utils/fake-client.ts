import type { Connection, Notice } from '@shared/notice';
import type { Route } from '@shared/routes';
import { EventCursor, type Page } from '@shared/sse';
import type { Socket } from '@shared/terminal';
import type {
  AccessibleDevice,
  AccountDevice,
  AttachmentRef,
  CreateTaskRequest,
  DeleteTaskResponse,
  Device,
  Event,
  FileContent,
  LocalAccount,
  LocalLoginRequest,
  PermissionDecisionResponse,
  Project,
  ProvidersView,
  Task,
  WorktreeStatus,
  SetSeenRequest,
} from '@shared/types';

import {
  type LocalFile,
  type RiftClient,
  RiftError,
  type UploadOptions,
} from '@/rift/client';

type Handlers = {
  onNotice(n: Notice): void;
  onConnection(c: Connection): void;
  running: boolean;
  resumed: number;
  // Tasks whose history was asked for, in order.
  loads: string[];
  // Older pages asked for, as "id@before".
  earlier: string[];
};

const blankTask: Task = {
  id: '',
  title: '',
  agent: 'claude-code',
  workdir: '',
  permission_mode: 'ask',
  status: 'running',
  agent_session_id: '',
  model: '',
  created_at: '',
  updated_at: '',
  last_seq: 0,
  last_error: '',
};

export const loggedIn: LocalAccount = {
  logged_in: true,
  server_url: 'https://rift.example.com',
  account: {
    user_id: 'u1',
    login: 'jinglu',
    display_name: '景路',
    is_admin: false,
    must_change_password: false,
  },
  device_id: 'phone1',
  server_online: true,
};

// A RiftClient whose device list and event streams the test drives directly.
export function fakeClient(devices: () => Promise<Device[]>) {
  const streams = new Map<string, Handlers>();
  // What loading a task's history gives, by "device/id": its stored events or the error it fails with. The latest page
  // brings those before it that are marked carried.
  const histories = new Map<string, Event[] | Error>();
  // What other requests give, by "METHOD /path": a value, an error, or what works one out.
  const replies = new Map<string, unknown>([
    ['GET /v1/account/server/devices', []],
  ]);
  const client = {
    devices: jest.fn(devices),
    events: jest.fn(
      (
        device: string,
        onNotice: (n: Notice) => void,
        onConnection: (c: Connection) => void,
      ) => {
        const h: Handlers = {
          onNotice,
          onConnection,
          running: false,
          resumed: 0,
          loads: [],
          earlier: [],
        };
        streams.set(device, h);
        const cursor = new EventCursor(onNotice);
        const page: Page = async (task, before, limit) => {
          const got = histories.get(`${device}/${task}`);
          if (got instanceof Error) throw got;
          const all = got ?? [];
          if (before > 0)
            return all
              .filter((e) => e.seq < before)
              .slice(-limit)
              .map((e) => ({ ...e, carried: undefined }));
          const latest = all.slice(-limit);
          const from = latest[0]?.seq ?? 0;
          return [
            ...all.filter((e) => e.carried && e.seq < from),
            ...latest.map((e) => ({ ...e, carried: undefined })),
          ];
        };
        return {
          start: () => {
            h.running = true;
          },
          stop: () => {
            h.running = false;
          },
          resume: () => {
            h.running = true;
            h.resumed++;
          },
          loadHistory: async (id: string) => {
            h.loads.push(id);
            await cursor.loadHistory(id, page);
          },
          loadEarlier: async (id: string, before: number) => {
            h.earlier.push(`${id}@${before}`);
            await cursor.loadEarlier(id, before, page);
          },
        };
      },
    ),
    respond: jest.fn(
      (): Promise<PermissionDecisionResponse> =>
        Promise.resolve({ decision: 'allow', reason: 'user' }),
    ),
    send: jest.fn((): Promise<void> => Promise.resolve()),
    interrupt: jest.fn((): Promise<void> => Promise.resolve()),
    workdirs: jest.fn(
      (_device: string): Promise<string[]> => Promise.resolve([]),
    ),
    projects: jest.fn(
      (_device: string): Promise<Project[]> => Promise.resolve([]),
    ),
    providers: jest.fn(
      (_device: string): Promise<ProvidersView> =>
        Promise.resolve({ providers: [], synced: true }),
    ),
    setTitle: jest.fn(
      (_device: string, id: string, title: string): Promise<Task> =>
        Promise.resolve({ ...blankTask, id, title }),
    ),
    archive: jest.fn(
      (_device: string, id: string): Promise<Task> =>
        Promise.resolve({ ...blankTask, id, archived: true }),
    ),
    unarchive: jest.fn(
      (_device: string, id: string): Promise<Task> =>
        Promise.resolve({ ...blankTask, id }),
    ),
    setPinned: jest.fn(
      (_device: string, id: string, pinned: boolean): Promise<Task> =>
        Promise.resolve({
          ...blankTask,
          id,
          ...(pinned ? { pinned_at: '2026-12-22T00:00:00Z' } : {}),
        }),
    ),
    setSeen: jest.fn(
      (_device: string, id: string, req: SetSeenRequest): Promise<Task> =>
        Promise.resolve({ ...blankTask, id, ...req }),
    ),
    deleteTask: jest.fn(
      (
        _device: string,
        _id: string,
        _opt?: { stopBackground?: boolean },
      ): Promise<DeleteTaskResponse> => Promise.resolve({}),
    ),
    worktreeStatus: jest.fn(
      (_device: string, _id: string): Promise<WorktreeStatus> =>
        Promise.resolve({
          exists: true,
          has_changes: false,
          branch_merged: false,
        }),
    ),
    stepAction: jest.fn((): Promise<void> => Promise.resolve()),
    queued: jest.fn((): Promise<void> => Promise.resolve()),
    resumeQueue: jest.fn((): Promise<void> => Promise.resolve()),
    createTask: jest.fn(
      (_device: string, req: CreateTaskRequest): Promise<Task> =>
        Promise.resolve({
          ...blankTask,
          id: 'tnew',
          title: req.prompt,
          agent: req.agent,
          workdir: req.workdir,
          permission_mode: req.permission_mode,
        }),
    ),
    account: jest.fn((): Promise<LocalAccount> => Promise.resolve(loggedIn)),
    login: jest.fn(
      (_req: LocalLoginRequest): Promise<LocalAccount> =>
        Promise.resolve(loggedIn),
    ),
    logout: jest.fn((): Promise<void> => Promise.resolve()),
    myDevices: jest.fn((): Promise<AccountDevice[]> => Promise.resolve([])),
    accessibleDevices: jest.fn(
      (): Promise<AccessibleDevice[]> => Promise.resolve([]),
    ),
    removeDevice: jest.fn((_id: string): Promise<void> => Promise.resolve()),
    run: jest.fn(async <T>({ method, path }: Route): Promise<T> => {
      const got = replies.get(`${method} ${path}`);
      if (got instanceof Error) throw got;
      if (got === undefined) throw new RiftError(404, '404 page not found');
      return (typeof got === 'function' ? await got() : got) as T;
    }) as jest.Mock & RiftClient['run'],
    upload: jest.fn(
      (
        _device: string,
        _taskId: string,
        file: LocalFile,
        _opt?: UploadOptions,
      ): Promise<AttachmentRef> =>
        Promise.resolve({
          id: `a-${file.name}`,
          name: file.name,
          mime: file.mime,
          size: file.size,
          kind: file.mime.startsWith('image/') ? 'image' : 'file',
        }),
    ),
    attachment: (device: string, taskId: string, id: string) => ({
      uri: `http://node/${device}/${taskId}/${id}`,
      headers: { Authorization: 'Local s' },
    }),
    readAttachment: jest.fn(
      (): Promise<{ mime: string; bytes: Uint8Array }> =>
        Promise.resolve({ mime: 'text/plain', bytes: new Uint8Array() }),
    ),
    connect: jest.fn((_path: string): Socket => {
      throw new Error('no terminal in this test');
    }),
    readFile: jest.fn(
      (_d: string, _t: string, path: string): Promise<FileContent> =>
        Promise.resolve({ path, size: 0, kind: 'text', text: '' }),
    ),
  } satisfies RiftClient;
  return {
    client,
    stream: (device: string) => streams.get(device),
    emit: (device: string, n: Notice) => streams.get(device)?.onNotice(n),
    connection: (device: string, c: Connection) =>
      streams.get(device)?.onConnection(c),
    // The bodies a request was made with, as "METHOD /path".
    sent: (route: string) =>
      (client.run.mock.calls as [Route][])
        .filter(([r]) => `${r.method} ${r.path}` === route)
        .map(([r]) => r.body),
    reply: (method: string, path: string, got: unknown) =>
      replies.set(`${method} ${path}`, got),
    history: (device: string, id: string, got: Event[] | Error) =>
      histories.set(`${device}/${id}`, got),
  };
}
