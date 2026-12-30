import type { ListedProject } from './projects';
import { type DeviceTask, taskKey } from './state';
import type { AccessibleDevice, Device, Project, Task } from './types';

// What this client last saw of the account's other devices, so their tasks still show while they are offline
// (decision 0130): the tasks and projects as listed, no conversations.
type Stored = {
  user: string;
  devices: Record<
    string,
    {
      name: string;
      tasks: (Task & Pick<DeviceTask, 'called' | 'unchecked'>)[];
      projects: ListedProject[];
    }
  >;
};

export type LastSeen = {
  tasks: DeviceTask[];
  projects: Record<string, ListedProject[]>;
  names: Record<string, string>;
};

// Scripts and environment stay on their device: people put keys in them.
const listed = (p: Partial<Project> & ListedProject): ListedProject => {
  const { init_script: _, agent_startup_env: _env, ...rest } = p;
  return rest;
};

// pack turns what is known of the other devices ('' is this one) into text to store.
export function pack(
  user: string,
  tasks: DeviceTask[],
  projects: Record<string, ListedProject[] | undefined>,
  name: (device: string) => string,
  // What the board calls a task; it cannot be read while its device is away.
  called: (task: string) => string | undefined = () => undefined,
  // Whether the board had it among what is finished, where that is known.
  unchecked: (task: string) => boolean | undefined = () => undefined,
): string {
  const devices: Stored['devices'] = {};
  const of = (id: string) =>
    (devices[id] ??= {
      name: name(id),
      tasks: [],
      projects: (projects[id] ?? []).map(listed),
    });
  for (const { device, key: _, called: name, unchecked: was, ...t } of tasks) {
    if (!device) continue;
    const title = called(t.id) ?? name;
    of(device).tasks.push({
      ...t,
      ...(title ? { called: title } : {}),
      ...((unchecked(t.id) ?? was) ? { unchecked: true } : {}),
    });
  }
  for (const id of Object.keys(projects)) if (id) of(id);
  return JSON.stringify({ user, devices } satisfies Stored);
}

// unpack reads what pack stored; null when there is nothing, it cannot be read, or it is another account's.
export function unpack(raw: string | null, user: string): LastSeen | null {
  let v: Partial<Stored> | null;
  try {
    v = JSON.parse(raw ?? 'null') as Partial<Stored> | null;
  } catch {
    return null;
  }
  if (v?.user !== user) return null;
  const out: LastSeen = { tasks: [], projects: {}, names: {} };
  for (const [id, d] of Object.entries(v.devices ?? {})) {
    if (!Array.isArray(d?.tasks) || !Array.isArray(d.projects)) continue;
    out.names[id] = d.name;
    if (d.projects.length) out.projects[id] = d.projects;
    for (const t of d.tasks)
      out.tasks.push({ ...t, device: id, key: taskKey(id, t.id) });
  }
  return out;
}

// unlisted names the other devices something is kept of that the device list does not have: they left the account, or
// the list is not complete yet.
export function unlisted(
  tasks: Record<string, DeviceTask>,
  projects: Record<string, unknown>,
  devices: Device[],
): string[] {
  const ids = new Set(Object.values(tasks).map((t) => t.device));
  for (const id of Object.keys(projects)) ids.add(id);
  ids.delete('');
  for (const d of devices) ids.delete(d.info.device_id);
  return [...ids];
}

// departed are those of ids that rift-server does not list any more; nobody while it has not answered (null).
export const departed = (ids: string[], listed: AccessibleDevice[] | null) =>
  listed ? ids.filter((id) => !listed.some((d) => d.device_id === id)) : [];

export const LAST_SEEN_KEY = 'rift.lastseen';
const saveEvery = 2_000;

// localStorage, or AsyncStorage on the phone.
export type Store = {
  getItem(key: string): string | null | Promise<string | null>;
  setItem(key: string, value: string): unknown;
  removeItem(key: string): unknown;
};

const quietly = async <T>(fn: () => T): Promise<Awaited<T> | null> => {
  try {
    return await fn();
  } catch {
    // The list still shows for this session when storage is full or unavailable.
    return null;
  }
};

// Kept stores what this client last saw, for the account that is logged in. Without a store it keeps nothing: the web may
// be open on somebody else's computer (decision 0130).
export class Kept<T> {
  // Whose list has been read back: storing before that would replace it with what is known so far.
  private user = '';
  private turn = 0;
  private text?: (user: string) => string;
  private stored: string | null = null;
  private timer?: ReturnType<typeof setTimeout>;

  constructor(
    private readonly store: Store | null,
    private readonly key: string,
    private readonly read: (raw: string | null, user: string) => T | null,
  ) {}

  // open reads back the list of user; '' is nobody, whose list is deleted, as is another account's.
  async open(user: string): Promise<T | null> {
    const turn = ++this.turn;
    clearTimeout(this.timer);
    this.timer = undefined;
    this.text = undefined;
    this.user = '';
    const { store } = this;
    if (!store) return null;
    if (!user) {
      await quietly(() => store.removeItem(this.key));
      return null;
    }
    const raw = await quietly(() => store.getItem(this.key));
    if (turn !== this.turn) return null;
    const seen = this.read(raw, user);
    if (raw && !seen) await quietly(() => store.removeItem(this.key));
    if (turn !== this.turn) return null;
    this.user = user;
    this.stored = seen ? raw : null;
    if (this.text) this.changed(this.text);
    return seen;
  }

  // changed stores what text gives a moment later, when more may have changed.
  changed(text: (user: string) => string) {
    this.text = text;
    if (!this.store || !this.user || this.timer) return;
    this.timer = setTimeout(() => this.save(), saveEvery);
  }

  // flush stores all of it as it is now: the app is about to go.
  flush() {
    if (this.user && this.text) this.save();
  }

  private save() {
    clearTimeout(this.timer);
    this.timer = undefined;
    const raw = this.text?.(this.user) ?? '';
    if (raw === this.stored) return;
    this.stored = raw;
    void quietly(() => this.store?.setItem(this.key, raw));
  }
}

// Keeper is that for the lists of tasks and projects.
export class Keeper extends Kept<LastSeen> {
  constructor(store: Store | null) {
    super(store, LAST_SEEN_KEY, unpack);
  }
}
