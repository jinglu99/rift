import type { Event, Task } from './types';

export type Notice =
  | { kind: 'task'; task: Task }
  | { kind: 'event'; event: Event }
  // The latest page of a task's stored history, loaded when it is opened (decision 0095).
  | { kind: 'history'; task_id: string; events: Event[]; complete: boolean }
  // An older page of a task's stored history, loaded as the reader scrolls up.
  | { kind: 'earlier'; task_id: string; events: Event[]; complete: boolean }
  // The stream starts over from nothing, so the events held so far may have gaps.
  | { kind: 'reset' }
  // Every task there is has been listed since connecting: one held but not named here was deleted while away.
  | { kind: 'synced'; task_ids: string[] }
  | { kind: 'removed'; task_id: string }
  // The device's board changed, and is to be read again.
  | { kind: 'todos' }
  // What the user set for projects changed there, and is to be read again.
  | { kind: 'projects' }
  // Something changed in the works the device keeps, which are to be read again (decision 0296).
  | { kind: 'works' };

// device is '' for the device the client talks to directly, otherwise a device ID.
export type DeviceNotice = Notice & { device: string };

export type Connection = 'connecting' | 'up' | 'down';
