import { createContext, useCallback, useEffect, useRef, useState } from 'react';
import { type Opened, openedBy, openers } from '../../shared/ports';
import type { Device, PortMap } from '../../shared/types';
import { isWeb } from './platform';

// Opens the list of ports from where one could not be opened for want of room.
export const ShowPorts = createContext<(() => void) | null>(null);

// How often what other devices opened to others is read while the list is shut: only its number is seen then.
const OPENED_SHUT = 60_000;
const OFTEN = 5_000;
// This computer itself is asked, and somebody is looking.
const WATCHED = 2_000;

// usePorts keeps up with the ports of other devices open here and with what the user's devices have opened to others;
// on is false where neither is shown.
export function usePorts(props: {
  on: boolean;
  open: boolean;
  devices: Device[];
}) {
  const { on, open, devices } = props;
  const [maps, setMaps] = useState<PortMap[]>([]);
  const [opened, setOpened] = useState<Opened[]>([]);
  const turn = useRef(0);
  const load = useCallback(async () => {
    if (isWeb()) return;
    const n = ++turn.current;
    const r = await window.rift.portMaps();
    if (r.ok && n === turn.current) setMaps(r.data);
  }, []);
  useEffect(() => {
    if (!on) return;
    void load();
    const t = window.setInterval(() => void load(), open ? WATCHED : OFTEN);
    return () => window.clearInterval(t);
  }, [on, open, load]);

  const asked = JSON.stringify(openers(devices));
  const sharedTurn = useRef(0);
  const loadOpened = useCallback(async () => {
    const n = ++sharedTurn.current;
    const list = JSON.parse(asked) as ReturnType<typeof openers>;
    const got = await Promise.all(
      list.map(async (o) =>
        openedBy(
          o,
          o.away || o.error ? null : await window.rift.portGrants(o.device),
        ),
      ),
    );
    if (n === sharedTurn.current) setOpened(got);
  }, [asked]);
  useEffect(() => {
    if (!on) return;
    void loadOpened();
    const t = window.setInterval(
      () => void loadOpened(),
      open ? OFTEN : OPENED_SHUT,
    );
    return () => window.clearInterval(t);
  }, [on, open, loadOpened]);
  return { maps, opened, load, loadOpened };
}
