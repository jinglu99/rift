import { tooOld } from '@shared/deletion';
import type { Connection, Notice } from '@shared/notice';
import { type DeleteOptions, type Route, routes } from '@shared/routes';
import type {
  AccessibleDevice,
  AccountDevice,
  AttachmentRef,
  CreateTaskRequest,
  DeleteTaskResponse,
  Device,
  ErrorResponse,
  Event,
  FileContent,
  LocalAccount,
  LocalLoginRequest,
  PermissionDecisionRequest,
  PermissionDecisionResponse,
  Project,
  ProvidersView,
  SendMessageRequest,
  SetPinnedRequest,
  SetSeenRequest,
  Task,
  WorktreeStatus,
} from '@shared/types';

import { type BrowserSocket, webSocket } from '@shared/socket';
import type { Socket } from '@shared/terminal';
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
  // A chat's folder always goes; the worktree of a task only when it is said.
  archive(
    device: string,
    taskId: string,
    deleteWorktree?: boolean,
  ): Promise<Task>;
  unarchive(device: string, taskId: string): Promise<Task>;
  setPinned(device: string, taskId: string, pinned: boolean): Promise<Task>;
  setSeen(device: string, taskId: string, req: SetSeenRequest): Promise<Task>;
  deleteTask(
    device: string,
    taskId: string,
    opt?: DeleteOptions,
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
  // Any other request, as every client words it.
  run<T = unknown>(route: Route): Promise<T>;
  // Sends a file of the phone to a task, or ahead of one when taskId is ''.
  upload(
    device: string,
    taskId: string,
    file: LocalFile,
    opt?: UploadOptions,
  ): Promise<AttachmentRef>;
  // Where an image view finds an attachment.
  attachment(device: string, taskId: string, id: string): ImageSource;
  readAttachment(
    device: string,
    taskId: string,
    id: string,
  ): Promise<{ mime: string; bytes: Uint8Array }>;
  readFile(device: string, taskId: string, path: string): Promise<FileContent>;
  // A terminal's connection, at the path routes give.
  connect(path: string): Socket;
};

// A file on the phone, where the pickers put it.
export type LocalFile = {
  uri: string;
  name: string;
  mime: string;
  size: number;
};
export type UploadOptions = {
  // From 0 to 1.
  onProgress?(part: number): void;
  signal?: AbortSignal;
};
export type ImageSource = { uri: string; headers: Record<string, string> };

// The subset of XMLHttpRequest an upload uses: fetch says nothing of how far it is.
export type UploadXhr = {
  status: number;
  responseText: string;
  upload: {
    onprogress: ((e: { loaded: number; total: number }) => void) | null;
  };
  onload: (() => void) | null;
  onerror: (() => void) | null;
  onabort: (() => void) | null;
  open(method: string, url: string): void;
  setRequestHeader(name: string, value: string): void;
  send(body: { uri: string }): void;
  abort(): void;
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
  makeUpload: () => UploadXhr = () =>
    new XMLHttpRequest() as unknown as UploadXhr,
  makeSocket: (
    url: string,
    headers: Record<string, string>,
  ) => BrowserSocket = (url, headers) =>
    // React Native's own third argument; a browser has no way to send a header.
    new (WebSocket as unknown as new (
      url: string,
      protocols: string[],
      options: { headers: Record<string, string> },
    ) => BrowserSocket)(url, [], { headers }),
): RiftClient {
  const auth = { Authorization: `Local ${secret}` };
  const failure = (status: number, text: string) => {
    let msg = text.trim();
    let parsed: unknown;
    try {
      parsed = JSON.parse(text);
      msg = (parsed as ErrorResponse).error || msg;
    } catch {
      // An older riftd has no such route, and says so in plain text.
      if (status === 404) msg = tooOld;
    }
    return new RiftError(status, msg || `请求失败（${status}）`, parsed);
  };
  const unreachable = () =>
    new RiftError(0, '连不上手机里的 Rift，请重新打开 App');
  const call = async <T>(
    method: string,
    path: string,
    body?: unknown,
  ): Promise<T> => {
    const headers: Record<string, string> = { ...auth };
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    let res: Response;
    try {
      res = await doFetch(base + path, {
        method,
        headers,
        body: body === undefined ? undefined : JSON.stringify(body),
      });
    } catch {
      throw unreachable();
    }
    const text = await res.text();
    if (!res.ok) throw failure(res.status, text);
    return (text ? JSON.parse(text) : undefined) as T;
  };
  const run = <T>({ method, path, body }: Route) => call<T>(method, path, body);
  return {
    devices: () => call<Device[]>('GET', '/v1/devices'),
    events: (device, onNotice, onConnection) =>
      new EventStream({
        url: base + devicePath(device, '/v1/events'),
        secret,
        page: async (taskId, before, limit) =>
          (await call<Event[] | null>(
            'GET',
            devicePath(
              device,
              `/v1/tasks/${enc(taskId)}/events?before=${before}&limit=${limit}${before ? '' : '&carry=1'}`,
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
    archive: (device, taskId, deleteWorktree) =>
      run<Task>(routes.setArchived(device, taskId, true, deleteWorktree)),
    unarchive: (device, taskId) =>
      call<Task>(
        'POST',
        devicePath(device, `/v1/tasks/${enc(taskId)}/unarchive`),
      ),
    setPinned: (device, taskId, pinned) =>
      call<Task>('PUT', devicePath(device, `/v1/tasks/${enc(taskId)}/pinned`), {
        pinned,
      } satisfies SetPinnedRequest),
    setSeen: (device, taskId, req) =>
      run<Task>(routes.setSeen(device, taskId, req)),
    deleteTask: (device, taskId, opt) =>
      run<DeleteTaskResponse>(routes.deleteTask(device, taskId, opt)),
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
    run,
    upload: (device, taskId, file, { onProgress, signal } = {}) =>
      new Promise((done, fail) => {
        const xhr = makeUpload();
        xhr.open('POST', base + routes.attachmentUpload(device, taskId));
        for (const [k, v] of Object.entries(auth)) xhr.setRequestHeader(k, v);
        xhr.setRequestHeader(
          'Content-Type',
          file.mime || 'application/octet-stream',
        );
        // iOS drops a header with anything but ASCII in it.
        xhr.setRequestHeader(
          'Content-Disposition',
          `attachment; filename*=UTF-8''${encodeURIComponent(file.name).replace(/['()*]/g, (ch) => `%${ch.charCodeAt(0).toString(16)}`)}`,
        );
        // An older riftd knows only this.
        xhr.setRequestHeader('X-Filename', file.name);
        xhr.upload.onprogress = (e) => {
          if (e.total > 0) onProgress?.(e.loaded / e.total);
        };
        xhr.onload = () => {
          if (xhr.status < 200 || xhr.status > 299)
            return fail(failure(xhr.status, xhr.responseText));
          done(JSON.parse(xhr.responseText) as AttachmentRef);
        };
        xhr.onerror = () => fail(new RiftError(0, '上传中断了'));
        xhr.onabort = () => fail(new RiftError(0, '已取消'));
        signal?.addEventListener('abort', () => xhr.abort());
        xhr.send({ uri: file.uri });
      }),
    attachment: (device, taskId, id) => ({
      uri: base + routes.readAttachment(device, taskId, id).path,
      headers: auth,
    }),
    readAttachment: async (device, taskId, id) => {
      let res: Response;
      try {
        res = await doFetch(
          base + routes.readAttachment(device, taskId, id).path,
          { method: 'GET', headers: auth },
        );
      } catch {
        throw unreachable();
      }
      if (!res.ok) throw failure(res.status, await res.text());
      return {
        mime: res.headers.get('Content-Type') ?? '',
        bytes: new Uint8Array(await res.arrayBuffer()),
      };
    },
    connect: (path) =>
      webSocket(
        path,
        (url) => makeSocket(url, auth),
        // A connection that is refused does not say why, so the same is asked over HTTP.
        (p) => doFetch(base + p, { method: 'GET', headers: auth }),
        { protocol: 'http:', host: base.replace(/^https?:\/\//, '') },
      ),
    readFile: (device, taskId, path) =>
      call<FileContent>('GET', routes.readFile(device, taskId, path).path),
  };
}
