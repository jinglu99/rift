import { type DeviceTask, taskKey } from './state';
import type { Project, Task } from './types';

// What this client last saw of the account's other devices, so their tasks still show while they are offline
// (decision 0130): the tasks and projects as listed, no conversations.
type Stored = {
  user: string;
  devices: Record<string, { name: string; tasks: Task[]; projects: Project[] }>;
};

export type LastSeen = {
  tasks: DeviceTask[];
  projects: Record<string, Project[]>;
  names: Record<string, string>;
};

// Scripts and environment stay on their device: people put keys in them.
const listed = (p: Project): Project => {
  const { agent_startup_env: _, ...rest } = p;
  return { ...rest, init_script: '' };
};

// pack turns what is known of the other devices ('' is this one) into text to store.
export function pack(
  user: string,
  tasks: DeviceTask[],
  projects: Record<string, Project[] | undefined>,
  name: (device: string) => string,
): string {
  const devices: Stored['devices'] = {};
  const of = (id: string) =>
    (devices[id] ??= {
      name: name(id),
      tasks: [],
      projects: (projects[id] ?? []).map(listed),
    });
  for (const { device, key: _, ...t } of tasks)
    if (device) of(device).tasks.push(t);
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
