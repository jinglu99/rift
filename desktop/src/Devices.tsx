import {
  agentLabel,
  agentStatus,
  deviceSubtitle,
  meters,
  pathBadge,
  pathDetail,
  sortDevices,
  summary,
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
  d.info.platform.startsWith('linux') ? 'server' : 'laptop';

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

function DeviceCard({
  d,
  now,
  onOpen,
}: {
  d: Device;
  now: Date;
  onOpen: () => void;
}) {
  const name = d.info.name || d.info.device_id;
  return (
    <section
      className={`dcard open${d.online ? '' : ' off'}`}
      aria-label={name}
      onClick={onOpen}
    >
      <button className="dch" aria-label={`打开 ${name}`}>
        <Icon name={deviceIcon(d)} size={16} />
        <span className="n">{name}</span>
        <i className={`nd${d.online ? '' : ' off'}`} />
        {!d.local && d.online && pathBadge(d.path) && (
          <span className="path-badge" title={pathDetail(d.path)}>
            {pathBadge(d.path)}
          </span>
        )}
        <span className="grow" />
        <Icon name="chevron" size={12} />
      </button>
      <div className="dsub">
        {d.mine === false && d.owner_name
          ? `${d.owner_name}分享 · ${deviceSubtitle(d, now)}`
          : deviceSubtitle(d, now)}
      </div>
      {d.online && (
        <>
          <Meters d={d} />
          {(d.info.agents ?? []).length > 0 && (
            <div className="ags">
              {(d.info.agents ?? []).map((a) => {
                const st = agentStatus(a);
                return (
                  <div className="ag" key={a.kind}>
                    {agentLabel(a)}
                    {a.version && <span className="v">{a.version}</span>}
                    <span className={st.warn ? 'warn' : 'ok'}>{st.text}</span>
                  </div>
                );
              })}
            </div>
          )}
        </>
      )}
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
  const cards = (ds: Device[]) => (
    <div className="dgrid">
      {ds.map((d) => (
        <DeviceCard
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
      <div className="gh">
        设备运行状态<span className="gh-v">{summary(mine)}</span>
      </div>
      {cards(mine)}
      {children}
      {shared.length > 0 && (
        <section aria-label="别人分享给我的">
          <div className="gh">别人分享给我的</div>
          {cards(shared)}
        </section>
      )}
    </section>
  );
}
