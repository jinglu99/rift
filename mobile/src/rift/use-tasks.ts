import { initialState, reduce, type State } from '@shared/state';
import type { Device } from '@shared/types';
import { useEffect, useReducer, useRef } from 'react';

import type { RiftClient } from './client';
import type { Stream } from './stream';

// Follows the event stream of every online device and merges their tasks; tasks of a device that
// went offline stay in the list.
export function useTasks(
  client: RiftClient | null,
  devices: Device[] | null,
): State {
  const [state, dispatch] = useReducer(reduce, initialState);
  const streams = useRef(new Map<string, Stream>());
  const online = (devices ?? [])
    .filter((d) => d.online && !d.local)
    .map((d) => d.info.device_id)
    .sort()
    .join(',');

  useEffect(() => {
    const live = streams.current;
    const want = new Set(online ? online.split(',') : []);
    for (const [id, s] of live) {
      if (!want.has(id)) {
        s.stop();
        live.delete(id);
      }
    }
    if (!client) return;
    for (const id of want) {
      if (live.has(id)) continue;
      const s = client.events(
        id,
        (n) => dispatch({ type: 'notice', notice: { ...n, device: id } }),
        () => {},
      );
      live.set(id, s);
      s.start();
    }
  }, [client, online]);

  useEffect(() => {
    const live = streams.current;
    return () => {
      for (const s of live.values()) s.stop();
      live.clear();
    };
  }, [client]);

  return state;
}
