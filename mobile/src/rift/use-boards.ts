import type { Boards } from '@shared/board';
import { ownMachines } from '@shared/devices';
import { routes } from '@shared/routes';
import type { Device, TodoList } from '@shared/types';
import { useCallback, useEffect, useRef, useState } from 'react';

import type { RiftClient } from './client';

// useBoards keeps the boards of the user's own devices. One is read when its device comes online and whenever that says
// that it changed; moved counts up with each change.
export function useBoards(
  client: RiftClient | null,
  devices: Device[] | null,
  moved: Record<string, number>,
): Boards {
  const [boards, setBoards] = useState<Boards>({});
  const asked = useRef<Record<string, number>>({});
  const read = useCallback(
    (device: string) =>
      client?.run<TodoList>(routes.todos(device)).then(
        (list) => setBoards((b) => ({ ...b, [device]: list })),
        // An older riftd has none.
        () => {},
      ),
    [client],
  );
  useEffect(() => {
    if (!client) return;
    const now: Record<string, number> = {};
    for (const d of ownMachines(devices ?? [])) {
      if (!d.online) continue;
      const id = d.info.device_id;
      now[id] = moved[id] ?? 0;
      if (asked.current[id] !== now[id]) void read(id);
    }
    asked.current = now;
  }, [client, devices, moved, read]);
  return boards;
}
