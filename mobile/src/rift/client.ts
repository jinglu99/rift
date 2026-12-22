import type { Connection, Notice } from '@shared/notice';
import type {
  AccessibleDevice,
  AccountDevice,
  ArchiveTaskRequest,
  CreateTaskRequest,
  DeleteTaskResponse,
  Device,
  ErrorResponse,
  Event,
  LocalAccount,
  LocalLoginRequest,
  PermissionDecisionRequest,
  PermissionDecisionResponse,
  Project,
  ProvidersView,
  SendMessageRequest,
  SetPinnedRequest,
  Task,
  WorktreeStatus,
} from '@shared/types';

import { EventStream, type Stream, type Xhr } from './stream';

// Everything the screens need from the Rift node running inside the app.
export type RiftClient = {
  devices(): Promise<Device[]>;
  events(
    device: string,
    onNotice: (n: Notice) => void,
    onConnection: (c: Connection) => void,
  ): Stream;
  respond(
    device: string,
    taskId: string,
    requestId: string,
    req: PermissionDecisionRequest,
  ): Promise<PermissionDecisionResponse>;
  send(device: string, taskId: string, req: SendMessageRequest): Promise<void>;
  interrupt(device: string, taskId: string): Promise<void>;
  workdirs(device: string): Promise<string[]>;
  // Older riftd has no projects; callers fall back to workdirs on a 404.
  projects(device: string): Promise<Project[]>;
  // Model providers as that device sees them; read only, keys are typed in on a computer.
  providers(device: string): Promise<ProvidersView>;
  createTask(device: string, req: CreateTaskRequest): Promise<Task>;
  setTitle(device: string, taskId: string, title: string): Promise<Task>;
  archive(device: string, taskId: string): Promise<Task>;
  unarchive(device: string, taskId: string): Promise<Task>;
  setPinned(device: string, taskId: string, pinned: boolean): Promise<Task>;
  // A worktree stays: only a computer offers to delete it too.
  deleteTask(
    device: string,
    taskId: string,
    opt?: { stopBackground?: boolean },
  ): Promise<DeleteTaskResponse>;
  // Only for the device's owner, who can delete the worktree.
  worktreeStatus(device: string, taskId: string): Promise<WorktreeStatus>;
  // Stops one running command or sub-agent, or moves it to the background, by its tool_use_id.
  stepAction(
    device: string,
    taskId: string,
    toolUseId: string,
    action: StepAction,
  ): Promise<void>;
  // 409 on the queue calls means the message was already sent or withdrawn.
  queued(
    device: string,
    taskId: string,
    qid: string,
    op: QueueOp,
  ): Promise<void>;
  resumeQueue(device: string, taskId: string): Promise<void>;
  account(): Promise<LocalAccount>;
  login(req: LocalLoginRequest): Promise<LocalAccount>;
  logout(): Promise<void>;
  myDevices(): Promise<AccountDevice[]>;
  // Mine and those shared with me, as rift-server knows them.
  accessibleDevices(): Promise<AccessibleDevice[]>;
  removeDevice(id: string): Promise<void>;
};

export type StepAction = 'stop' | 'background';
export type QueueOp = { edit: string } | 'withdraw' | 'steer';

export type Fetch = (url: string, init: RequestInit) => Promise<Response>;

export class RiftError extends Error {
  constructor(
    readonly status: number,
    message: string,
    // The parsed error body, e.g. the earlier decision when an approval was already answered.
    readonly body?: unknown,
  ) {
    super(message);
  }
}

const enc = encodeURIComponent;

export function devicePath(device: string, path: string): string {
  return `/v1/devices/${enc(device)}${path}`;
}

// The node listens on a loopback port that other apps can reach too, so every request carries this launch's secret.
export function httpClient(
  base: string,
  secret: string,
  doFetch: Fetch = fetch,
  makeXhr?: () => Xhr,
): RiftClient {
  const call = async <T>(
    method: string,
    path: string,
    body?: unknown,
  ): Promise<T> => {
    const headers: Record<string, string> = {
      Authorization: `Local ${secret}`,
    };
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    let res: Response;
    try {
      res = await doFetch(base + path, {
        method,
        headers,
        body: body === undefined ? undefined : JSON.stringify(body),
      });
    } catch {
      throw new RiftError(0, '连不上手机里的 Rift，请重新打开 App');
    }
    const text = await res.text();
    if (!res.ok) {
      let msg = text.trim();
      let parsed: unknown;
      try {
        parsed = JSON.parse(text);
        msg = (parsed as ErrorResponse).error || msg;
      } catch {}
      throw new RiftError(
        res.status,
        msg || `请求失败（${res.status}）`,
        parsed,
      );
    }
    return (text ? JSON.parse(text) : undefined) as T;
  };
  return {
    devices: () => call<Device[]>('GET', '/v1/devices'),
    events: (device, onNotice, onConnection) =>
      new EventStream({
        url: base + devicePath(device, '/v1/events'),
        secret,
        page: async (taskId, since, limit) =>
          (await call<Event[] | null>(
            'GET',
            devicePath(
              device,
              `/v1/tasks/${enc(taskId)}/events?since=${since}&limit=${limit}`,
            ),
          )) ?? [],
        onNotice,
        onConnection,
        makeXhr,
      }),
    respond: (device, taskId, requestId, req) =>
      call<PermissionDecisionResponse>(
        'POST',
        devicePath(
          device,
          `/v1/tasks/${enc(taskId)}/permissions/${enc(requestId)}`,
        ),
        req,
      ),
    send: async (device, taskId, req) => {
      await call(
        'POST',
        devicePath(device, `/v1/tasks/${enc(taskId)}/messages`),
        req,
      );
    },
    workdirs: (device) =>
      call<string[]>('GET', devicePath(device, '/v1/workdirs')),
    projects: (device) =>
      call<Project[]>('GET', devicePath(device, '/v1/projects')),
    providers: (device) =>
      call<ProvidersView>('GET', devicePath(device, '/v1/providers')),
    createTask: (device, req) =>
      call<Task>('POST', devicePath(device, '/v1/tasks'), req),
    setTitle: (device, taskId, title) =>
      call<Task>('PUT', devicePath(device, `/v1/tasks/${enc(taskId)}/title`), {
        title,
      }),
    archive: (device, taskId) =>
      call<Task>(
        'POST',
        devicePath(device, `/v1/tasks/${enc(taskId)}/archive`),
        { delete_chat_folder: true } satisfies ArchiveTaskRequest,
      ),
    unarchive: (device, taskId) =>
      call<Task>(
        'POST',
        devicePath(device, `/v1/tasks/${enc(taskId)}/unarchive`),
      ),
    setPinned: (device, taskId, pinned) =>
      call<Task>('PUT', devicePath(device, `/v1/tasks/${enc(taskId)}/pinned`), {
        pinned,
      } satisfies SetPinnedRequest),
    deleteTask: (device, taskId, opt) =>
      call<DeleteTaskResponse>(
        'DELETE',
        devicePath(device, `/v1/tasks/${enc(taskId)}`) +
          (opt?.stopBackground ? '?stop_background=1' : ''),
      ),
    worktreeStatus: (device, taskId) =>
      call<WorktreeStatus>(
        'GET',
        devicePath(device, `/v1/tasks/${enc(taskId)}/worktree-status`),
      ),
    stepAction: async (device, taskId, toolUseId, action) => {
      await call(
        'POST',
        devicePath(
          device,
          `/v1/tasks/${enc(taskId)}/steps/${enc(toolUseId)}/${action}`,
        ),
      );
    },
    queued: async (device, taskId, qid, op) => {
      const path = devicePath(
        device,
        `/v1/tasks/${enc(taskId)}/queue/${enc(qid)}`,
      );
      if (op === 'withdraw') await call('DELETE', path);
      else if (op === 'steer') await call('POST', `${path}/steer`);
      else await call('PUT', path, { text: op.edit });
    },
    resumeQueue: async (device, taskId) => {
      await call(
        'POST',
        devicePath(device, `/v1/tasks/${enc(taskId)}/queue/resume`),
      );
    },
    interrupt: async (device, taskId) => {
      await call(
        'POST',
        devicePath(device, `/v1/tasks/${enc(taskId)}/interrupt`),
      );
    },
    account: () => call<LocalAccount>('GET', '/v1/account'),
    login: (req) => call<LocalAccount>('POST', '/v1/login', req),
    logout: async () => {
      await call('POST', '/v1/logout');
    },
    myDevices: () => call<AccountDevice[]>('GET', '/v1/account/server/devices'),
    accessibleDevices: () =>
      call<AccessibleDevice[]>('GET', '/v1/account/server/accessible-devices'),
    removeDevice: async (id) => {
      await call('DELETE', `/v1/account/server/devices/${enc(id)}`);
    },
  };
}
