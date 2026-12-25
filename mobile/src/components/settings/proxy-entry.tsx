import { knowsProxies, proxySummary, proxyTooOld } from '@shared/netproxy';
import type { Device, DeviceSettings } from '@shared/types';
import { type Href, router } from 'expo-router';

import { Entry } from '@/components/setting-page';

// ProxyEntry says how the devices given reach one source of models, and leads to where that is set.
export function ProxyEntry(props: {
  source: string;
  devices: Device[];
  settings: Record<string, DeviceSettings | undefined>;
}) {
  const { source, settings } = props;
  const read = props.devices.filter((d) => settings[d.info.device_id]);
  const list = read.filter((d) => knowsProxies(settings[d.info.device_id]));
  if (!read.length) return null;
  return (
    <Entry
      label="代理"
      note={
        list.length
          ? proxySummary(
              list.map((d) => ({
                name: d.info.name,
                set: settings[d.info.device_id]?.proxies?.[source],
              })),
            )
          : proxyTooOld
      }
      onPress={
        list.length
          ? () =>
              router.push({
                pathname: '/settings/proxy',
                params: { source },
              } as Href)
          : undefined
      }
    />
  );
}
