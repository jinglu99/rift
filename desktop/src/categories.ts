import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { bossesOf, type DeviceCategories } from '../../shared/bosses';
import { ownMachines } from '../../shared/devices';
import type { DeviceTask } from '../../shared/state';
import type { Category, Device } from '../../shared/types';
import { isWeb } from './platform';

// useBosses keeps the categories of the user's own devices, and the bosses there are. They are read when a device comes
// online and when a boss appears, goes or is called something else; settings hands over what it changed.
export function useBosses(p: {
  connected: boolean;
  tasks: DeviceTask[];
  devices: Device[];
  order: string[];
  deviceOnline: (device: string) => boolean;
  now: Date;
}) {
  const { connected, tasks, devices, order, deviceOnline, now } = p;
  const [categories, setCategories] = useState<DeviceCategories>({});
  const put = useCallback(
    (device: string, list: Category[]) =>
      setCategories((c) => ({ ...c, [device]: list })),
    [],
  );
  const marks = useMemo(() => {
    const out: Record<string, string> = {};
    if (!connected) return out;
    if (!isWeb()) out[''] = '';
    for (const d of ownMachines(devices))
      if (d.online && !d.local) out[d.info.device_id] = '';
    for (const t of tasks)
      if (t.role === 'boss' && t.device in out)
        out[t.device] += `${t.id} ${t.archived ? '-' : t.title}\n`;
    return out;
  }, [connected, devices, tasks]);
  // What each device was last asked for; a device that went offline is asked again when it is back.
  const asked = useRef<Record<string, string>>({});
  useEffect(() => {
    for (const [device, mark] of Object.entries(marks)) {
      if (asked.current[device] === mark) continue;
      void window.rift
        .categories(device)
        .then((r) => r.ok && put(device, r.data));
    }
    asked.current = marks;
  }, [marks, put]);
  const bosses = useMemo(
    () => bossesOf({ tasks, categories, order, online: deviceOnline, now }),
    [tasks, categories, order, deviceOnline, now],
  );
  return { bosses, put };
}
