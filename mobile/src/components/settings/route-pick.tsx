import {
  defaultRouteLabel,
  routeLabel,
  routeOf,
  routeValue,
} from '@shared/providers';
import { routes } from '@shared/routes';
import type {
  ProviderDeviceRoute,
  ProviderDeviceState,
  ProviderView,
} from '@shared/types';
import { useState } from 'react';

import { Problem } from '@/components/setting-page';
import { Pick } from '@/components/settings/pick';
import { useAsk } from '@/rift/use-ask';

// RoutePick is how one device uses a provider: the default, direct, through another device, or not at all.
export function RoutePick(props: {
  label: string;
  // The device that is asked to change it.
  through: string;
  v: ProviderView;
  st: ProviderDeviceState;
  name(id: string): string;
  disabled?: boolean;
  onChanged(v: ProviderView): void;
}) {
  const { v, st, name } = props;
  const ask = useAsk();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const self = st.device_id === v.self.device_id;
  const change = async (value: string) => {
    setBusy(true);
    const r = await ask<ProviderView>(
      routes.setProviderRoute(props.through, v.provider.id, {
        provider_id: v.provider.id,
        device_id: st.device_id,
        ...routeOf(value),
      } as ProviderDeviceRoute),
    );
    setBusy(false);
    setError(r.ok ? '' : r.error);
    if (r.ok) props.onChanged(r.data);
  };
  return (
    <>
      <Pick
        label={props.label}
        note={[
          routeLabel(st, name),
          self && v.has_key && '这台已有密钥',
          self && !st.ready && st.reason,
        ]
          .filter(Boolean)
          .join('，')}
        value={routeValue(st)}
        disabled={props.disabled || busy}
        brief
        options={[
          {
            value: '',
            label: defaultRouteLabel(
              st.device_id,
              v.provider.home_device_id,
              name,
            ),
          },
          { value: 'direct', label: '本机直连' },
          ...v.devices
            .filter((d) => d.device_id !== st.device_id)
            .map((d) => ({
              value: `via:${d.device_id}`,
              label: `经 ${name(d.device_id)} 转发`,
            })),
          { value: 'off', label: '不使用' },
        ]}
        onPick={(value) => void change(value)}
      />
      <Problem>{error}</Problem>
    </>
  );
}
