import { inTurn } from '@shared/board';
import { ownMachines } from '@shared/devices';
import {
  keysOf,
  markKeys,
  type Marks,
  marksOf,
  mutedPlaces,
  noMarks,
  withMuted,
  withNames,
} from '@shared/projectmarks';
import type { ListedProject } from '@shared/projects';
import { type Place, placeKey, placesOf } from '@shared/sameproject';
import { type Route, routes } from '@shared/routes';
import type { DeviceTask } from '@shared/state';
import type { Device, ProjectMarkView } from '@shared/types';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import type { RiftClient } from './client';
import { mutedProjects } from './marks';

export type ProjectMarks = {
  // The projects of every device, those of devices that are off under the names they got meanwhile.
  projects: Record<string, ListedProject[]>;
  // The places, by placeKey, the user wants to hear nothing of, and what each place goes by on all devices.
  muted: ReadonlySet<string>;
  markKeys: ReadonlyMap<string, string>;
  mute(places: Pick<Place, 'device' | 'path'>[], on: boolean): void;
};

// useMarks keeps what the user set for projects on all of their devices, which the node in the app has a copy of
// (decision 0270). A device is asked again when it comes online and when it says that something changed there; its
// projects are read again too, for their names.
export function useMarks(p: {
  client: RiftClient | null;
  devices: Device[] | null;
  tasks: Record<string, DeviceTask>;
  listed: Record<string, ListedProject[]>;
  // Counts up with each change, from the shared state.
  marked: Record<string, number>;
  online: (device: string) => boolean;
  reload: (device: string) => void;
}): ProjectMarks {
  const { client, devices, tasks, listed, marked, online, reload } = p;
  const [marks, setMarks] = useState<Marks>(noMarks);
  // From before devices told each other, and for devices that still do not.
  const own = mutedProjects.useAll();
  const [ask] = useState(inTurn);
  const run = useCallback(
    (route: Route) => {
      const last = ask('');
      client?.run<ProjectMarkView[]>(route).then(
        (list) => {
          if (last()) setMarks(marksOf(list));
        },
        () => {},
      );
    },
    [ask, client],
  );
  useEffect(() => {
    if (client) run(routes.projectMarks(''));
    else setMarks(noMarks);
  }, [client, run]);

  const there = ownMachines(devices ?? [])
    .filter((d) => d.online && d.info.shares_projects)
    .map((d) => d.info.device_id)
    .sort()
    .join(',');
  const asked = useRef<Record<string, number>>({});
  useEffect(() => {
    const now: Record<string, number> = {};
    for (const id of there.split(',').filter(Boolean)) {
      now[id] = marked[id] ?? 0;
      if (asked.current[id] === now[id]) continue;
      run(routes.projectMarks('', id));
      if (asked.current[id] !== undefined) reload(id);
    }
    asked.current = now;
  }, [there, marked, run, reload]);

  const projects = useMemo(
    // The phone itself has no projects.
    () => withNames(listed, marks, '', online),
    [listed, marks, online],
  );
  const keys = useMemo(
    () => markKeys(placesOf(Object.values(tasks), listed), ''),
    [tasks, listed],
  );
  const muted = useMemo(
    () => mutedPlaces(keys, marks, own),
    [keys, marks, own],
  );
  const mute = useCallback(
    (places: Pick<Place, 'device' | 'path'>[], on: boolean) => {
      mutedProjects.set(
        places.map((x) => placeKey(x.device, x.path)),
        on,
      );
      const of = keysOf(places, keys);
      setMarks((c) => withMuted(c, of, on));
      run(routes.muteProjects('', { projects: of, muted: on }));
    },
    [keys, run],
  );
  return { projects, muted, markKeys: keys, mute };
}
