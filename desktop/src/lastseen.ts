import { useEffect, useRef, useState } from 'react';
import { Keeper, type LastSeen, pack } from '../../shared/lastseen';
import type { ListedProject } from '../../shared/projects';
import type { DeviceTask } from '../../shared/state';
import { isWeb } from './platform';

type Projects = Record<string, ListedProject[]>;

// useLastSeen brings back what this desktop last saw of the account's other devices, for as long as they are offline,
// and keeps it up to date for the next start. It returns the devices' names from last time.
export function useLastSeen(p: {
  // undefined until the account is known, '' when nobody is logged in.
  user: string | undefined;
  tasks: Record<string, DeviceTask>;
  projects: Projects;
  deviceName: (device: string) => string;
  called: (task: string) => string | undefined;
  unchecked: (task: string) => boolean | undefined;
  onRestore: (seen: LastSeen) => void;
}): Record<string, string> {
  const { user, tasks, projects } = p;
  const [keeper] = useState(
    () => new Keeper(isWeb() ? null : window.localStorage),
  );
  const [names, setNames] = useState<Record<string, string>>({});
  const now = useRef(p);
  now.current = p;
  useEffect(() => {
    if (user === undefined) return;
    void keeper.open(user).then((seen) => {
      if (!seen) return;
      setNames(seen.names);
      now.current.onRestore(seen);
    });
  }, [keeper, user]);
  useEffect(() => {
    keeper.changed((who) => {
      const { tasks, projects, deviceName, called, unchecked } = now.current;
      return pack(
        who,
        Object.values(tasks),
        projects,
        deviceName,
        called,
        unchecked,
      );
    });
  }, [keeper, user, tasks, projects]);
  useEffect(() => {
    const flush = () => keeper.flush();
    window.addEventListener('pagehide', flush);
    return () => window.removeEventListener('pagehide', flush);
  }, [keeper]);
  return names;
}
