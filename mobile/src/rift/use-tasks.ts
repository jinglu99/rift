import {
  HistoryLoader,
  type HistoryStatus,
  type LoadResult,
} from '@shared/history';
import type { Connection } from '@shared/notice';
import { type Action, initialState, reduce, type State } from '@shared/state';
import type { Device } from '@shared/types';
import {
  type Dispatch,
  useEffect,
  useLayoutEffect,
  useReducer,
  useRef,
  useState,
} from 'react';
import { AppState } from 'react-native';

import type { RiftClient } from './client';
import type { Stream } from './stream';

export type Tasks = {
  state: State;
  dispatch: Dispatch<Action>;
  // Devices whose event stream is (re)connecting, so what is shown may be behind.
  syncing: string[];
  // Loads tasks' histories through the stream of their device (decision 0095), and how that goes, by task key.
  loader: HistoryLoader;
  histories: Record<string, HistoryStatus>;
  earlierHistories: Record<string, HistoryStatus>;
};

// The next account must not see the tasks of the one that logged out.
const held = (s: State, a: Action | { type: 'clear' }): State =>
  a.type === 'clear' ? initialState : reduce(s, a);

// Follows the event stream of every online device and merges their tasks; tasks of a device that
// went offline stay in the list.
export function useTasks(
  client: RiftClient | null,
  devices: Device[] | null,
): Tasks {
  const [state, dispatch] = useReducer(held, initialState);
  const [conns, setConns] = useState<Record<string, Connection>>({});
  const streams = useRef(new Map<string, Stream>());
  // Streams of devices that went offline keep their last seq per task, to catch up when back.
  const parked = useRef(new Map<string, Stream>());
  const [histories, setHistories] = useState<Record<string, HistoryStatus>>({});
  const [earlierHistories, setEarlierHistories] = useState<
    Record<string, HistoryStatus>
  >({});
  const [loader] = useState(() => {
    const stream = (device: string) => {
      const s = streams.current.get(device);
      return s ?? null;
    };
    const load = async (device: string, id: string): Promise<LoadResult> => {
      const s = stream(device);
      if (!s) return { ok: false, error: '设备不在线，等它上线后再试' };
      try {
        await s.loadHistory(id);
        return { ok: true };
      } catch (e) {
        return { ok: false, error: e instanceof Error ? e.message : String(e) };
      }
    };
    const loadEarlier = async (
      device: string,
      id: string,
      before: number,
    ): Promise<LoadResult> => {
      const s = stream(device);
      if (!s) return { ok: false, error: '设备不在线，等它上线后再试' };
      try {
        await s.loadEarlier(id, before);
        return { ok: true };
      } catch (e) {
        return { ok: false, error: e instanceof Error ? e.message : String(e) };
      }
    };
    const l = new HistoryLoader(
      load,
      (key) => {
        setHistories((h) => ({ ...h, [key]: l.status(key) }));
        setEarlierHistories((h) => ({ ...h, [key]: l.earlierStatus(key) }));
      },
      loadEarlier,
    );
    return l;
  });
  const online = (devices ?? [])
    .filter((d) => d.online && !d.local)
    .map((d) => d.info.device_id)
    .sort()
    .join(',');

  // Before the effects of the pages, which ask a device that has just come online for a task's history.
  useLayoutEffect(() => {
    const live = streams.current;
    const want = new Set(online ? online.split(',') : []);
    for (const [id, s] of live) {
      if (!want.has(id)) {
        s.stop();
        live.delete(id);
        parked.current.set(id, s);
      }
    }
    if (!client) return;
    for (const id of want) {
      if (live.has(id)) continue;
      const p = parked.current.get(id);
      if (p) {
        parked.current.delete(id);
        live.set(id, p);
        p.resume();
        continue;
      }
      const s = client.events(
        id,
        (n) => dispatch({ type: 'notice', notice: { ...n, device: id } }),
        (c) => {
          setConns((m) => (m[id] === c ? m : { ...m, [id]: c }));
          if (c === 'up') loader.reconnected(id);
        },
      );
      live.set(id, s);
      s.start();
    }
  }, [client, online, loader]);

  useEffect(() => {
    if (!client) dispatch({ type: 'clear' });
    const live = streams.current;
    const off = parked.current;
    return () => {
      for (const s of live.values()) s.stop();
      live.clear();
      off.clear();
    };
  }, [client]);

  useEffect(() => {
    // Android drops connections of a backgrounded app without telling it, so the streams are closed
    // on the way out and reopened from the last seq on the way back.
    const sub = AppState.addEventListener('change', (a) => {
      const live = streams.current;
      if (a === 'background') for (const s of live.values()) s.stop();
      else if (a === 'active') for (const s of live.values()) s.resume();
    });
    return () => sub.remove();
  }, []);

  const want = online ? online.split(',') : [];
  const syncing = want.filter((id) => conns[id] && conns[id] !== 'up');
  return { state, dispatch, syncing, loader, histories, earlierHistories };
}
