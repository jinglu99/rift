import type { Connection, Notice } from '@shared/notice';
import type { Device, PermissionDecisionResponse } from '@shared/types';

import type { RiftClient } from '@/rift/client';

type Handlers = {
  onNotice(n: Notice): void;
  onConnection(c: Connection): void;
  running: boolean;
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
        const h: Handlers = { onNotice, onConnection, running: false };
        streams.set(device, h);
        return {
          start: () => {
            h.running = true;
          },
          stop: () => {
            h.running = false;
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
  } satisfies RiftClient;
  return {
    client,
    stream: (device: string) => streams.get(device),
    emit: (device: string, n: Notice) => streams.get(device)?.onNotice(n),
  };
}
