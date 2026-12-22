import { useEffect, useState } from 'react';

import type { Device } from '@shared/types';
import type { RiftClient } from './client';

export type DevicesState = { devices: Device[] | null; error: string | null };

const none: DevicesState = { devices: null, error: null };

// Keeps the last list on a failed refresh so a short network blip does not blank the screen.
export function useDevices(
  client: RiftClient | null,
  intervalMs = 5_000,
): DevicesState {
  const [state, setState] = useState(none);
  useEffect(() => {
    // Without a client nobody is logged in, and the next account has other devices.
    if (!client) return setState(none);
    let live = true;
    const load = () =>
      client.devices().then(
        (devices) => live && setState({ devices, error: null }),
        (e: unknown) =>
          live &&
          setState((s) => ({
            devices: s.devices,
            error: e instanceof Error ? e.message : String(e),
          })),
      );
    void load();
    const t = setInterval(load, intervalMs);
    return () => {
      live = false;
      clearInterval(t);
    };
  }, [client, intervalMs]);
  return state;
}
