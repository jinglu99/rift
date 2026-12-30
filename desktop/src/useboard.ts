import { useCallback, useEffect, useRef, useState } from 'react';
import { type Boards, inTurn, type Thing, withTodo } from '../../shared/board';
import { tooOld } from '../../shared/deletion';
import { ownMachines } from '../../shared/devices';
import { type Ended, withEnded } from '../../shared/ended';
import type { Device, Todo } from '../../shared/types';
import { isWeb } from './platform';

// useBoards keeps the boards of the user's own devices. One is read when its device comes online and whenever riftd says
// that it changed; put takes in what a device answered to a change of a thing that was so. failed says why the last reading
// of one came to nothing, and ended is what the user ended unchecked since the app began.
export function useBoards(p: {
  connected: boolean;
  devices: Device[];
  // Counts up with each change, from the shared state.
  moved: Record<string, number>;
}): {
  boards: Boards;
  failed: Record<string, string>;
  ended: Ended;
  put: (device: string, t: Todo, was?: Thing) => void;
} {
  const { connected, devices, moved } = p;
  const [boards, setBoards] = useState<Boards>({});
  const [failed, setFailed] = useState<Record<string, string>>({});
  const [ended, setEnded] = useState<Ended>({});
  const asked = useRef<Record<string, number>>({});
  const [ask] = useState(inTurn);
  const read = useCallback(
    async (device: string) => {
      const last = ask(device);
      const r = await window.rift.todos(device);
      if (!last()) return;
      if (r.ok) setBoards((b) => ({ ...b, [device]: r.data }));
      const why = r.ok ? '' : r.status === 404 && !r.data ? tooOld : r.error;
      setFailed((f) =>
        (f[device] ?? '') === why ? f : { ...f, [device]: why },
      );
    },
    [ask],
  );
  const put = useCallback(
    (device: string, t: Todo, was?: Thing) => {
      if (was) setEnded((e) => withEnded(e, was, t));
      setBoards((b) => ({ ...b, [device]: withTodo(b[device], t) }));
      // What was asked before may not know of it yet.
      void read(device);
    },
    [read],
  );
  useEffect(() => {
    if (!connected) return;
    const here = isWeb() ? [] : [''];
    const others = ownMachines(devices)
      .filter((d) => d.online && !d.local)
      .map((d) => d.info.device_id);
    const now: Record<string, number> = {};
    for (const device of [...here, ...others]) {
      now[device] = moved[device] ?? 0;
      if (asked.current[device] !== now[device]) void read(device);
    }
    asked.current = now;
  }, [connected, devices, moved, read]);
  return { boards, failed, ended, put };
}
