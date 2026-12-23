import {
  deviceCounts,
  deviceMeta,
  deviceStatus,
  meters,
  pathBadge,
  pathDetail,
  sortDevices,
} from '../../shared/devices';
import { Icon } from './Icon';
import { PageHead } from './PageHead';
import { Topology } from './Topology';
import { categoryDesc } from '../../shared/settingsnav';
import { clientKind, isWeb } from './platform';
import { useState, type ReactNode } from 'react';
import type { Device } from '../../shared/types';

export const deviceIcon = (d: Device) =>
  d.kind === 'phone'
    ? 'smartphone'
    : d.kind === 'server' || d.info.platform.startsWith('linux')
      ? 'server'
      : 'laptop';

export function Meters({ d }: { d: Device }) {
  return (
    <div className="meters">
      {meters(d).map((m) => (
        <div key={m.label}>
          <div className="ml">
            {m.label}
            <b>{m.value}</b>
          </div>
          <div className="barm">
            <i
              className={m.hot ? 'hot' : ''}
              style={{ width: `${m.percent}%` }}
            />
          </div>
        </div>
      ))}
    </div>
  );
}

// One device in the settings list (artboard settings-redesign a-refined): who it is, its load, and how it is doing.
function DeviceRow({
  d,
  now,
  onOpen,
}: {
  d: Device;
  now: Date;
  onOpen: () => void;
}) {
  const name = d.info.name || d.info.device_id;
  const st = deviceStatus(d);
  return (
    <section
      className={`drow${d.online ? '' : ' off'}`}
      aria-label={name}
      onClick={onOpen}
    >
      <span className="tile">
        <Icon name={deviceIcon(d)} size={20} />
      </span>
      <div className="drow-id">
        <button className="drow-n" aria-label={`打开 ${name}`}>
          <span className="n">{name}</span>
          {d.local && <span className="tag">本机</span>}
          {!d.local && d.online && pathBadge(d.path) && (
            <span className="tag" title={pathDetail(d.path)}>
              {pathBadge(d.path)}
            </span>
          )}
        </button>
        <div className="drow-m">{deviceMeta(d, now)}</div>
      </div>
      {!d.online ? (
        <span className="drow-m">离线时看不到负载</span>
      ) : d.kind === 'phone' ? (
        <span className="drow-m">—</span>
      ) : (
        <Meters d={d} />
      )}
      <span className={`drow-st ${st.tone}`}>
        <i className={`nd${st.tone === 'off' ? ' off' : ''}`} />
        {st.text}
      </span>
      <Icon name="chevron" size={12} />
    </section>
  );
}

// The device list in settings: my devices, then the ones shared with me.
export function DevicesSection({
  devices,
  now,
  onOpen,
  children,
}: {
  devices: Device[];
  now: Date;
  // '' is this device.
  onOpen: (device: string) => void;
  children?: ReactNode;
}) {
  const list = sortDevices(devices);
  const mine = list.filter((d) => d.mine !== false);
  const shared = list.filter((d) => d.mine === false);
  const n = deviceCounts(mine);
  const web = isWeb();
  const [topo, setTopo] = useState(false);
  const head = (
    <PageHead
      title="设备"
      desc={
        topo
          ? '这台电脑现在怎么连到你的其他设备，线上写的是连接方式和延迟。'
          : categoryDesc('devices', clientKind())
      }
    >
      {!web && (
        <div className="pv-seg" role="radiogroup" aria-label="显示方式">
          {(
            [
              [false, '列表'],
              [true, '拓扑'],
            ] as const
          ).map(([v, label]) => (
            <button
              key={label}
              type="button"
              role="radio"
              aria-checked={topo === v}
              className={topo === v ? 'on' : ''}
              onClick={() => setTopo(v)}
            >
              {label}
            </button>
          ))}
        </div>
      )}
    </PageHead>
  );
  if (topo)
    return (
      <>
        {head}
        <Topology devices={devices} now={now} onOpen={onOpen} />
      </>
    );
  const rows = (ds: Device[]) => (
    <div className="dlist">
      {ds.map((d) => (
        <DeviceRow
          key={d.info.device_id || 'local'}
          d={d}
          now={now}
          onOpen={() => onOpen(d.local ? '' : d.info.device_id)}
        />
      ))}
    </div>
  );
  return (
    <>
      {head}
      <section aria-label="设备运行状态">
        <div className="dsum">
          <span>
            <b>{n.online}</b>台在线
          </span>
          {n.offline > 0 && (
            <span>
              <b>{n.offline}</b>台离线
            </span>
          )}
          {n.running > 0 && (
            <span>
              <b>{n.running}</b>个任务运行中
            </span>
          )}
        </div>
        {rows(mine)}
        <div className="gh-note">
          点一台设备查看它的 Agent、项目和分享，也可以在那里改名。
        </div>
        {children}
        {shared.length > 0 && (
          <section aria-label="别人分享给我的">
            <div className="gh">别人分享给我的</div>
            {rows(shared)}
          </section>
        )}
      </section>
    </>
  );
}
