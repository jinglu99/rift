import { routes } from '@shared/routes';
import type { DeviceSettings, ProxySetting } from '@shared/types';
import { useCallback, useEffect, useState } from 'react';

import { useAsk } from './use-ask';

// useProxies are the settings of the devices given, for how each reaches what models come from (decision 0202).
export function useProxies(devices: string[]) {
  const ask = useAsk();
  const [settings, setSettings] = useState<
    Record<string, DeviceSettings | undefined>
  >({});
  const [error, setError] = useState('');
  const key = devices.join('\n');
  useEffect(() => {
    if (!key) return;
    let live = true;
    for (const id of key.split('\n'))
      void ask<DeviceSettings>(routes.deviceSettings(id)).then((r) => {
        if (!live) return;
        if (r.ok) setSettings((m) => ({ ...m, [id]: r.data }));
        else setError(r.error);
      });
    return () => {
      live = false;
    };
  }, [ask, key]);
  // Resolves with why it failed, or ''.
  const save = useCallback(
    async (ids: string[], source: string, set: ProxySetting) => {
      const failed = await Promise.all(
        ids.map(async (id) => {
          const r = await ask<DeviceSettings>(
            routes.setDeviceSettings(id, { proxies: { [source]: set } }),
          );
          if (r.ok) setSettings((m) => ({ ...m, [id]: r.data }));
          return r.ok ? '' : r.error;
        }),
      );
      return failed.find(Boolean) ?? '';
    },
    [ask],
  );
  return { settings, error, save };
}
