import type { Event, Task } from './types';

export type Notice =
  | { kind: 'task'; task: Task }
  | { kind: 'event'; event: Event }
  // A task's stored history, loaded when it is opened (decision 0095).
  | { kind: 'history'; task_id: string; events: Event[] }
  // The stream starts over from nothing, so the events held so far may have gaps.
  | { kind: 'reset' };

// device is '' for the device the client talks to directly, otherwise a device ID.
export type DeviceNotice = Notice & { device: string };

export type Connection = 'connecting' | 'up' | 'down';
