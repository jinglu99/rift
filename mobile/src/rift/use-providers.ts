import type { ProvidersView } from '@shared/types';
import { useCallback, useEffect, useState } from 'react';

import { useRiftClient } from './context';

// useProviders are the model providers as a device sees them. view is null while they are read, and for a device that
// does not list them (older riftd, not logged in, shared with me), which offers only its own sign-in; error is why.
export function useProviders(device: string): {
  view: ProvidersView | null;
  loading: boolean;
  error: string;
  reload(): void;
} {
  const client = useRiftClient();
  const [got, setGot] = useState<{
    device: string;
    view: ProvidersView | null;
    error: string;
  }>();
  const [turn, setTurn] = useState(0);
  useEffect(() => {
    if (!client || !device) return;
    let live = true;
    client.providers(device).then(
      (view) => live && setGot({ device, view, error: '' }),
      (e: unknown) =>
        live &&
        setGot({
          device,
          view: null,
          error: e instanceof Error ? e.message : String(e),
        }),
    );
    return () => {
      live = false;
    };
  }, [client, device, turn]);
  const reload = useCallback(() => setTurn((n) => n + 1), []);
  const here = got?.device === device ? got : undefined;
  return {
    view: here?.view ?? null,
    loading: !!device && !here,
    error: here?.error ?? '',
    reload,
  };
}
