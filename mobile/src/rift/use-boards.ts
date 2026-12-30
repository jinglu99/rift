import { type Boards, inTurn, type Thing, withTodo } from '@shared/board';
import { ownMachines } from '@shared/devices';
import { type Ended, withEnded } from '@shared/ended';
import { routes } from '@shared/routes';
import type { Device, Todo, TodoList } from '@shared/types';
import { useCallback, useEffect, useRef, useState } from 'react';

import type { RiftClient } from './client';

// useBoards keeps the boards of the user's own devices. One is read when its device comes online and whenever that says
// that it changed; moved counts up with each change. putTodo takes in what a device answered to a change of a thing that
// was so. failed says why the last reading of one came to nothing, and ended is what the user ended unchecked since the
// app began.
export function useBoards(
  client: RiftClient | null,
  devices: Device[] | null,
  moved: Record<string, number>,
): {
  boards: Boards;
  failed: Record<string, string>;
  ended: Ended;
  putTodo: (device: string, t: Todo, was?: Thing) => void;
} {
  const [boards, setBoards] = useState<Boards>({});
  const [failed, setFailed] = useState<Record<string, string>>({});
  const [ended, setEnded] = useState<Ended>({});
  const asked = useRef<Record<string, number>>({});
  const [ask] = useState(inTurn);
  const read = useCallback(
    (device: string) => {
      const last = ask(device);
      const came = (why: string) =>
        setFailed((f) =>
          (f[device] ?? '') === why ? f : { ...f, [device]: why },
        );
      return client?.run<TodoList>(routes.todos(device)).then(
        (list) => {
          if (!last()) return;
          setBoards((b) => ({ ...b, [device]: list }));
          came('');
        },
        (e: unknown) => {
          if (last()) came(e instanceof Error ? e.message : String(e));
        },
      );
    },
    [ask, client],
  );
  const putTodo = useCallback(
    (device: string, t: Todo, was?: Thing) => {
      if (was) setEnded((e) => withEnded(e, was, t));
      setBoards((b) => ({ ...b, [device]: withTodo(b[device], t) }));
      // What was asked before may not know of it yet.
      void read(device);
    },
    [read],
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
  return { boards, failed, ended, putTodo };
}
