import { agentShort, relativeTime } from '../../shared/format';
import { Icon } from './Icon';
import { type DeviceTask, groupTasks } from '../../shared/state';
import { sortDevices } from '../../shared/devices';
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
  const groups = groupTasks(props.tasks, props.now);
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
            <div className="empty-hint">新建的任务会按状态排在这里</div>
          </>
        )}
        {groups.map((g) => (
          <section key={g.title} aria-label={g.title}>
            <div className="sec">
              {g.title} <span className="tnum">{g.tasks.length}</span>
            </div>
            {g.tasks.map((t) => {
              const finished =
                t.status === 'idle' || t.status === 'interrupted';
              const sub = [
                t.device ? props.deviceName(t.device) : '',
                subtitle(t),
              ]
                .filter(Boolean)
                .join(' · ');
              return (
                <button
                  key={t.key}
                  className={`item${t.key === props.selected ? ' on' : ''}${finished ? ' muted' : ''}`}
                  onClick={() => props.onSelect(t.key)}
                >
                  <StatusIcon task={t} />
                  <div style={{ minWidth: 0 }}>
                    <div className="t">{t.title}</div>
                    {sub && <div className="s">{sub}</div>}
                  </div>
                  <span className="time">
                    {relativeTime(t.updated_at, props.now)}
                  </span>
                </button>
              );
            })}
          </section>
        ))}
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
