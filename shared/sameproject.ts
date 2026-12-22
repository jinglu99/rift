import { pathTail } from './projects';
import { dirName, type DeviceTask } from './state';
import type { Project } from './types';

// A folder tasks run in, on one device ('' is this one); project is missing when the device does not list it as one.
export type Place = { device: string; path: string; project?: Project };

// Folders of any number of devices that task lists show as one project (decision 0130).
export type SameProject = {
  // Stays the same while the devices in the group come and go.
  key: string;
  name: string;
  // One of the folders is a project on its device.
  project: boolean;
  places: Place[];
};

// Also what hidden and muted projects are stored under, so it cannot change.
export const placeKey = (device: string, path: string) =>
  `dir:${device}:${path}`;

// Where a task belongs: a worktree's task to the project it was made from.
export const taskDir = (t: DeviceTask) => t.worktree_of || t.workdir;

// placesOf lists every project of every device and the folders only their tasks know of.
export function placesOf(
  tasks: DeviceTask[],
  projects: Record<string, Project[] | undefined>,
): Place[] {
  const out = new Map<string, Place>();
  for (const [device, list] of Object.entries(projects))
    for (const project of list ?? [])
      out.set(placeKey(device, project.path), {
        device,
        path: project.path,
        project,
      });
  for (const t of tasks) {
    const path = taskDir(t);
    const key = placeKey(t.device, path);
    if (!t.chat && !out.has(key)) out.set(key, { device: t.device, path });
  }
  return [...out.values()];
}

const nameOf = (p: Place) => p.project?.name ?? dirName(p.path);

// sameProjects says for each place, by placeKey, which group it is in: the one the user put it with, else its git
// repository, else its name. order is the order of the devices, self what this device is called among them.
export function sameProjects(
  places: Place[],
  order: string[],
  self: string,
): Map<string, SameProject> {
  const id = (p: Place) => placeKey(p.device || self, p.path);
  const byId = new Map(places.map((p) => [id(p), p]));
  const target = (p: Place) => {
    const g = p.project?.group;
    if (g?.mode !== 'with') return undefined;
    const t = byId.get(placeKey(g.device_id ?? '', g.path ?? ''));
    return t === p ? undefined : t;
  };
  const alone = (p: Place) => p.project?.group?.mode === 'alone';
  const repo = (p: Place) =>
    p.project?.repo
      ? `repo:${p.project.repo}#${p.project.repo_dir ?? ''}`
      : undefined;

  // The repositories found under each name, for folders that have none to go by.
  const named = new Map<string, Set<string>>();
  for (const p of places) {
    const r = repo(p);
    if (!r || alone(p) || target(p)) continue;
    const name = nameOf(p).toLowerCase();
    named.set(name, (named.get(name) ?? new Set()).add(r));
  }
  const keyOf = (p: Place): string => {
    if (alone(p)) return id(p);
    const r = repo(p);
    if (r) return r;
    const name = nameOf(p).toLowerCase();
    const found = named.get(name);
    return found?.size === 1 ? [...found][0] : `name:${name}`;
  };
  // Follows who a place was put with to the one that was not; a circle is a group of its own.
  const groupOf = (p: Place): string => {
    const path = [p];
    for (;;) {
      const next = target(path[path.length - 1]);
      if (!next) return keyOf(path[path.length - 1]);
      const back = path.indexOf(next);
      if (back >= 0) return path.slice(back).map(id).sort()[0];
      path.push(next);
    }
  };

  const rank = (p: Place) => {
    if (p.device === '' || p.device === self) return -1;
    const i = order.indexOf(p.device);
    return i < 0 ? order.length : i;
  };
  const groups = new Map<string, Place[]>();
  for (const p of places) {
    const key = groupOf(p);
    groups.set(key, [...(groups.get(key) ?? []), p]);
  }
  const all = [...groups].map(([key, list]) => {
    const sorted = list.sort(
      (a, b) =>
        rank(a) - rank(b) ||
        a.device.localeCompare(b.device) ||
        Number(!a.project) - Number(!b.project) ||
        a.path.localeCompare(b.path),
    );
    return { key, places: sorted, first: sorted[0] };
  });
  const count = new Map<string, number>();
  for (const g of all)
    count.set(nameOf(g.first), (count.get(nameOf(g.first)) ?? 0) + 1);
  const out = new Map<string, SameProject>();
  for (const g of all) {
    const name = nameOf(g.first);
    const same: SameProject = {
      key: g.key,
      name:
        (count.get(name) ?? 0) > 1
          ? `${name} · ${pathTail(g.first.path)}`
          : name,
      project: g.places.some((p) => p.project),
      places: g.places,
    };
    for (const p of g.places) out.set(placeKey(p.device, p.path), same);
  }
  return out;
}
