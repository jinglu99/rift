import { askWhen, type DeviceCategories } from '@shared/bosses';
import { ownMachines } from '@shared/devices';
import { routes } from '@shared/routes';
import type { DeviceTask } from '@shared/state';
import type { Category, Device } from '@shared/types';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import type { RiftClient } from './client';

// useCategories keeps what the business on each of the user's own devices is sorted into, with its bosses. A device is
// asked when it comes online and when its bosses change; settings hands over what it changed.
export function useCategories(
  client: RiftClient | null,
  devices: Device[] | null,
  tasks: Record<string, DeviceTask>,
) {
  const [categories, setCategories] = useState<DeviceCategories>({});
  const putCategories = useCallback(
    (device: string, list: Category[]) =>
      // Settings asks again and again; what is the same must not have everything drawn anew.
      setCategories((c) =>
        JSON.stringify(c[device]) === JSON.stringify(list)
          ? c
          : { ...c, [device]: list },
      ),
    [],
  );
  const marks = useMemo(
    () =>
      askWhen(
        ownMachines(devices ?? [])
          .filter((d) => d.online)
          .map((d) => d.info.device_id),
        Object.values(tasks),
      ),
    [devices, tasks],
  );
  const asked = useRef<Record<string, string>>({});
  useEffect(() => {
    if (!client) return;
    for (const [device, mark] of Object.entries(marks))
      if (asked.current[device] !== mark)
        client.run<Category[]>(routes.categories(device)).then(
          (list) => putCategories(device, list),
          // An older riftd has none.
          () => {},
        );
    asked.current = marks;
  }, [client, marks, putCategories]);
  return { categories, putCategories };
}
