import type { Connection, Notice } from '@shared/notice';
import type {
  CreateTaskRequest,
  Device,
  ErrorResponse,
  PermissionDecisionRequest,
  PermissionDecisionResponse,
  SendMessageRequest,
  Task,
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
  createTask(device: string, req: CreateTaskRequest): Promise<Task>;
};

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
    return JSON.parse(text) as T;
  };
  return {
    devices: () => call<Device[]>('GET', '/v1/devices'),
    events: (device, onNotice, onConnection) =>
      new EventStream({
        url: base + devicePath(device, '/v1/events'),
        secret,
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
    createTask: (device, req) =>
      call<Task>('POST', devicePath(device, '/v1/tasks'), req),
    interrupt: async (device, taskId) => {
      await call(
        'POST',
        devicePath(device, `/v1/tasks/${enc(taskId)}/interrupt`),
      );
    },
  };
}
