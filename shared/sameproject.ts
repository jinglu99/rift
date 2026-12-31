import { bossy } from './bosses';
import { type ListedProject, pathTail } from './projects';
import { dirName, type DeviceTask } from './state';

// A folder tasks run in, on one device ('' is this one); project is missing when the device does not list it as one.
export type Place = {
  device: string;
  path: string;
  project?: ListedProject;
};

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

// projectOf is what the project a task belongs to is called; a conversation belongs to none.
export const projectOf = (
  t: DeviceTask,
  same: Map<string, SameProject>,
): string =>
  same.get(placeKey(t.device, taskDir(t)))?.name ?? dirName(taskDir(t));

// What a project is told by on another device.
export type About = Pick<ListedProject, 'name' | 'repo' | 'repo_dir' | 'group'>;

// sameOn finds the project about is of among those of another device: by its repository, or by its name when neither has
// one. A name that several have says nothing.
export function sameOn(
  about: About,
  projects: ListedProject[],
): string | undefined {
  if (about.group?.mode === 'alone') return undefined;
  const found = projects.filter(
    (p) =>
      p.group?.mode !== 'alone' &&
      (about.repo
        ? p.repo === about.repo && (p.repo_dir ?? '') === (about.repo_dir ?? '')
        : !p.repo && p.name.toLowerCase() === about.name.toLowerCase()),
  );
  return about.repo || found.length === 1 ? found[0]?.path : undefined;
}

// placesOf lists every project of every device and the folders only their tasks know of.
export function placesOf(
  tasks: DeviceTask[],
  projects: Record<string, ListedProject[] | undefined>,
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
    if (!t.chat && !bossy(t) && !out.has(key))
      out.set(key, { device: t.device, path });
  }
  return [...out.values()];
}

// unlisted are the folders tasks run in that their device, asked before, did not list as projects: it may have got one
// since, as when a boss made it. By device.
export function unlistedDirs(
  tasks: DeviceTask[],
  projects: Record<string, ListedProject[] | undefined>,
): Map<string, string[]> {
  const out = new Map<string, string[]>();
  for (const p of placesOf(tasks, projects))
    if (!p.project && projects[p.device])
      out.set(p.device, [...(out.get(p.device) ?? []), p.path]);
  return out;
}

const nameOf = (p: Place) => p.project?.name ?? dirName(p.path);

// putWith tells which place the user put one with, if that is there.
export function putWith(
  places: Place[],
  self: string,
): (p: Place) => Place | undefined {
  const id = (p: Place) => placeKey(p.device || self, p.path);
  const byId = new Map(places.map((p) => [id(p), p]));
  const byIdOrder = (a: Place, b: Place) => (id(a) < id(b) ? -1 : 1);
  // Those put with one another in a circle: one of them is taken as put with nobody, so the circle goes where it goes.
  const free = new Set<Place>();
  const target = (p: Place) => {
    const g = p.project?.group;
    if (g?.mode !== 'with' || free.has(p)) return undefined;
    const t = byId.get(placeKey(g.device_id ?? '', g.path ?? ''));
    return t === p ? undefined : t;
  };
  for (const p of places) {
    const path = [p];
    for (let next = target(p); next; next = target(next)) {
      const back = path.indexOf(next);
      if (back >= 0) {
        free.add(path.slice(back).sort(byIdOrder)[0]);
        break;
      }
      path.push(next);
    }
  }
  return target;
}

// sameProjects says for each place, by placeKey, which group it is in: the one the user put it with, else its git
// repository, else its name. order is the order of the devices, self what this device is called among them.
// riftd tells bosses of projects by the same rules (sameProjects in internal/tasks/across.go): change both.
export function sameProjects(
  places: Place[],
  order: string[],
  self: string,
): Map<string, SameProject> {
  const id = (p: Place) => placeKey(p.device || self, p.path);
  const target = putWith(places, self);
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
  // Follows who a place was put with to the one that was not.
  const groupOf = (p: Place): string => {
    let at = p;
    for (let next = target(at); next; next = target(at)) at = next;
    return keyOf(at);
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
