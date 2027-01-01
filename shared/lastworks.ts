import { Kept, type Store } from './lastseen';
import type { Work, WorkList } from './types';

// The works of the user's own devices as this client last read them (decision 0296). While a device is away they show as
// they were, also after the next start, except on the web (decision 0279); nothing can be done about them then.
export type SeenWorks = Record<
  string,
  {
    list: WorkList;
    // The device has said so since it came online.
    live: boolean;
  }
>;

// filled has every list there, as riftd leaves out what is empty in some of them.
const filled = (w: Work): Work => ({
  ...w,
  places: w.places ?? [],
  tasks: (w.tasks ?? []).map((t) => ({ ...t, changes: t.changes ?? [] })),
  record: {
    ...w.record,
    decided: w.record?.decided ?? [],
    order: w.record?.order ?? [],
  },
});

export const tookWorks = (
  seen: SeenWorks,
  device: string,
  list: WorkList,
): SeenWorks => ({
  ...seen,
  [device]: {
    list: { ...list, works: (list.works ?? []).map(filled) },
    live: true,
  },
});

// tookWork is after a device answered a change with how the work is now; one that is put away is in no list.
export function tookWork(seen: SeenWorks, device: string, w: Work): SeenWorks {
  const was = seen[device];
  const old = was?.list.works.find((x) => x.id === w.id);
  if (!was || !old || old.version > w.version) return seen;
  const works = was.list.works.flatMap((x) =>
    x !== old ? [x] : w.archived_at ? [] : [filled(w)],
  );
  return { ...seen, [device]: { ...was, list: { ...was.list, works } } };
}

// wentAway marks what devices that are not online any more had said.
export function wentAway(
  seen: SeenWorks,
  online: (device: string) => boolean,
): SeenWorks {
  const gone = Object.keys(seen).filter((d) => !online(d) && seen[d].live);
  if (gone.length === 0) return seen;
  return Object.fromEntries(
    Object.entries(seen).map(([d, x]) => [
      d,
      gone.includes(d) ? { ...x, live: false } : x,
    ]),
  );
}

// forgotWorks is without some devices, such as one that was put back to a version that keeps none.
export const forgotWorks = (seen: SeenWorks, devices: string[]): SeenWorks =>
  devices.some((d) => seen[d])
    ? Object.fromEntries(
        Object.entries(seen).filter(([d]) => !devices.includes(d)),
      )
    : seen;

const KEY = 'rift.lastworks';
const MOST = 50;

type Stored = { user: string; devices: Record<string, Work[]> };

// What was said in conversations stays on its device.
const keptOf = (w: Work): Work => ({
  ...w,
  record: {
    ...w.record,
    decided: w.record.decided.map(({ text, at }) => ({ text, at })),
  },
});

// packWorks turns the works of the other devices ('' is this one) into text to store.
export const packWorks = (user: string, seen: SeenWorks): string =>
  JSON.stringify({
    user,
    devices: Object.fromEntries(
      Object.entries(seen)
        .filter(([d, x]) => d && x.list.works.length > 0)
        .map(([d, x]) => [d, x.list.works.slice(0, MOST).map(keptOf)]),
    ),
  } satisfies Stored);

// unpackWorks reads what packWorks stored; null when there is nothing, it cannot be read, or it is another account's.
export function unpackWorks(
  raw: string | null,
  user: string,
): SeenWorks | null {
  let v: Partial<Stored> | null;
  try {
    v = JSON.parse(raw ?? 'null') as Partial<Stored> | null;
  } catch {
    return null;
  }
  if (v?.user !== user) return null;
  return Object.fromEntries(
    Object.entries(v.devices ?? {})
      .filter(([, works]) => Array.isArray(works))
      .map(([d, works]) => [d, { list: { works }, live: false }]),
  );
}

export class WorkKeeper extends Kept<SeenWorks> {
  constructor(store: Store | null) {
    super(store, KEY, unpackWorks);
  }
}
