import type { Device, Project } from '@shared/types';
import { useCallback, useEffect, useReducer, useRef, useState } from 'react';
import { AppState } from 'react-native';

import type { RiftClient } from './client';

export type Projects = {
  // Per device, as it listed them itself; missing while it has not, or its riftd is too old to.
  projects: Record<string, Project[]>;
  reload(device: string): void;
  // For devices that left the account.
  forget(devices: string[]): void;
};

const none: Record<string, Project[]> = {};

// Reads the projects of every online device when it comes online, and again when the app is back in the foreground:
// names and groups may have been changed elsewhere meanwhile. A device that does not answer keeps what it said last.
export function useProjects(
  client: RiftClient | null,
  devices: Device[] | null,
): Projects {
  const [projects, setProjects] = useState(none);
  // Counts logins: an answer to one account is not for the next.
  const login = useRef(0);
  const reload = useCallback(
    (device: string) => {
      const asked = login.current;
      client?.projects(device).then(
        (list) => {
          if (asked === login.current)
            setProjects((p) => ({ ...p, [device]: list }));
        },
        () => {},
      );
    },
    [client],
  );
  const forget = useCallback(
    (left: string[]) =>
      setProjects((p) =>
        Object.fromEntries(
          Object.entries(p).filter(([id]) => !left.includes(id)),
        ),
      ),
    [],
  );
  useEffect(() => {
    if (!client) setProjects(none);
    return () => {
      login.current++;
    };
  }, [client]);
  const [back, cameBack] = useReducer((n: number) => n + 1, 0);
  useEffect(() => {
    const sub = AppState.addEventListener('change', (a) => {
      if (a === 'active') cameBack();
    });
    return () => sub.remove();
  }, []);
  const online = (devices ?? [])
    .filter((d) => d.online && !d.local)
    .map((d) => d.info.device_id)
    .sort()
    .join(',');
  useEffect(() => {
    if (online) for (const id of online.split(',')) reload(id);
  }, [online, reload, back]);
  return { projects, reload, forget };
}
