import { agentShort, relativeTime } from '../../shared/format';
import { Icon } from './Icon';
import { useState } from 'react';
import { type DeviceTask, groupTasks } from '../../shared/state';
import { sortDevices } from '../../shared/devices';
import { loadCollapsed, toggleCollapsed } from './collapse';
import type { Device, Info, Task } from '../../shared/types';

export function StatusIcon({ task }: { task: Task }) {
  switch (task.status) {
    case 'waiting':
      return (
        <span className="ic">
          <i className="aw" />
        </span>
      );
    case 'running':
      return (
        <span className="ic">
          <span className="spin" />
        </span>
      );
    case 'error':
      return (
        <span className="ic err">
          <Icon name="alert" />
        </span>
      );
    case 'interrupted':
      return (
        <span className="ic muted">
          <Icon name="square" size={12} />
        </span>
      );
    default:
      return (
        <span className="ic done">
          <Icon name="check" />
        </span>
      );
  }
}

function subtitle(t: Task): string {
  switch (t.status) {
    case 'waiting':
      return '等你批准';
    case 'running':
      return agentShort[t.agent];
    case 'error':
      return t.last_error;
    case 'interrupted':
      return '已中断';
    default:
      return '';
  }
}

export function Sidebar(props: {
  tasks: DeviceTask[];
  deviceName: (device: string) => string;
  selected: string | null;
  onSelect: (id: string) => void;
  onNew: () => void;
  info: Info | null;
  online: boolean;
  devices: Device[];
  settingsOpen: boolean;
  onSettings: () => void;
  now: Date;
}) {
  const devices = props.devices.length
    ? sortDevices(props.devices).map((d) => ({
        key: d.info.device_id || 'local',
        name: d.info.name,
        on: props.online && d.online,
      }))
    : [{ key: 'local', name: props.info?.name ?? '本机', on: props.online }];
  const groups = groupTasks(
    props.tasks,
    sortDevices(props.devices)
      .filter((d) => !d.local)
      .map((d) => d.info.device_id),
    props.deviceName,
  );
  const [collapsed, setCollapsed] = useState(() =>
    loadCollapsed(window.localStorage),
  );
  const toggle = (key: string) =>
    setCollapsed((c) => toggleCollapsed(window.localStorage, c, key));
  return (
    <aside className="side">
      <div className="drag" />
      <div className="side-top">
        <button className="new-btn" onClick={props.onNew}>
          <Icon name="plus" size={16} />
          新建任务<kbd>⌘N</kbd>
        </button>
      </div>
      <nav className="side-list" aria-label="任务">
        {groups.length === 0 && (
          <>
            <div className="sec">还没有任务</div>
            <div className="empty-hint">
              新建的任务会按设备和工作目录排在这里
            </div>
          </>
        )}
        {groups.map((g) => {
          const devOpen = !collapsed.has(g.key);
          return (
            <section key={g.key} aria-label={g.name}>
              <GroupHead
                open={devOpen}
                waiting={g.waiting}
                onToggle={() => toggle(g.key)}
                className="sec dev"
              >
                {g.name}
              </GroupHead>
              {devOpen &&
                g.dirs.map((d) => {
                  const dirOpen = !collapsed.has(d.key);
                  return (
                    <section key={d.key} aria-label={d.workdir}>
                      <GroupHead
                        open={dirOpen}
                        waiting={d.waiting}
                        onToggle={() => toggle(d.key)}
                        className="sec dir"
                        title={d.workdir}
                      >
                        {d.name}
                      </GroupHead>
                      {dirOpen &&
                        d.tasks.map((t) => (
                          <TaskItem
                            key={t.key}
                            task={t}
                            on={t.key === props.selected}
                            now={props.now}
                            onSelect={props.onSelect}
                          />
                        ))}
                    </section>
                  );
                })}
            </section>
          );
        })}
      </nav>
      <div className="side-foot">
        <div className="nodes-mini">
          {devices.map((d) => (
            <span key={d.key}>
              <i className={`nd${d.on ? '' : ' off'}`} />
              {d.name}
            </span>
          ))}
        </div>
        <button
          className={`foot-row${props.settingsOpen ? ' on' : ''}`}
          onClick={props.onSettings}
        >
          <Icon name="settings" />
          设置
        </button>
      </div>
    </aside>
  );
}

// A folded group still shows how many of its tasks wait for you, so approvals are not missed.
function GroupHead(props: {
  open: boolean;
  waiting: number;
  onToggle: () => void;
  className: string;
  title?: string;
  children: string;
}) {
  return (
    <button
      className={`${props.className}${props.open ? ' open' : ''}`}
      aria-expanded={props.open}
      title={props.title}
      onClick={props.onToggle}
    >
      <span className="chev">
        <Icon name="chevron" size={12} />
      </span>
      <span className="name">{props.children}</span>
      {!props.open && props.waiting > 0 && (
        <span className="wait tnum" aria-label={`${props.waiting} 个等你处理`}>
          {props.waiting}
        </span>
      )}
    </button>
  );
}

function TaskItem(props: {
  task: DeviceTask;
  on: boolean;
  now: Date;
  onSelect: (id: string) => void;
}) {
  const t = props.task;
  const finished = t.status === 'idle' || t.status === 'interrupted';
  const sub = subtitle(t);
  return (
    <button
      className={`item${props.on ? ' on' : ''}${finished ? ' muted' : ''}`}
      onClick={() => props.onSelect(t.key)}
    >
      <StatusIcon task={t} />
      <div style={{ minWidth: 0 }}>
        <div className="t">{t.title}</div>
        {sub && <div className="s">{sub}</div>}
      </div>
      <span className="time">{relativeTime(t.updated_at, props.now)}</span>
    </button>
  );
}
