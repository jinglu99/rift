import { keepAwakeText, serviceLabel } from '@shared/devices';
import { routes } from '@shared/routes';
import type { Device, DeviceSettings, UpdateStatus } from '@shared/types';
import {
  actionLabel,
  autoUpdates,
  busyText,
  cutOffTitle,
  stillUpdating,
  updateAction,
  updateText,
  type Updating,
  updatingFrom,
  wayLabel,
  ways,
} from '@shared/update';
import { useEffect, useRef, useState } from 'react';

import { Entry, Fact, Group, Problem } from '@/components/setting-page';
import { Confirm } from '@/components/settings/confirm';
import { Pick } from '@/components/settings/pick';
import { SheetSwitch } from '@/components/sheet';
import { useAsk, useRead } from '@/rift/use-ask';
import { useNow } from '@/rift/use-now';

// UpdateGroup is a device's background service: its version, what is new, and how it updates. updating lives in the
// page, which stays while the device is away.
export function UpdateGroup(props: {
  d: Device;
  settings: DeviceSettings | undefined;
  updating: Updating | null;
  onUpdating(u: Updating | null): void;
  onSettings(s: DeviceSettings): Promise<void>;
}) {
  const { info } = props.d;
  const id = info.device_id;
  const ask = useAsk();
  const now = useNow();
  const script = info.service?.managed_by === 'script';
  // An older riftd has no such route, and then only its version is shown.
  const update = useRead<UpdateStatus>(
    script ? routes.update(id) : null,
    3_000,
  );
  const [error, setError] = useState('');
  const [asking, setAsking] = useState('');

  // What the page keeps of it outlives this group, which goes while the device is away.
  const told = update.data;
  const tell = useRef(props.onUpdating);
  tell.current = props.onUpdating;
  useEffect(() => {
    if (told) tell.current(updatingFrom(told, Date.now()));
  }, [told]);

  // The list of devices can be a minute behind.
  const running = told?.version || info.riftd_version;
  const away = stillUpdating(props.updating, running, now.getTime());
  const u: UpdateStatus | undefined =
    update.data && away
      ? { ...update.data, state: 'installing', latest: props.updating?.to }
      : update.data;
  const act = u && updateAction(u);

  const install = async () => {
    const r = await ask<UpdateStatus>(routes.installUpdate(id));
    if (!r.ok) return r.error;
    update.set(r.data);
    return null;
  };
  const press = async () => {
    setError('');
    if (act === 'install') {
      // Something may have begun since the last look.
      const r = await ask<UpdateStatus>(routes.update(id));
      if (!r.ok) return setError(r.error);
      update.set(r.data);
      const busy = r.data.busy ? busyText(r.data.busy) : '';
      if (busy) setAsking(busy);
      else setError((await install()) ?? '');
      return;
    }
    const r = await ask<UpdateStatus>(routes.checkUpdate(id));
    if (r.ok) update.set(r.data);
    else setError(r.error);
  };

  const version = u
    ? updateText(running, u).replace(' · ', '，')
    : info.service?.managed_by === 'desktop'
      ? `${info.riftd_version}，随桌面端更新`
      : info.riftd_version;
  return (
    <Group title="后台服务">
      <Fact name="版本" value={version} />
      {info.service && (
        <Fact name="运行方式" value={serviceLabel(info.service)} />
      )}
      {u && u.state !== 'off' && (
        <Pick
          label={wayLabel}
          value={
            props.settings && !autoUpdates(props.settings) ? 'manual' : 'auto'
          }
          options={[...ways]}
          disabled={!props.settings}
          onPick={(way) =>
            void props.onSettings({ auto_update: way === 'auto' })
          }
        />
      )}
      {props.settings?.keep_awake !== undefined && (
        <SheetSwitch
          label={keepAwakeText.label}
          note={keepAwakeText.note}
          on={props.settings.keep_awake}
          onChange={(on) => void props.onSettings({ keep_awake: on })}
        />
      )}
      {act && (
        <Entry
          label={actionLabel[act]}
          end={null}
          onPress={() => void press()}
        />
      )}
      <Problem>{away ? '' : error}</Problem>
      {asking && (
        <Confirm
          title={cutOffTitle}
          body={`${asking}。`}
          action="仍然更新"
          danger={false}
          onYes={install}
          onClose={() => setAsking('')}
        />
      )}
    </Group>
  );
}
