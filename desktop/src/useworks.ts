import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { type Boards, inTurn } from '../../shared/board';
import { ownMachines } from '../../shared/devices';
import {
  forgotWorks,
  packWorks,
  type SeenWorks,
  tookWork,
  tookWorks,
  wentAway,
  WorkKeeper,
} from '../../shared/lastworks';
import type { DeviceTask } from '../../shared/state';
import type { Device, Work } from '../../shared/types';
import { type HereWork, worksHere } from '../../shared/workview';
import { isWeb } from './platform';

// useWorks keeps the works of the user's own devices that have any (decision 0296). Those of one are read when it comes
// online and whenever it says that they changed; put takes in what one answered to a change. While a device is away they
// are there as last seen; on the web only until the page goes.
export function useWorks(p: {
  connected: boolean;
  devices: Device[];
  // This device keeps works; the list of devices may come later than that is known.
  keeps: boolean;
  // Counts up with each change, from the shared state.
  moved: Record<string, number>;
  // undefined until the account is known, '' when nobody is logged in: that deletes what is kept.
  user: string | undefined;
  boards: Boards;
  tasks: DeviceTask[];
}): {
  seen: SeenWorks;
  works: HereWork[];
  // All devices that keep works and are there have told of them.
  read: boolean;
  put: (device: string, w: Work) => void;
  again: (device: string) => void;
  // Those that were put away, once load was called.
  archived: HereWork[];
  loadArchived: () => void;
} {
  const { connected, devices, keeps, moved, user, boards, tasks } = p;
  const [keeper] = useState(
    () => new WorkKeeper(isWeb() ? null : window.localStorage),
  );
  const [seen, setSeen] = useState<SeenWorks>({});
  const [ask] = useState(inTurn);
  const load = useCallback(
    async (device: string) => {
      const last = ask(device);
      const r = await window.rift.works(device);
      if (last() && r.ok) setSeen((s) => tookWorks(s, device, r.data));
      // Otherwise it is asked again with the next change, or when it is back.
    },
    [ask],
  );
  const put = useCallback(
    (device: string, w: Work) => {
      setSeen((s) => tookWork(s, device, w));
      void load(device);
    },
    [load],
  );

  useEffect(() => {
    if (user === undefined) return;
    void keeper
      .open(user)
      .then((kept) => kept && setSeen((s) => ({ ...kept, ...s })));
  }, [keeper, user]);
  useEffect(
    () => keeper.changed((who) => packWorks(who, seen)),
    [keeper, seen],
  );
  useEffect(() => {
    const flush = () => keeper.flush();
    window.addEventListener('pagehide', flush);
    return () => window.removeEventListener('pagehide', flush);
  }, [keeper]);

  const has = useMemo(
    () => [
      ...(keeps && !isWeb() ? [''] : []),
      ...ownMachines(devices)
        .filter((d) => d.online && !d.local && d.info.keeps_works)
        .map((d) => d.info.device_id),
    ],
    [devices, keeps],
  );
  useEffect(() => {
    if (devices.length === 0) return;
    setSeen((s) => wentAway(s, (d) => d === '' || has.includes(d)));
    // One that is there and keeps none was put back to an older version, or is not the user's own.
    setSeen((s) =>
      forgotWorks(
        s,
        devices
          .filter(
            (d) => d.online && !has.includes(d.local ? '' : d.info.device_id),
          )
          .map((d) => (d.local ? '' : d.info.device_id)),
      ),
    );
  }, [devices, has]);

  const asked = useRef<Record<string, number>>({});
  useEffect(() => {
    if (!connected) return;
    const at: Record<string, number> = {};
    for (const device of has) {
      at[device] = moved[device] ?? 0;
      if (asked.current[device] !== at[device]) void load(device);
    }
    asked.current = at;
  }, [connected, has, moved, load]);

  const works = useMemo(
    () => worksHere({ seen, boards, tasks }),
    [seen, boards, tasks],
  );
  const [old, setOld] = useState<SeenWorks>({});
  const loadArchived = useCallback(() => {
    for (const device of has)
      void window.rift.works(device, true).then((r) => {
        if (!r.ok) return;
        const works = r.data.works.filter((w) => w.archived_at);
        setOld((s) => tookWorks(s, device, { works }));
      });
  }, [has]);
  const archived = useMemo(
    () => worksHere({ seen: old, boards, tasks }),
    [old, boards, tasks],
  );
  return {
    seen,
    works,
    read: has.every((d) => !!seen[d]?.live),
    put,
    again: (device) => void load(device),
    archived,
    loadArchived,
  };
}
