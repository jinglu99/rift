import { useEffect, useRef, useState } from 'react';
import { type LastSeen, pack, unpack } from '../../shared/lastseen';
import type { DeviceTask } from '../../shared/state';
import type { Device, Project } from '../../shared/types';
import { isWeb } from './platform';

export const LAST_SEEN_KEY = 'rift.lastseen';
const saveEvery = 2_000;

type Projects = Record<string, Project[]>;

// useLastSeen brings back what this desktop last saw of the account's other devices, for as long as they are offline,
// and keeps it up to date for the next start. The web keeps nothing: it may be open on somebody else's computer
// (decision 0130). It returns the devices' names from last time.
export function useLastSeen(p: {
  // undefined until the account is known, '' when nobody is logged in.
  user: string | undefined;
  tasks: Record<string, DeviceTask>;
  projects: Projects;
  deviceName: (device: string) => string;
  onRestore: (seen: LastSeen) => void;
}): Record<string, string> {
  const { user, tasks, projects } = p;
  const [names, setNames] = useState<Record<string, string>>({});
  // Whose list has been read back: saving before that would replace it with what is known so far.
  const [reader, setReader] = useState('');
  useEffect(() => {
    if (isWeb() || user === undefined) return;
    const seen = user ? unpack(read(), user) : null;
    if (seen) {
      setNames(seen.names);
      p.onRestore(seen);
    }
    if (!user) window.localStorage.removeItem(LAST_SEEN_KEY);
    setReader(user);
    // oxlint-disable-next-line react-hooks/exhaustive-deps -- once per account
  }, [user]);

  const save = useRef(() => {});
  save.current = () =>
    write(pack(reader, Object.values(tasks), projects, p.deviceName));
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => {
    if (!reader) return;
    timer.current ??= setTimeout(() => {
      timer.current = undefined;
      save.current();
    }, saveEvery);
  }, [reader, tasks, projects]);
  return names;
}

function read(): string | null {
  try {
    return window.localStorage.getItem(LAST_SEEN_KEY);
  } catch {
    return null;
  }
}

function write(raw: string) {
  try {
    if (raw !== read()) window.localStorage.setItem(LAST_SEEN_KEY, raw);
  } catch {
    // The list still shows for this session when storage is full or unavailable.
  }
}

// unlisted names the other devices something is kept of that the device list does not have: they left the account, or
// the list is not complete yet.
export function unlisted(
  tasks: Record<string, DeviceTask>,
  projects: Projects,
  devices: Device[],
): string[] {
  const ids = new Set(Object.values(tasks).map((t) => t.device));
  for (const id of Object.keys(projects)) ids.add(id);
  ids.delete('');
  for (const d of devices) ids.delete(d.info.device_id);
  return [...ids];
}
