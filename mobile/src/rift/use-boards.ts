import AsyncStorage from '@react-native-async-storage/async-storage';
import { type Boards, inTurn, type Thing, withTodo } from '@shared/board';
import { ownMachines } from '@shared/devices';
import { type Ended, withEnded } from '@shared/ended';
import {
  BoardKeeper,
  boardsOf,
  forgot,
  packBoards,
  restored,
  type SeenBoards,
  tookBoard,
  wentOff,
} from '@shared/lastboard';
import { routes } from '@shared/routes';
import type { Device, Todo, TodoList } from '@shared/types';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { AppState } from 'react-native';

import type { RiftClient } from './client';

// useBoards keeps the boards of the user's own devices. One is read when its device comes online and whenever that says
// that it changed; moved counts up with each change. putTodo takes in what a device answered to a change of a thing that
// was so. failed says why the last reading of one came to nothing, and ended is what the user ended unchecked since the
// app began. While a device is away its board is there as last seen, also after the next start (decision 0279); names is
// what those were called.
export function useBoards(p: {
  client: RiftClient | null;
  devices: Device[] | null;
  // The devices as last heard, before the grace after coming back to the app.
  heard: Device[] | null;
  moved: Record<string, number>;
  // undefined until known, '' when nobody is logged in: that deletes what is kept.
  user: string | undefined;
  // Which boss a thing belongs to.
  kind(t: Thing): string;
}): {
  boards: Boards;
  failed: Record<string, string>;
  ended: Ended;
  names: Record<string, string>;
  putTodo: (device: string, t: Todo, was?: Thing) => void;
  forgetBoards: (devices: string[]) => void;
} {
  const { client, devices, heard, moved, user } = p;
  const [keeper] = useState(() => new BoardKeeper(AsyncStorage));
  const [seen, setSeen] = useState<SeenBoards>({});
  const [names, setNames] = useState<Record<string, string>>({});
  const [failed, setFailed] = useState<Record<string, string>>({});
  const [ended, setEnded] = useState<Ended>({});
  const asked = useRef<Record<string, number>>({});
  const online = useMemo(() => {
    const ids = new Set(
      ownMachines(devices ?? [])
        .filter((d) => d.online)
        .map((d) => d.info.device_id),
    );
    return (id: string) => ids.has(id);
  }, [devices]);
  const now = useRef({ ...p, seen, names, online });
  now.current = { ...p, seen, names, online };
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
          setSeen((s) =>
            tookBoard(s, device, list, new Date(), now.current.online(device)),
          );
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
      setSeen((s) => {
        const list = withTodo(s[device]?.list, t);
        return list ? { ...s, [device]: { ...s[device], list } } : s;
      });
      // What was asked before may not know of it yet.
      void read(device);
    },
    [read],
  );
  const forgetBoards = useCallback(
    (gone: string[]) => setSeen((s) => forgot(s, gone)),
    [],
  );

  const whose = useRef<string>(undefined);
  useEffect(() => {
    if (user === undefined) return;
    if (whose.current !== undefined && whose.current !== user) setSeen({});
    whose.current = user;
    let live = true;
    void keeper.open(user).then((last) => {
      if (!live || !last) return;
      setNames(last.names);
      setSeen((s) => restored(s, last.seen));
    });
    return () => {
      live = false;
    };
  }, [keeper, user]);

  // When each was last known to be there, for how old what is kept of it is.
  const there = useRef<Record<string, number>>({});
  useEffect(() => {
    for (const d of heard ?? [])
      if (d.online) there.current[d.info.device_id] = Date.now();
  }, [heard]);
  useEffect(() => {
    if (!devices) return;
    setSeen((s) => wentOff(s, online, there.current));
    // Of what somebody else shares nothing is kept.
    forgetBoards(
      devices.filter((d) => d.mine === false).map((d) => d.info.device_id),
    );
  }, [devices, online, forgetBoards]);

  useEffect(() => {
    if (!client) return;
    const at: Record<string, number> = {};
    for (const d of ownMachines(devices ?? [])) {
      if (!d.online) continue;
      const id = d.info.device_id;
      at[id] = moved[id] ?? 0;
      if (asked.current[id] !== at[id]) void read(id);
    }
    asked.current = at;
  }, [client, devices, moved, read]);

  useEffect(() => {
    keeper.changed((who) => {
      const { seen, names, devices, kind } = now.current;
      return packBoards(who, seen, {
        now: new Date(),
        name: (id) =>
          devices?.find((d) => d.info.device_id === id)?.info.name ?? '',
        names,
        kind,
      });
    });
  }, [keeper, user, seen]);
  // Timers stop in the background, and the system may end the app there.
  useEffect(() => {
    const sub = AppState.addEventListener('change', (a) => {
      if (a === 'background') keeper.flush();
    });
    return () => sub.remove();
  }, [keeper]);

  const was = useRef<Boards>({});
  const known = !!devices;
  const boards = useMemo(
    () =>
      (was.current = boardsOf(seen, {
        online,
        known,
        keeps: true,
        now: new Date(),
        was: was.current,
      })),
    [seen, online, known],
  );
  return { boards, failed, ended, names, putTodo, forgetBoards };
}
