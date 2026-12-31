import { createContext, type ReactNode, useContext } from 'react';
import { unchecked } from '../../shared/board';
import { moreText } from '../../shared/bosswork';
import { relativeTime } from '../../shared/format';
import { unreadText } from '../../shared/seen';
import {
  type Given,
  isPinned,
  type Row,
  rowNote,
  type Section,
} from '../../shared/sessionlist';
import { type DeviceTask, onlyBackground } from '../../shared/state';
import { waitNow } from '../../shared/waits';
import { Icon } from './Icon';
import { ProjectIcon } from './ProjectIcon';
import { TitleEditor } from './TitleEditor';
import { Waited, WaitIcon } from './Waits';

// Unchecked has the ids of the tasks whose work a boss has yet to check: they are at rest, but nothing is over.
export const Unchecked = createContext<ReadonlySet<string>>(new Set());

export function StatusIcon({
  task,
  offline,
  yours,
}: {
  task: DeviceTask;
  offline?: boolean;
  // It is at rest, but there to be looked at.
  yours?: boolean;
}) {
  // What it was doing when last seen is not news any more.
  const background = onlyBackground(task);
  const finished = useContext(Unchecked).has(task.id);
  if (
    offline &&
    (task.status === 'running' || task.status === 'waiting' || background)
  )
    return (
      <span className="ic muted">
        <i className="nd hollow" />
      </span>
    );
  if (waitNow(task, () => !offline))
    return (
      <span className="ic muted">
        <WaitIcon />
      </span>
    );
  switch (yours && task.status === 'idle' ? 'waiting' : task.status) {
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
      return background ? (
        <span className="ic">
          <span className="spin" />
        </span>
      ) : finished ? (
        <span
          className="ic settled"
          role="img"
          aria-label={unchecked}
          title={unchecked}
        >
          <Icon name="check-ring" />
        </span>
      ) : (
        <span className="ic done">
          <Icon name="check" />
        </span>
      );
  }
}

export function DeviceTag(props: { name: string; online: boolean }) {
  return (
    <span className={`devtag${props.online ? '' : ' off'}`} title={props.name}>
      <i className={`nd${props.online ? '' : ' hollow'}`} />
      <b>{props.name}</b>
    </span>
  );
}

// The mark of what ended while the user was not looking.
export const UnseenDot = () => (
  <i className="unseen" role="img" aria-label="还没看过" title="还没看过" />
);

// UnreadCount is how many answers of a boss the user has not read (decision 0235); nothing for none.
export const UnreadCount = ({ n }: { n: number }) =>
  n > 0 ? (
    <b className="unread" role="img" aria-label={`${n} 条没看过`}>
      {unreadText(n)}
    </b>
  ) : null;

// What every row needs to know besides its own task.
export type RowContext = {
  me: string;
  now: Date;
  selected: string | null;
  // The task being renamed in the list, by key.
  editing: string | null;
  deviceName: (device: string) => string;
  deviceOnline: (device: string) => boolean;
  // The tasks being deleted, by key.
  deleting: ReadonlySet<string>;
  // The title of the task this one was forked from; '' when that task is gone.
  forkedFrom: (t: DeviceTask) => string | undefined;
  // It ended and the user has not looked since.
  unseen: (t: DeviceTask) => boolean;
  // How many answers of a boss, or in a talk with one, they have not read; 0 for any other task.
  unread: (t: DeviceTask) => number;
  // asked leads to what the task waits for.
  onSelect: (key: string, at?: 'asked') => void;
  onMenu: (t: DeviceTask, x: number, y: number) => void;
  onRename: (t: DeviceTask, title: string) => void;
  onEdited: () => void;
};

// RowNotes is the line below a task's title: where it is and how it is doing, or note instead of the latter.
export function RowNotes({
  row,
  note,
  c,
}: {
  row: Row;
  note?: ReactNode;
  c: RowContext;
}) {
  const t = row.task;
  const wait = waitNow(t, () => !row.offline);
  const sub =
    note ??
    (wait ? (
      <Waited wait={wait} />
    ) : row.brief && t.status === 'running' ? (
      ''
    ) : (
      rowNote(t, c.me, row.offline)
    ));
  let parts: [string, ReactNode][] = [];
  const place = [
    row.project,
    row.device === undefined ? undefined : c.deviceName(row.device),
  ].filter(Boolean);
  // One text, which is cut as a whole where there is no room for it.
  if (row.brief && place.length) parts.push(['place', place.join(' · ')]);
  if (row.project !== undefined && !row.brief)
    parts.push(['project', row.project]);
  if (row.device !== undefined && !row.brief)
    parts.push([
      'device',
      <DeviceTag
        name={c.deviceName(row.device)}
        online={c.deviceOnline(row.device)}
      />,
    ]);
  if (t.branch && !row.brief)
    parts.push([
      'branch',
      <span className="t-branch" title={`分支 ${t.branch}`}>
        <Icon name="branch" size={11} />
        {t.branch}
      </span>,
    ]);
  if (row.boss && !row.brief)
    parts.push([
      'boss',
      <span className="bosstag" title={`${row.boss}派出的`}>
        {row.boss}
      </span>,
    ]);
  if (sub)
    parts.push([
      'sub',
      <span className={t.status === 'error' ? 'er' : undefined}>{sub}</span>,
    ]);
  if (c.deleting.has(t.key)) parts = [['sub', '正在删除…']];
  if (parts.length === 0) return null;
  const line = (list: [string, ReactNode][]) => (
    <span className={`s${row.brief ? ' brief' : ''}`}>
      {list.map(([key, part], i) => (
        <span key={key} className={`sp${key === 'sub' ? ' how' : ''}`}>
          {i > 0 && <span className="sep"> · </span>}
          {part}
        </span>
      ))}
    </span>
  );
  // How long it waits would have no room behind where it is.
  return wait && note === undefined && parts.length > 1 ? (
    <>
      {line(parts.slice(-1))}
      {line(parts.slice(0, -1))}
    </>
  ) : (
    line(parts)
  );
}

export function SessionRow({
  row,
  note,
  yours,
  c,
}: {
  row: Row;
  // The board has it wait for the user, whatever its own state is.
  yours?: boolean;
  // Said instead of its state.
  note?: ReactNode;
  c: RowContext;
}) {
  const t = row.task;
  const on = t.key === c.selected ? ' on' : '';
  if (c.editing === t.key)
    return (
      <div className={`item editing${on}`}>
        <StatusIcon task={t} offline={row.offline} />
        <TitleEditor
          className="t-input"
          value={t.title}
          onSave={(title) => c.onRename(t, title)}
          onClose={c.onEdited}
        />
      </div>
    );
  const finished =
    (t.status === 'idle' && !yours && !onlyBackground(t)) ||
    t.status === 'interrupted';
  const from = c.forkedFrom(t);
  const going = c.deleting.has(t.key);
  return (
    <button
      className={`item${on}${row.offline || going ? ' off' : finished ? ' muted' : ''}`}
      title={row.offline ? '设备离线' : undefined}
      onClick={() => c.onSelect(t.key)}
      onContextMenu={(e) => {
        e.preventDefault();
        c.onMenu(t, e.clientX, e.clientY);
      }}
    >
      <StatusIcon task={t} offline={row.offline} yours={yours} />
      <div style={{ minWidth: 0 }}>
        <div className="t">
          {from !== undefined && (
            <span
              className="t-fork"
              role="img"
              aria-label="分叉出来的任务"
              title={from ? `从「${from}」分叉` : '从另一个任务分叉'}
            >
              <Icon name="fork" size={11} />
            </span>
          )}
          {t.title}
        </div>
        <RowNotes row={row} note={note} c={c} />
      </div>
      <span className="time">
        {c.unread(t) > 0 ? (
          <UnreadCount n={c.unread(t)} />
        ) : (
          c.unseen(t) && <UnseenDot />
        )}
        {isPinned(t, c.me) && (
          <span role="img" aria-label="已置顶" title="已置顶">
            <Icon name="pin" size={11} />
          </span>
        )}
        {relativeTime(row.time, c.now)}
      </span>
    </button>
  );
}

// A group of rows under a heading that folds it.
export function Group(props: {
  name: string;
  label?: string;
  open: boolean;
  onToggle: () => void;
  title?: string;
  // A letter icon for a project.
  icon?: string;
  muted?: boolean;
  off?: boolean;
  // Told by the heading while it is folded: the task on screen is in it, or something the user has not looked at.
  here?: boolean;
  unseen?: boolean;
  // What stands at the end of the heading; the actions take its place under the mouse.
  aside?: ReactNode;
  actions?: ReactNode;
  // Keeps the actions shown while their menu is open.
  busy?: boolean;
  children: ReactNode;
}) {
  return (
    <section aria-label={props.label ?? props.name}>
      <div
        className={`sec-row${props.busy ? ' pinned' : ''}${props.here && !props.open ? ' here' : ''}`}
      >
        <button
          className={`sec dev${props.open ? ' open' : ''}${props.off ? ' off' : ''}`}
          aria-expanded={props.open}
          title={props.title}
          onClick={props.onToggle}
        >
          <span className="chev">
            <Icon name="chevron" size={12} />
          </span>
          {props.icon !== undefined && (
            <ProjectIcon name={props.icon} size={14} />
          )}
          <span className="name">{props.name}</span>
          {props.unseen && !props.open && <UnseenDot />}
          {props.muted && (
            <span
              className="sec-muted"
              role="img"
              aria-label="已开启消息免打扰"
              title="已开启消息免打扰"
            >
              <Icon name="bell-off" size={12} />
            </span>
          )}
          {props.aside && <span className="aside">{props.aside}</span>}
        </button>
        {props.actions && <div className="sec-acts">{props.actions}</div>}
      </div>
      {props.open && props.children}
    </section>
  );
}

// The rows of a section, and the line that shows or folds the rest of a long one.
export function SectionRows(props: {
  section: Section;
  expanded: boolean;
  onExpand: () => void;
  c: RowContext;
  // Stands below them.
  children?: ReactNode;
}) {
  const { section: s } = props;
  return (
    <>
      {s.rows.map((r) => (
        <SessionRow key={r.task.key} row={r} c={props.c} />
      ))}
      {s.more > 0 ? (
        <button className="rest" onClick={props.onExpand}>
          {s.moreUnseen && <UnseenDot />}
          {moreText(s.more, '个')}
        </button>
      ) : (
        props.expanded && (
          <button className="rest" onClick={props.onExpand}>
            收起
          </button>
        )
      )}
      {props.children}
    </>
  );
}

// GivenRows is the one line of a group for what bosses gave away in it, which opens in place (decision 0293).
export function GivenRows(props: {
  given: Given;
  // From givenLine.
  line: { text: string; failed: string; yours: boolean };
  open: boolean;
  onToggle: () => void;
  // All of them show, and not only the first.
  expanded: boolean;
  onExpand: () => void;
  // What a row says instead of its state, and whether it waits for the user.
  note: (t: DeviceTask) => string | undefined;
  yours: (t: DeviceTask) => boolean;
  c: RowContext;
}) {
  const { given: g, line, open, c } = props;
  const here = g.tasks.some((t) => t.key === c.selected);
  return (
    <>
      <button
        className={`given${here && !open ? ' here' : ''}`}
        aria-expanded={open}
        onClick={props.onToggle}
      >
        <span className="ic">
          <Icon name="bot" size={14} />
        </span>
        <span>
          {line.text}
          {line.failed && (
            <>
              {' · '}
              <span className="er">{line.failed}</span>
            </>
          )}
        </span>
        {line.yours ? (
          <i className="aw" role="img" aria-label="有等你的" />
        ) : (
          g.unseen && !open && <UnseenDot />
        )}
        <span className="chev">
          <Icon name="chevron" size={12} />
        </span>
      </button>
      {open && (
        <div className="given-in">
          {g.rows.map((r) => (
            <SessionRow
              key={r.task.key}
              row={r}
              note={props.note(r.task)}
              yours={props.yours(r.task)}
              c={c}
            />
          ))}
          {g.more > 0 ? (
            <button className="rest" onClick={props.onExpand}>
              {moreText(g.more, '件')}
            </button>
          ) : (
            props.expanded && (
              <button className="rest" onClick={props.onExpand}>
                收起
              </button>
            )
          )}
        </div>
      )}
    </>
  );
}
