import { agentShort, relativeTime } from '../../shared/format';
import { Icon } from './Icon';
import { useEffect, useRef, useState } from 'react';
import { TitleEditor } from './TitleEditor';
import { type DeviceTask, groupTasks } from '../../shared/state';
import { ProjectIcon } from './ProjectIcon';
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
  onRename: (task: DeviceTask, title: string) => void;
  onNew: () => void;
  info: Info | null;
  online: boolean;
  devices: Device[];
  settingsOpen: boolean;
  onSettings: () => void;
  now: Date;
  projectName?: (device: string, workdir: string) => string | undefined;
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
    props.projectName,
  );
  const [collapsed, setCollapsed] = useState(() =>
    loadCollapsed(window.localStorage),
  );
  const [menu, setMenu] = useState<{
    key: string;
    x: number;
    y: number;
  } | null>(null);
  const [editing, setEditing] = useState<string | null>(null);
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
            <div className="empty-hint">新建的任务会按设备和项目排在这里</div>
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
                        icon={d.project ? d.name.split(' · ')[0] : undefined}
                      >
                        {d.name}
                      </GroupHead>
                      {dirOpen &&
                        d.tasks.map((t) =>
                          editing === t.key ? (
                            <div
                              key={t.key}
                              className={`item editing${t.key === props.selected ? ' on' : ''}`}
                            >
                              <StatusIcon task={t} />
                              <TitleEditor
                                className="t-input"
                                value={t.title}
                                onSave={(title) => props.onRename(t, title)}
                                onClose={() => setEditing(null)}
                              />
                            </div>
                          ) : (
                            <TaskItem
                              key={t.key}
                              task={t}
                              on={t.key === props.selected}
                              now={props.now}
                              onSelect={props.onSelect}
                              onMenu={(x, y) => setMenu({ key: t.key, x, y })}
                            />
                          ),
                        )}
                    </section>
                  );
                })}
            </section>
          );
        })}
      </nav>
      {menu && (
        <TaskMenu
          x={menu.x}
          y={menu.y}
          onRename={() => {
            setEditing(menu.key);
            setMenu(null);
          }}
          onClose={() => setMenu(null)}
        />
      )}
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
  // Project name to draw a letter icon for; plain directories get none.
  icon?: string;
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
      {props.icon !== undefined && <ProjectIcon name={props.icon} size={14} />}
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
  onMenu: (x: number, y: number) => void;
}) {
  const t = props.task;
  const finished = t.status === 'idle' || t.status === 'interrupted';
  const sub = subtitle(t);
  return (
    <button
      className={`item${props.on ? ' on' : ''}${finished ? ' muted' : ''}`}
      onClick={() => props.onSelect(t.key)}
      onContextMenu={(e) => {
        e.preventDefault();
        props.onMenu(e.clientX, e.clientY);
      }}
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

// A drawn menu rather than Electron's, so it looks like the rest of the app and e2e can reach it.
function TaskMenu(props: {
  x: number;
  y: number;
  onRename: () => void;
  onClose: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const close = useRef(props.onClose);
  close.current = props.onClose;
  useEffect(() => {
    ref.current?.querySelector('button')?.focus();
    const down = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) close.current();
    };
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close.current();
    };
    const gone = () => close.current();
    window.addEventListener('mousedown', down);
    window.addEventListener('keydown', key);
    window.addEventListener('blur', gone);
    window.addEventListener('resize', gone);
    return () => {
      window.removeEventListener('mousedown', down);
      window.removeEventListener('keydown', key);
      window.removeEventListener('blur', gone);
      window.removeEventListener('resize', gone);
    };
  }, []);
  return (
    <div
      ref={ref}
      className="ctx-menu"
      role="menu"
      aria-label="任务操作"
      style={{ left: props.x, top: Math.min(props.y, window.innerHeight - 48) }}
    >
      <button role="menuitem" onClick={props.onRename}>
        <Icon name="pen" size={14} />
        重命名
      </button>
    </div>
  );
}
