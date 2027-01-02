import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { type Boards, inTurn } from '../../shared/board';
import { ownMachines } from '../../shared/devices';
import {
  forgotWorks,
  lostWorks,
  missedWorks,
  packWorks,
  restoredWorks,
  Retry,
  type SeenWorks,
  tookWork,
  tookWorks,
  wentAway,
  WorkKeeper,
} from '../../shared/lastworks';
import type { DeviceTask } from '../../shared/state';
import type { Device, Work, WorkRef } from '../../shared/types';
import { type HereWork, worksHere } from '../../shared/workview';
import { isWeb } from './platform';

// useWorks keeps the works of the user's own devices that have any (decision 0296). Those of one are read when it comes
// online and whenever it says that they changed, and again after a while when that failed (decision 0297); put takes in what
// one answered to a change. While a device is away they are there as last seen; on the web only until the page goes.
export function useWorks(p: {
  connected: boolean;
  devices: Device[];
  // This device keeps works; the list of devices may come later than that is known.
  keeps: boolean;
  // This device's own id.
  self: string;
  // Counts up with each change, from the shared state.
  moved: Record<string, number>;
  // undefined until the account is known, '' when nobody is logged in: that deletes what is kept.
  user: string | undefined;
  boards: Boards;
  tasks: DeviceTask[];
}): {
  seen: SeenWorks;
  works: HereWork[];
  // All devices that keep works and are there have told of them, or could not.
  read: boolean;
  // Whether the work of something cannot be known of now, so that it is listed without.
  lost: (t: { device: string; work?: WorkRef }) => boolean;
  put: (device: string, w: Work) => void;
  again: (device: string) => void;
  // Drops those of devices that left the account.
  forget: (devices: string[]) => void;
  // Those that were put away, once load was called.
  archived: HereWork[];
  loadArchived: () => void;
} {
  const { connected, devices, keeps, self, moved, user, boards, tasks } = p;
  const [keeper] = useState(
    () => new WorkKeeper(isWeb() ? null : window.localStorage),
  );
  const [seen, setSeen] = useState<SeenWorks>({});
  const [old, setOld] = useState<SeenWorks>({});
  const [ask] = useState(inTurn);
  const [retry] = useState(() => new Retry());
  useEffect(() => () => retry.stop(), [retry]);
  // Those that can be asked now; one that went is asked when it is back.
  const there = useRef<string[]>([]);
  const whose = useRef<string>(undefined);
  // Counts up with each account, so that nothing one asked for comes in for the next.
  const turn = useRef(0);
  const load = useCallback(
    async (device: string) => {
      const last = ask(device);
      const at = turn.current;
      const r = await window.rift.works(device);
      if (!last() || at !== turn.current) return;
      if (r.ok) {
        retry.came(device);
        setSeen((s) => tookWorks(s, device, r.data));
      } else if (there.current.includes(device)) {
        setSeen((s) => missedWorks(s, device));
        retry.failed(
          device,
          () => there.current.includes(device) && void load(device),
        );
      }
    },
    [ask, retry],
  );
  const put = useCallback(
    (device: string, w: Work) => {
      setSeen((s) => tookWork(s, device, w));
      void load(device);
    },
    [load],
  );

  const asked = useRef<Record<string, number>>({});
  useEffect(() => {
    if (user === undefined) return;
    if (whose.current !== undefined && whose.current !== user) {
      setSeen({});
      setOld({});
      turn.current++;
      retry.stop();
      asked.current = {};
    }
    whose.current = user;
    let live = true;
    void keeper
      .open(user)
      .then((kept) => live && kept && setSeen((s) => restoredWorks(s, kept)));
    return () => {
      live = false;
    };
  }, [keeper, user, retry]);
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

  useEffect(() => {
    there.current = connected ? has : [];
    if (!connected) return;
    const at: Record<string, number> = {};
    for (const device of has) {
      at[device] = moved[device] ?? 0;
      if (asked.current[device] !== at[device]) void load(device);
    }
    asked.current = at;
    // Another account has everything read again.
  }, [connected, has, moved, load, user]);

  const online = useCallback(
    (device: string) =>
      device === '' ||
      devices.some((d) => d.info.device_id === device && d.online),
    [devices],
  );
  const works = useMemo(
    () => worksHere({ seen, boards, tasks, online }),
    [seen, boards, tasks, online],
  );
  const known = devices.length > 0;
  const lost = useMemo(
    () => lostWorks({ seen, has: known ? has : undefined, self }),
    [seen, known, has, self],
  );
  const forget = useCallback((gone: string[]) => {
    setSeen((s) => forgotWorks(s, gone));
    setOld((s) => forgotWorks(s, gone));
  }, []);
  const loadArchived = useCallback(() => {
    for (const device of has)
      void window.rift.works(device, true).then((r) => {
        if (!r.ok) return;
        const works = r.data.works.filter((w) => w.archived_at);
        setOld((s) => tookWorks(s, device, { works }));
      });
  }, [has]);
  const archived = useMemo(
    () => worksHere({ seen: old, boards, tasks, online }),
    [old, boards, tasks, online],
  );
  return {
    seen,
    works,
    read: has.every((d) => !!seen[d]?.live || !!seen[d]?.missed),
    lost,
    put,
    again: (device) => void load(device),
    forget,
    archived,
    loadArchived,
  };
}
