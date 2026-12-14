import { agentShort, relativeTime } from './format';
import { Icon } from './Icon';
import { groupTasks } from './state';
import type { Info, Task } from './types';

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
  tasks: Task[];
  selected: string | null;
  onSelect: (id: string) => void;
  onNew: () => void;
  info: Info | null;
  online: boolean;
  now: Date;
}) {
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
              const sub = subtitle(t);
              return (
                <button
                  key={t.id}
                  className={`item${t.id === props.selected ? ' on' : ''}${finished ? ' muted' : ''}`}
                  onClick={() => props.onSelect(t.id)}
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
          <i className={`nd${props.online ? '' : ' off'}`} />
          {props.info?.name ?? '本机'}
        </div>
      </div>
    </aside>
  );
}
