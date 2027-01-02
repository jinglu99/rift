import AsyncStorage from '@react-native-async-storage/async-storage';
import { type Boards, inTurn } from '@shared/board';
import { ownMachines } from '@shared/devices';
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
} from '@shared/lastworks';
import { routes } from '@shared/routes';
import type { DeviceTask } from '@shared/state';
import type { Device, Work, WorkList, WorkRef } from '@shared/types';
import { type HereWork, worksHere } from '@shared/workview';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { AppState } from 'react-native';

import type { RiftClient } from './client';

export type Works = {
  // As each device last said, and all of them together with how their tasks stand.
  seen: SeenWorks;
  list: HereWork[];
  // All devices that keep works and are there have told of them, or could not.
  read: boolean;
  // Whether the work of something cannot be known of now, so that it is listed without.
  lost(t: { device: string; work?: WorkRef }): boolean;
  // Those that were put away, once loadArchived was called.
  archived: HereWork[];
  // Takes in what a device answered to a change.
  put(device: string, w: Work): void;
  again(device: string): void;
  // Drops those of devices that left the account.
  forget(devices: string[]): void;
  loadArchived(): void;
};

// useWorks keeps the works of the user's own devices that have any (decision 0296). Those of one are read when it comes
// online and whenever it says that they changed, and again after a while when that failed (decision 0297); while it is away
// they are there as last seen, also after the next start.
export function useWorks(p: {
  client: RiftClient | null;
  devices: Device[] | null;
  // Counts up with each change.
  moved: Record<string, number>;
  // undefined until known, '' when nobody is logged in: that deletes what is kept.
  user: string | undefined;
  boards: Boards;
  tasks: Record<string, DeviceTask>;
}): Works {
  const { client, devices, moved, user, boards } = p;
  const [keeper] = useState(() => new WorkKeeper(AsyncStorage));
  const [seen, setSeen] = useState<SeenWorks>({});
  const [old, setOld] = useState<SeenWorks>({});
  const [ask] = useState(inTurn);
  const [retry] = useState(() => new Retry());
  useEffect(() => () => retry.stop(), [retry, client]);
  // Those that can be asked now; one that went is asked when it is back.
  const there = useRef<string[]>([]);
  const whose = useRef<string>(undefined);
  // Counts up with each account, so that nothing one asked for comes in for the next.
  const turn = useRef(0);
  const again = useCallback(
    (device: string) => {
      const last = ask(device);
      const at = turn.current;
      const now = () => last() && at === turn.current;
      client?.run<WorkList>(routes.works(device)).then(
        (list) => {
          if (!now()) return;
          retry.came(device);
          setSeen((s) => tookWorks(s, device, list));
        },
        () => {
          if (!now() || !there.current.includes(device)) return;
          setSeen((s) => missedWorks(s, device));
          retry.failed(
            device,
            () => there.current.includes(device) && again(device),
          );
        },
      );
    },
    [ask, client, retry],
  );
  const put = useCallback(
    (device: string, w: Work) => {
      setSeen((s) => tookWork(s, device, w));
      again(device);
    },
    [again],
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
  // Timers stop in the background, and the system may end the app there.
  useEffect(() => {
    const sub = AppState.addEventListener('change', (a) => {
      if (a === 'background') keeper.flush();
    });
    return () => sub.remove();
  }, [keeper]);

  const has = useMemo(
    () =>
      ownMachines(devices ?? [])
        .filter((d) => d.online && d.info.keeps_works)
        .map((d) => d.info.device_id),
    [devices],
  );
  useEffect(() => {
    if (!devices) return;
    setSeen((s) =>
      forgotWorks(
        wentAway(s, (d) => has.includes(d)),
        // One that is there and keeps none was put back to an older version, or is not the user's own.
        devices
          .filter((d) => d.online && !has.includes(d.info.device_id))
          .map((d) => d.info.device_id),
      ),
    );
  }, [devices, has]);

  useEffect(() => {
    there.current = client ? has : [];
    if (!client) return;
    const at: Record<string, number> = {};
    for (const device of has) {
      at[device] = moved[device] ?? 0;
      if (asked.current[device] !== at[device]) again(device);
    }
    asked.current = at;
    // Another account has everything read again.
  }, [client, has, moved, again, user]);

  const loadArchived = useCallback(() => {
    for (const device of has)
      client?.run<WorkList>(routes.works(device, true)).then(
        ({ works }) =>
          setOld((s) =>
            tookWorks(s, device, {
              works: works.filter((w) => w.archived_at),
            }),
          ),
        () => {},
      );
  }, [client, has]);

  const tasks = useMemo(() => Object.values(p.tasks), [p.tasks]);
  const online = useCallback(
    (id: string) => !!devices?.some((d) => d.info.device_id === id && d.online),
    [devices],
  );
  const list = useMemo(
    () => worksHere({ seen, boards, tasks, online }),
    [seen, boards, tasks, online],
  );
  const known = !!devices;
  const lost = useMemo(
    () => lostWorks({ seen, has: known ? has : undefined, self: '' }),
    [seen, known, has],
  );
  const forget = useCallback((gone: string[]) => {
    setSeen((s) => forgotWorks(s, gone));
    setOld((s) => forgotWorks(s, gone));
  }, []);
  const archived = useMemo(
    () => worksHere({ seen: old, boards, tasks, online }),
    [old, boards, tasks, online],
  );
  const read = has.every((d) => !!seen[d]?.live || !!seen[d]?.missed);
  return useMemo(
    () => ({
      seen,
      list,
      read,
      lost,
      archived,
      put,
      again,
      forget,
      loadArchived,
    }),
    [seen, list, read, lost, archived, put, again, forget, loadArchived],
  );
}
