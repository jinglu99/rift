import {
  deviceCounts,
  deviceMeta,
  deviceStatus,
  deviceSubtitle,
  meters,
  pathBadge,
  pathDetail,
  sortDevices,
} from '../../shared/devices';
import { ExtensionsSection } from './Extensions';
import { ReadDirsSection } from './ReadDirs';
import { AgentSetup } from './AgentSetup';
import { Icon } from './Icon';
import type { ReactNode } from 'react';
import { projectLabels } from '../../shared/projects';
import { ProjectIcon } from './ProjectIcon';
import type { AgentKind, Device, Project } from '../../shared/types';

const deviceIcon = (d: Device) =>
  d.kind === 'phone'
    ? 'smartphone'
    : d.kind === 'server' || d.info.platform.startsWith('linux')
      ? 'server'
      : 'laptop';

function Meters({ d }: { d: Device }) {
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

// DeviceDetail is one device's sub-page: status and load, its agents and its projects.
export function DeviceDetail(props: {
  d: Device;
  now: Date;
  projects: Project[] | undefined;
  onProject: (path: string) => void;
  setup?: { agent: AgentKind; need: 'install' | 'login' };
  // Account actions for this device (sharing, removing); absent for devices shared with me.
  children?: ReactNode;
}) {
  const { d } = props;
  const list = props.projects ?? [];
  const labels = projectLabels(list);
  const agents = d.info.agents ?? [];
  return (
    <section aria-label="设备详情">
      <div className="grp">
        <div className="gr">
          <i className={`nd${d.online ? '' : ' off'}`} />
          {d.online ? '在线' : '离线'}
          <span className="v">{deviceSubtitle(d, props.now)}</span>
        </div>
        {!d.local && d.online && pathBadge(d.path) && (
          <div className="gr">
            连接方式
            <span className="v" title={pathDetail(d.path)}>
              {`${pathBadge(d.path)} · ${pathDetail(d.path)}`}
            </span>
          </div>
        )}
        {d.online && (
          <div className="gr meters-row">
            <Meters d={d} />
          </div>
        )}
      </div>
      {d.online && (
        <>
          <div className="gh">Agent</div>
          <div className="grp">
            {agents.length === 0 && (
              <div className="gr meta">没有检查到 Agent</div>
            )}
            {agents.map((a) => (
              <AgentSetup
                key={a.kind}
                device={d.local ? '' : d.info.device_id}
                a={a}
                mine={d.mine !== false}
                start={
                  props.setup?.agent === a.kind ? props.setup.need : undefined
                }
              />
            ))}
          </div>
          {d.mine !== false && <ExtensionsSection d={d} />}
          {d.mine !== false && <ReadDirsSection d={d} />}
          <div className="gh">项目</div>
          <div className="grp">
            {list.length === 0 && (
              <div className="gr meta">这台设备还没有项目</div>
            )}
            {[...list]
              .sort((a, b) => a.name.localeCompare(b.name))
              .map((p) => (
                <button
                  key={p.path}
                  className="gr prow"
                  title={p.path}
                  onClick={() => props.onProject(p.path)}
                >
                  <ProjectIcon name={p.name} size={22} />
                  <span>{labels.get(p.path)}</span>
                  <span className="path grow">{p.path}</span>
                  <Icon name="chevron" size={12} />
                </button>
              ))}
          </div>
        </>
      )}
      {props.children}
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
  );
}
