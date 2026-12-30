import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { askWhen, bossesOf, type DeviceCategories } from '../../shared/bosses';
import { ownMachines } from '../../shared/devices';
import type { DeviceTask } from '../../shared/state';
import type { Category, Device } from '../../shared/types';
import { isWeb } from './platform';

const LIMIT_AGAIN = 10_000;

// useBosses keeps the categories of the user's own devices, and the bosses there are. They are read when a device comes
// online and when a boss appears, goes or is called something else; settings hands over what it changed.
export function useBosses(p: {
  connected: boolean;
  tasks: DeviceTask[];
  devices: Device[];
  order: string[];
  deviceOnline: (device: string) => boolean;
  now: Date;
  // The task that is looked at.
  open?: DeviceTask;
}) {
  const { connected, tasks, devices, order, deviceOnline, now } = p;
  const [categories, setCategories] = useState<DeviceCategories>({});
  const put = useCallback(
    (device: string, list: Category[]) =>
      // Settings asks again and again; what is the same must not have everything drawn anew.
      setCategories((c) =>
        JSON.stringify(c[device]) === JSON.stringify(list)
          ? c
          : { ...c, [device]: list },
      ),
    [],
  );
  const marks = useMemo(() => {
    const here = isWeb() ? [] : [''];
    const others = ownMachines(devices)
      .filter((d) => d.online && !d.local)
      .map((d) => d.info.device_id);
    return askWhen(connected ? [...here, ...others] : [], tasks);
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
  // What is open may be held to a limit on models (decision 0268), which can change on any device and comes with no
  // notice; a task it stops changes its status.
  const { open } = p;
  const held = connected && !!open?.kept_by?.length;
  const [at, status] = [open?.device ?? '', open?.status];
  useEffect(() => {
    if (!held) return;
    const read = () =>
      void window.rift.categories(at).then((r) => r.ok && put(at, r.data));
    read();
    const t = setInterval(read, LIMIT_AGAIN);
    return () => clearInterval(t);
  }, [held, at, status, put]);
  const bosses = useMemo(
    () => bossesOf({ tasks, categories, order, online: deviceOnline, now }),
    [tasks, categories, order, deviceOnline, now],
  );
  return { bosses, categories, put };
}
