import { ownMachines } from './devices';
import type { ListedProject } from './projects';
import { type Place, placeKey, placesOf, putWith } from './sameproject';
import { dirName } from './state';
import type { Device, ProjectMarkView } from './types';

// What the user set for projects on any of their devices, by what each goes by there (decision 0272).
export type Marks = ReadonlyMap<string, ProjectMarkView>;

export const noMarks: Marks = new Map();

export const marksOf = (list: ProjectMarkView[]): Marks =>
  new Map(Array.isArray(list) ? list.map((m) => [m.project, m]) : []);

// newestMarks puts together what several devices say, one of which may not have heard of everything yet.
export function newestMarks(lists: ProjectMarkView[][]): ProjectMarkView[] {
  const out = new Map<string, ProjectMarkView>();
  for (const m of lists.flat())
    if ((out.get(m.project)?.rev ?? -1) < m.rev) out.set(m.project, m);
  return [...out.values()];
}

// withMuted is marks as they will be once the user's word got through.
export const withMuted = (
  marks: Marks,
  projects: string[],
  muted: boolean,
): Marks =>
  new Map([
    ...marks,
    ...projects.map(
      (project) =>
        [project, { rev: 0, ...marks.get(project), project, muted }] as const,
    ),
  ]);

// markKeys says, by placeKey, what each place goes by on all devices: its repository, else its own place alone, for a
// folder of the same name elsewhere may be another. One the user put with another goes by that. self is what this device
// is called among the others. riftd goes by the same rules (markKey in internal/tasks/projectmarks.go): change both.
export function markKeys(places: Place[], self: string): Map<string, string> {
  const target = putWith(places, self);
  const out = new Map<string, string>();
  for (const p of places) {
    let at = p;
    for (let next = target(at); next; next = target(at)) at = next;
    const repo = at.project?.repo;
    out.set(
      placeKey(p.device, p.path),
      repo && at.project?.group?.mode !== 'alone'
        ? `repo:${repo}#${at.project?.repo_dir ?? ''}`
        : placeKey(at.device || self, at.path),
    );
  }
  return out;
}

// mutedPlaces are the places, by placeKey, the user wants to hear nothing of: as they said on any device, else as this
// client has it for itself, from before devices told each other.
export function mutedPlaces(
  keys: ReadonlyMap<string, string>,
  marks: Marks,
  own: ReadonlySet<string>,
): Set<string> {
  const out = new Set(own);
  for (const [place, project] of keys) {
    const muted = marks.get(project)?.muted;
    if (muted === true) out.add(place);
    if (muted === false) out.delete(place);
  }
  return out;
}

// keysOf are what these places go by, each once.
export const keysOf = (
  places: { device: string; path: string }[],
  keys: ReadonlyMap<string, string>,
): string[] => [
  ...new Set(places.flatMap((p) => keys.get(placeKey(p.device, p.path)) ?? [])),
];

type Listed = Record<string, ListedProject[] | undefined>;

// withNames gives the projects of devices that are off the names they got meanwhile.
export function withNames<T extends Listed>(
  projects: T,
  marks: Marks,
  self: string,
  online: (device: string) => boolean,
): T {
  if (![...marks.values()].some((m) => m.name !== undefined)) return projects;
  const keys = markKeys(placesOf([], projects), self);
  return Object.fromEntries(
    Object.entries(projects).map(([device, list]) => [
      device,
      online(device)
        ? list
        : list?.map((p) => {
            const name = marks.get(
              keys.get(placeKey(device, p.path)) ?? '',
            )?.name;
            return name === undefined
              ? p
              : { ...p, name: name || dirName(p.path) };
          }),
    ]),
  ) as T;
}

// sharers are the user's own devices that are there and know of such settings.
export const sharers = (devices: Device[]): string[] =>
  ownMachines(devices)
    .filter((d) => d.online && !d.local && d.info.shares_projects)
    .map((d) => d.info.device_id);
