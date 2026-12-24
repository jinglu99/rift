import { useCallback, useEffect, useState } from 'react';
import { serviceLabel } from '../../shared/devices';
import type {
  Device,
  DeviceSettings,
  ServiceInfo,
  UpdateStatus,
} from '../../shared/types';
import {
  actionLabel,
  autoUpdates,
  busyText,
  cutOffTitle,
  stillUpdating,
  updateAction,
  type UpdateAction,
  updateText,
  type Updating,
  updatingFrom,
  wayLabel,
  ways,
} from '../../shared/update';
import { ConfirmDialog } from './ConfirmDialog';
import { Icon } from './Icon';

// UpdateRows are the background service of a device: its version, what is new, and how it updates.
export function UpdateRows(props: {
  version: string;
  service: ServiceInfo | undefined;
  // null when the device does not say, which one with an older riftd cannot.
  update: UpdateStatus | null;
  // undefined until the device's settings are read.
  auto: boolean | undefined;
  updating: boolean;
  error: string;
  onAct: (a: UpdateAction) => void;
  onAuto: (on: boolean) => void;
}) {
  const own = props.service?.managed_by === 'script' ? props.update : null;
  const shown: UpdateStatus | null =
    own && props.updating ? { ...own, state: 'installing' } : own;
  const act = shown && updateAction(shown);
  // The list of devices can be a minute behind.
  const version = own?.version || props.version;
  return (
    <>
      <div className="gr">
        <Icon name="server" size={16} />
        <div className="pv-dev">
          <span className="pv-dn">
            后台服务 {shown ? updateText(version, shown) : version}
          </span>
          {props.service && (
            <span className="pv-dm">{serviceLabel(props.service)}</span>
          )}
        </div>
        <span className="grow" />
        {props.service?.managed_by === 'desktop' && (
          <span className="meta">随桌面端更新</span>
        )}
        {act && (
          <button
            type="button"
            className="btn secondary sm"
            onClick={() => props.onAct(act)}
          >
            {actionLabel[act]}
          </button>
        )}
      </div>
      {own && own.state !== 'off' && (
        <div className="gr">
          <Icon name="refresh" size={16} />
          <div className="pv-dev">
            <span className="pv-dn">{wayLabel}</span>
            <span className="pv-dm">
              更新会重启后台服务，任务和终端都做完了才算空闲
            </span>
          </div>
          <span className="grow" />
          <select
            aria-label={wayLabel}
            value={props.auto === false ? 'manual' : 'auto'}
            disabled={props.auto === undefined}
            onChange={(e) => props.onAuto(e.target.value === 'auto')}
          >
            {ways.map((w) => (
              <option key={w.value} value={w.value}>
                {w.label}
              </option>
            ))}
          </select>
        </div>
      )}
      {props.error && !props.updating && (
        <div className="gr form-err" role="alert">
          {props.error}
        </div>
      )}
    </>
  );
}

// UpdateBlock keeps up with d while its page is open. updating lives in the page, which stays while d is away.
export function UpdateBlock(props: {
  d: Device;
  device: string;
  settings: DeviceSettings | null;
  updating: Updating | null;
  onUpdating: (u: Updating | null) => void;
  onSettings: (s: DeviceSettings) => Promise<string>;
}) {
  const { d, device, onUpdating } = props;
  const [update, setUpdate] = useState<UpdateStatus | null>(null);
  const [error, setError] = useState('');
  const [asking, setAsking] = useState('');
  const script = d.info.service?.managed_by === 'script';

  const told = useCallback(
    (u: UpdateStatus) => {
      setUpdate(u);
      onUpdating(updatingFrom(u, Date.now()));
    },
    [onUpdating],
  );
  const read = useCallback(async () => {
    const r = await window.rift.update(device);
    if (r.ok) told(r.data);
    else if (r.status === 404) setUpdate(null);
    return r;
  }, [device, told]);
  useEffect(() => {
    if (!script) return;
    void read();
    const t = setInterval(() => void read(), 3_000);
    return () => clearInterval(t);
  }, [read, script]);

  const install = async () => {
    setAsking('');
    setError('');
    const r = await window.rift.installUpdate(device);
    if (r.ok) return told(r.data);
    setError(r.error);
    void read();
  };
  const act = async (a: UpdateAction) => {
    setError('');
    if (a === 'install') {
      // Something may have begun since the last look.
      const now = await read();
      if (!now.ok) return setError(now.error);
      const busy = now.data.busy ? busyText(now.data.busy) : '';
      if (busy) setAsking(busy);
      else await install();
      return;
    }
    const r = await window.rift.checkUpdate(device);
    if (r.ok) told(r.data);
    else setError(r.error);
  };

  return (
    <>
      <UpdateRows
        version={d.info.riftd_version}
        service={d.info.service}
        update={update}
        auto={props.settings ? autoUpdates(props.settings) : undefined}
        updating={stillUpdating(
          props.updating,
          update?.version ?? d.info.riftd_version,
          Date.now(),
        )}
        error={error}
        onAct={(a) => void act(a)}
        onAuto={(on) =>
          void props.onSettings({ auto_update: on }).then((e) => {
            setError(e);
            void read();
          })
        }
      />
      {asking && (
        <ConfirmDialog
          title={cutOffTitle}
          body={`${asking}。`}
          confirmLabel="仍然更新"
          onConfirm={() => void install()}
          onCancel={() => setAsking('')}
        />
      )}
    </>
  );
}
