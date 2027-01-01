import AsyncStorage from '@react-native-async-storage/async-storage';
import { type Boards, inTurn } from '@shared/board';
import { ownMachines } from '@shared/devices';
import {
  forgotWorks,
  packWorks,
  type SeenWorks,
  tookWork,
  tookWorks,
  wentAway,
  WorkKeeper,
} from '@shared/lastworks';
import { routes } from '@shared/routes';
import type { DeviceTask } from '@shared/state';
import type { Device, Work, WorkList } from '@shared/types';
import { type HereWork, worksHere } from '@shared/workview';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { AppState } from 'react-native';

import type { RiftClient } from './client';

export type Works = {
  // As each device last said, and all of them together with how their tasks stand.
  seen: SeenWorks;
  list: HereWork[];
  // All devices that keep works and are there have told of them.
  read: boolean;
  // Those that were put away, once loadArchived was called.
  archived: HereWork[];
  // Takes in what a device answered to a change.
  put(device: string, w: Work): void;
  again(device: string): void;
  loadArchived(): void;
};

// useWorks keeps the works of the user's own devices that have any (decision 0296). Those of one are read when it comes
// online and whenever it says that they changed; while it is away they are there as last seen, also after the next start.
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
  const again = useCallback(
    (device: string) => {
      const last = ask(device);
      client?.run<WorkList>(routes.works(device)).then(
        (list) => last() && setSeen((s) => tookWorks(s, device, list)),
        // It is asked again with the next change, or when it is back.
        () => {},
      );
    },
    [ask, client],
  );
  const put = useCallback(
    (device: string, w: Work) => {
      setSeen((s) => tookWork(s, device, w));
      again(device);
    },
    [again],
  );

  const whose = useRef<string>(undefined);
  useEffect(() => {
    if (user === undefined) return;
    if (whose.current !== undefined && whose.current !== user) {
      setSeen({});
      setOld({});
    }
    whose.current = user;
    let live = true;
    void keeper
      .open(user)
      .then((kept) => live && kept && setSeen((s) => ({ ...kept, ...s })));
    return () => {
      live = false;
    };
  }, [keeper, user]);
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

  const asked = useRef<Record<string, number>>({});
  useEffect(() => {
    if (!client) return;
    const at: Record<string, number> = {};
    for (const device of has) {
      at[device] = moved[device] ?? 0;
      if (asked.current[device] !== at[device]) again(device);
    }
    asked.current = at;
  }, [client, has, moved, again]);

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
  const list = useMemo(
    () => worksHere({ seen, boards, tasks }),
    [seen, boards, tasks],
  );
  const archived = useMemo(
    () => worksHere({ seen: old, boards, tasks }),
    [old, boards, tasks],
  );
  const read = has.every((d) => !!seen[d]?.live);
  return useMemo(
    () => ({ seen, list, read, archived, put, again, loadArchived }),
    [seen, list, read, archived, put, again, loadArchived],
  );
}
