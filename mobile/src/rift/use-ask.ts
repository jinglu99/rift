import type { Route } from '@shared/routes';
import { useCallback, useEffect, useRef, useState } from 'react';

import { RiftError } from './client';
import { useRiftClient } from './context';

export type Answer<T> =
  | { ok: true; status: number; data: T }
  | { ok: false; status: number; error: string; data?: unknown };

export const deviceTooOld =
  '这台设备上的 Rift 版本太旧，更新后才能在这里修改。';

// useAsk asks for what every client asks for, and never fails: what went wrong is in the answer.
export function useAsk() {
  const client = useRiftClient();
  return useCallback(
    async <T = unknown>(route: Route): Promise<Answer<T>> => {
      if (!client) return { ok: false, status: 0, error: '还没有连上 Rift' };
      try {
        return { ok: true, status: 200, data: await client.run<T>(route) };
      } catch (e) {
        if (!(e instanceof RiftError))
          return {
            ok: false,
            status: 0,
            error: e instanceof Error ? e.message : String(e),
          };
        // An older riftd has no such route, and says so in plain text.
        const old =
          e.status === 404 && !e.body && route.path.startsWith('/v1/devices/');
        return {
          ok: false,
          status: e.status,
          error: old ? deviceTooOld : e.message,
          data: e.body,
        };
      }
    },
    [client],
  );
}

// useRead reads something when the page opens and again on reload; every is how often to ask again, in ms.
export function useRead<T>(route: Route | null, every?: number) {
  const ask = useAsk();
  const key = route ? `${route.method} ${route.path}` : '';
  const latest = useRef(route);
  latest.current = route;
  const [got, setGot] = useState<{ key: string; data?: T; error: string }>({
    key: '',
    error: '',
  });
  const turn = useRef(0);
  const reload = useCallback(async () => {
    if (!latest.current || !key) return;
    const n = ++turn.current;
    const r = await ask<T>(latest.current);
    if (n !== turn.current) return;
    setGot((g) =>
      r.ok
        ? { key, data: r.data, error: '' }
        : { key, data: g.key === key ? g.data : undefined, error: r.error },
    );
  }, [ask, key]);
  useEffect(() => {
    void reload();
    const timer = every ? setInterval(() => void reload(), every) : undefined;
    return () => {
      turn.current++;
      clearInterval(timer);
    };
  }, [reload, every]);
  const here = got.key === key && key !== '';
  return {
    data: here ? got.data : undefined,
    error: here ? got.error : '',
    loading: key !== '' && !here,
    reload,
    set: (data: T) => {
      turn.current++;
      setGot({ key, data, error: '' });
    },
  };
}
