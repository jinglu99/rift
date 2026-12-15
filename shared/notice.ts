import type { Event, Task } from './types';

export type Notice =
  | { kind: 'task'; task: Task }
  | { kind: 'event'; event: Event };

// device is '' for the device the client talks to directly, otherwise a device ID.
export type DeviceNotice = Notice & { device: string };

export type Connection = 'connecting' | 'up' | 'down';
