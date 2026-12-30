import { type Opened, openedBy, openers } from '@shared/ports';
import { routes } from '@shared/routes';
import type { Device, PortGrants, PortMap } from '@shared/types';
import { useCallback, useEffect, useRef, useState } from 'react';

import { mayConnect } from './pages';
import { useAsk, useRead } from './use-ask';

const OFTEN = 5_000;

// usePortMaps keeps up with the ports of other devices open on this phone; there are none where it cannot open any.
export const usePortMaps = () =>
  useRead<PortMap[]>(mayConnect() ? routes.portMaps() : null, OFTEN);

// useOpened keeps up with what the user's own devices have opened to others.
export function useOpened(devices: Device[] | null, every = OFTEN) {
  const ask = useAsk();
  const asked = JSON.stringify(openers(devices ?? []));
  const [opened, setOpened] = useState<Opened[]>([]);
  const turn = useRef(0);
  const reload = useCallback(async () => {
    const n = ++turn.current;
    const got = await Promise.all(
      (JSON.parse(asked) as ReturnType<typeof openers>).map(async (o) =>
        openedBy(
          o,
          o.away || o.error
            ? null
            : await ask<PortGrants>(routes.portGrants(o.device)),
        ),
      ),
    );
    if (n === turn.current) setOpened(got);
  }, [ask, asked]);
  useEffect(() => {
    void reload();
    const timer = setInterval(() => void reload(), every);
    return () => {
      turn.current++;
      clearInterval(timer);
    };
  }, [reload, every]);
  return { opened, reload };
}
