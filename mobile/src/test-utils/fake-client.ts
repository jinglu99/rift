import type { Connection, Notice } from '@shared/notice';
import type {
  CreateTaskRequest,
  Device,
  PermissionDecisionResponse,
  Task,
} from '@shared/types';

import type { RiftClient } from '@/rift/client';

type Handlers = {
  onNotice(n: Notice): void;
  onConnection(c: Connection): void;
  running: boolean;
  resumed: number;
};

// A RiftClient whose device list and event streams the test drives directly.
export function fakeClient(devices: () => Promise<Device[]>) {
  const streams = new Map<string, Handlers>();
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
        };
        streams.set(device, h);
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
    createTask: jest.fn(
      (_device: string, req: CreateTaskRequest): Promise<Task> =>
        Promise.resolve({
          id: 'tnew',
          title: req.prompt,
          agent: req.agent,
          workdir: req.workdir,
          permission_mode: req.permission_mode,
          status: 'running',
          agent_session_id: '',
          model: '',
          created_at: '',
          updated_at: '',
          last_seq: 0,
          last_error: '',
        }),
    ),
  } satisfies RiftClient;
  return {
    client,
    stream: (device: string) => streams.get(device),
    emit: (device: string, n: Notice) => streams.get(device)?.onNotice(n),
    connection: (device: string, c: Connection) =>
      streams.get(device)?.onConnection(c),
  };
}
