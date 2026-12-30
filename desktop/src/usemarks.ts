import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { inTurn } from '../../shared/board';
import { loadMuted, setMuted } from '../../shared/notify';
import {
  keysOf,
  markKeys,
  type Marks,
  marksOf,
  mutedPlaces,
  noMarks,
  sharers,
  withMuted,
  withNames,
} from '../../shared/projectmarks';
import type { ListedProject } from '../../shared/projects';
import { type Place, placeKey, placesOf } from '../../shared/sameproject';
import type { DeviceTask } from '../../shared/state';
import type { Device } from '../../shared/types';
import { isWeb } from './platform';

type Listed = Record<string, ListedProject[]>;

// useMarks keeps what the user set for projects on all of their devices (decision 0272). It reads that again whenever a
// device says that it changed, has reload read the names of the projects there, and gives those of devices that are off
// the names they got meanwhile.
export function useMarks(p: {
  connected: boolean;
  devices: Device[];
  tasks: DeviceTask[];
  known: Listed;
  self: string;
  // Counts up with each change, from the shared state.
  marked: Record<string, number>;
  online: (device: string) => boolean;
  reload: (device: string) => Promise<unknown>;
}): {
  listed: Listed;
  muted: ReadonlySet<string>;
  mute: (places: { device: string; path: string }[], on: boolean) => void;
} {
  const { connected, devices, tasks, known, self, marked, online, reload } = p;
  const [marks, setMarks] = useState<Marks>(noMarks);
  // From before devices told each other, and for devices that still do not.
  const [own, setOwn] = useState(() => loadMuted(window.localStorage));
  const [ask] = useState(inTurn);
  const read = useCallback(async () => {
    const last = ask('');
    const r = await window.rift.projectMarks();
    if (r.ok && last()) setMarks(marksOf(r.data));
  }, [ask]);

  // A browser has nobody of its own to ask, only those that are there.
  const from = isWeb() ? sharers(devices).join(',') : '';
  useEffect(() => {
    if (connected && (!isWeb() || from)) void read();
  }, [connected, from, read]);
  const seen = useRef(marked);
  useEffect(() => {
    const moved = Object.keys(marked).filter(
      (d) => (seen.current[d] ?? 0) !== marked[d],
    );
    seen.current = marked;
    if (!moved.length) return;
    void read();
    for (const device of moved) void reload(device);
  }, [marked, read, reload]);

  const listed = useMemo(
    () => withNames(known, marks, self, online),
    [known, marks, self, online],
  );
  const places = useMemo(() => placesOf(tasks, known), [tasks, known]);
  const keys = useMemo(() => markKeys(places, self), [places, self]);
  const muted = useMemo(
    () => mutedPlaces(keys, marks, own),
    [keys, marks, own],
  );
  const mute = (on: Pick<Place, 'device' | 'path'>[], m: boolean) => {
    setOwn((c) =>
      on.reduce(
        (all, x) =>
          setMuted(window.localStorage, all, placeKey(x.device, x.path), m),
        c,
      ),
    );
    const projects = keysOf(on, keys);
    setMarks((c) => withMuted(c, projects, m));
    const last = ask('');
    void window.rift.muteProjects({ projects, muted: m }).then((r) => {
      if (r.ok && last()) setMarks(marksOf(r.data));
    });
  };
  return { listed, muted, mute };
}
