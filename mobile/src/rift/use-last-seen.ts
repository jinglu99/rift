import AsyncStorage from '@react-native-async-storage/async-storage';
import {
  departed,
  Keeper,
  type LastSeen,
  pack,
  unlisted,
} from '@shared/lastseen';
import type { ListedProject } from '@shared/projects';
import type { Action, DeviceTask } from '@shared/state';
import type { Device, Project } from '@shared/types';
import { type Dispatch, useEffect, useMemo, useRef, useState } from 'react';
import { AppState } from 'react-native';

import type { RiftClient } from './client';

const nothing: Pick<LastSeen, 'names' | 'projects'> = {
  names: {},
  projects: {},
};

// useLastSeen brings back what the phone last saw of each device, for as long as that is offline, and keeps it up to
// date for the next start (decision 0130). It returns the devices' names from last time, and the projects of every
// device, as it listed them or as last seen.
export function useLastSeen(p: {
  // undefined until known, '' when nobody is logged in: that deletes the list.
  user: string | undefined;
  client: RiftClient | null;
  serverOnline: boolean;
  devices: Device[] | null;
  tasks: Record<string, DeviceTask>;
  projects: Record<string, Project[]>;
  deviceName(device: string): string;
  called(task: string): string | undefined;
  unchecked(task: string): boolean | undefined;
  dispatch: Dispatch<Action>;
  // What else is known of devices, by their id.
  boards: Record<string, unknown>;
  works: Record<string, unknown>;
  // Drops the projects, boards and works of devices that left the account.
  forget(devices: string[]): void;
}): {
  names: Record<string, string>;
  listed: Record<string, ListedProject[]>;
} {
  const { user, client, serverOnline, devices, tasks, projects } = p;
  const { dispatch, forget } = p;
  const [keeper] = useState(() => new Keeper(AsyncStorage));
  const [last, setLast] = useState(nothing);
  const listed = useMemo(
    () => ({ ...last.projects, ...projects }),
    [last, projects],
  );

  useEffect(() => {
    if (user === undefined) return;
    let live = true;
    void keeper.open(user).then((seen) => {
      if (!live) return;
      setLast(seen ?? nothing);
      if (seen) dispatch({ type: 'restore', tasks: seen.tasks });
    });
    return () => {
      live = false;
    };
  }, [keeper, user, dispatch]);

  const now = useRef({ ...p, listed });
  now.current = { ...p, listed };
  useEffect(() => {
    keeper.changed((who) => {
      const { tasks, listed, deviceName, called, unchecked } = now.current;
      return pack(
        who,
        Object.values(tasks),
        listed,
        deviceName,
        called,
        unchecked,
      );
    });
  }, [keeper, user, tasks, listed]);
  // Timers stop in the background, and the system may end the app there.
  useEffect(() => {
    const sub = AppState.addEventListener('change', (a) => {
      if (a === 'background') keeper.flush();
    });
    return () => sub.remove();
  }, [keeper]);

  // The list of devices can be short right after the start, so rift-server is asked before anything is forgotten.
  const { boards, works } = p;
  const missing = useMemo(
    () =>
      devices
        ? unlisted(tasks, { ...listed, ...boards, ...works }, devices)
            .sort()
            .join(',')
        : '',
    [devices, tasks, listed, boards, works],
  );
  useEffect(() => {
    if (!client || !serverOnline || !missing) return;
    let live = true;
    client.accessibleDevices().then(
      (known) => {
        if (!live) return;
        const left = departed(missing.split(','), known);
        for (const device of left) dispatch({ type: 'forget', device });
        forget(left);
        setLast((l) => ({
          names: l.names,
          projects: Object.fromEntries(
            Object.entries(l.projects).filter(([id]) => !left.includes(id)),
          ),
        }));
      },
      () => {},
    );
    return () => {
      live = false;
    };
  }, [client, serverOnline, missing, dispatch, forget]);

  return { names: last.names, listed };
}
