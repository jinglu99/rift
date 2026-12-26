import { useCallback, useEffect, useRef, useState } from 'react';
import type { Boards } from '../../shared/board';
import { ownMachines } from '../../shared/devices';
import type { Device } from '../../shared/types';
import { isWeb } from './platform';

// useBoards keeps the boards of the user's own devices. One is read when its device comes online and whenever riftd says
// that it changed.
export function useBoards(p: {
  connected: boolean;
  devices: Device[];
  // Counts up with each change, from the shared state.
  moved: Record<string, number>;
}): Boards {
  const { connected, devices, moved } = p;
  const [boards, setBoards] = useState<Boards>({});
  const asked = useRef<Record<string, number>>({});
  const read = useCallback(async (device: string) => {
    const r = await window.rift.todos(device);
    if (r.ok) setBoards((b) => ({ ...b, [device]: r.data }));
  }, []);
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
  return boards;
}
