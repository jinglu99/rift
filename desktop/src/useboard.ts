import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { type Boards, inTurn, type Thing, withTodo } from '../../shared/board';
import { tooOld } from '../../shared/deletion';
import { ownMachines } from '../../shared/devices';
import { type Ended, withEnded } from '../../shared/ended';
import {
  BoardKeeper,
  boardsOf,
  forgot,
  packBoards,
  restored,
  type SeenBoards,
  tookBoard,
  wentOff,
} from '../../shared/lastboard';
import type { Device, Todo } from '../../shared/types';
import { isWeb } from './platform';

const onlineIn = (devices: Device[]) => {
  const ids = new Set(
    ownMachines(devices)
      .filter((d) => d.online)
      .map((d) => (d.local ? '' : d.info.device_id)),
  );
  return (device: string) => device === '' || ids.has(device);
};

// useBoards keeps the boards of the user's own devices. One is read when its device comes online and whenever riftd says
// that it changed; put takes in what a device answered to a change of a thing that was so. failed says why the last reading
// of one came to nothing, and ended is what the user ended unchecked since the app began. While a device is away its board
// is there as last seen, also after the next start, except on the web (decision 0279); names is what those were called.
export function useBoards(p: {
  connected: boolean;
  devices: Device[];
  // Counts up with each change, from the shared state.
  moved: Record<string, number>;
  // undefined until the account is known, '' when nobody is logged in: that deletes what is kept.
  user: string | undefined;
  // Which boss a thing belongs to.
  kind: (t: Thing) => string;
}): {
  boards: Boards;
  failed: Record<string, string>;
  ended: Ended;
  names: Record<string, string>;
  put: (device: string, t: Todo, was?: Thing) => void;
  forget: (devices: string[]) => void;
} {
  const { connected, devices, moved, user } = p;
  const [keeper] = useState(
    () => new BoardKeeper(isWeb() ? null : window.localStorage),
  );
  const [seen, setSeen] = useState<SeenBoards>({});
  const [names, setNames] = useState<Record<string, string>>({});
  const [failed, setFailed] = useState<Record<string, string>>({});
  const [ended, setEnded] = useState<Ended>({});
  const asked = useRef<Record<string, number>>({});
  const online = useMemo(() => onlineIn(devices), [devices]);
  const now = useRef({ ...p, seen, names, online });
  now.current = { ...p, seen, names, online };
  const [ask] = useState(inTurn);
  const read = useCallback(
    async (device: string) => {
      const last = ask(device);
      const r = await window.rift.todos(device);
      if (!last()) return;
      if (r.ok)
        setSeen((s) =>
          tookBoard(s, device, r.data, new Date(), now.current.online(device)),
        );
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
      setSeen((s) => {
        const list = withTodo(s[device]?.list, t);
        return list ? { ...s, [device]: { ...s[device], list } } : s;
      });
      // What was asked before may not know of it yet.
      void read(device);
    },
    [read],
  );
  const forget = useCallback(
    (gone: string[]) => setSeen((s) => forgot(s, gone)),
    [],
  );

  useEffect(() => {
    if (user === undefined) return;
    if (!user) setSeen((s) => forgot(s, Object.keys(s).filter(Boolean)));
    void keeper.open(user).then((last) => {
      if (!last) return;
      setNames(last.names);
      setSeen((s) => restored(s, last.seen));
    });
  }, [keeper, user]);

  // When each was last known to be there, for how old what is kept of it is.
  const there = useRef<Record<string, number>>({});
  useEffect(() => {
    for (const d of devices)
      if (d.online) there.current[d.info.device_id] = Date.now();
    setSeen((s) => wentOff(s, online, there.current));
    // Of what somebody else shares nothing is kept.
    forget(
      devices.filter((d) => d.mine === false).map((d) => d.info.device_id),
    );
  }, [devices, online, forget]);

  useEffect(() => {
    if (!connected) return;
    const here = isWeb() ? [] : [''];
    const others = ownMachines(devices)
      .filter((d) => d.online && !d.local)
      .map((d) => d.info.device_id);
    const at: Record<string, number> = {};
    for (const device of [...here, ...others]) {
      at[device] = moved[device] ?? 0;
      if (asked.current[device] !== at[device]) void read(device);
    }
    asked.current = at;
  }, [connected, devices, moved, read]);

  useEffect(() => {
    keeper.changed((who) => {
      const { seen, names, devices, kind } = now.current;
      return packBoards(who, seen, {
        now: new Date(),
        name: (id) =>
          devices.find((d) => d.info.device_id === id)?.info.name ?? '',
        names,
        kind,
      });
    });
  }, [keeper, user, seen]);
  useEffect(() => {
    const flush = () => keeper.flush();
    window.addEventListener('pagehide', flush);
    return () => window.removeEventListener('pagehide', flush);
  }, [keeper]);

  const was = useRef<Boards>({});
  const known = devices.length > 0;
  const boards = useMemo(
    () =>
      (was.current = boardsOf(seen, {
        online,
        known,
        keeps: !isWeb(),
        now: new Date(),
        was: was.current,
      })),
    [seen, online, known],
  );
  return { boards, failed, ended, names, put, forget };
}
