import {
  memo,
  type ReactNode,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { fullTime, relativeTime } from '../../shared/format';
import type { SameProject } from '../../shared/sameproject';
import { roundDone } from '../../shared/notify';
import { isPinned } from '../../shared/sessionlist';
import { activeAt, type DeviceTask, onlyBackground } from '../../shared/state';
import type { Event } from '../../shared/types';
import type { Bulk } from './bulkrun';
import { ConfirmDialog } from './ConfirmDialog';
import { Icon } from './Icon';
import { Menu, type MenuEntry } from './Menu';
import { ProjectIcon } from './ProjectIcon';
import { RecordDialog } from './RecordDialog';
import { DeviceTag, StatusIcon } from './SessionList';
import {
  bulkDelete,
  bulkPlan,
  type BulkPlan,
  type BulkVerb,
  choose,
  isFiltered,
  noFilter,
  projectChoices,
  projectOf,
  sortBy,
  type SortKey,
  type TableFilter,
  tableRows,
  type TableSort,
  undoOf,
  whereOffline,
  withWorktree,
} from '../../shared/sessiontable';

// Rows drawn at first, and added each time the end comes into view.
const page = 100;

const idleChoices: [number, string][] = [
  [0, '不限'],
  [7, '7 天以前'],
  [30, '30 天以前'],
  [90, '90 天以前'],
];
const stateChoices: [TableFilter['state'], string][] = [
  ['all', '全部'],
  ['open', '未归档'],
  ['archived', '已归档'],
];
const doing = {
  delete: '正在删除',
  archive: '正在归档',
  unarchive: '正在取消归档',
};

export type SessionsProps = {
  tasks: DeviceTask[];
  // The user's own id, '' until known.
  me: string;
  now: Date;
  // Every device there is something of, in the order to show them.
  order: string[];
  deviceName: (device: string) => string;
  deviceOnline: (device: string) => boolean;
  // Whether the device is the user's own, not one shared with them.
  owns: (device: string) => boolean;
  same: Map<string, SameProject>;
  bulk: Bulk;
  events: Record<string, Event[]>;
  loaded: Record<string, true>;
  complete: Record<string, true>;
  onOpenTask: (key: string) => void;
};

// The settings page to look through every task and clean them up: narrow the table down, pick rows, then one button
// for all of them (design section 6).
export function SessionsPage(props: SessionsProps) {
  const { tasks, me, now, same, bulk, deviceName, deviceOnline } = props;
  const [filter, setFilter] = useState<TableFilter>(noFilter);
  const [sort, setSort] = useState<TableSort>({ by: 'activity', up: false });
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set());
  const [limit, setLimit] = useState(page);
  const [asking, setAsking] = useState(false);
  const [reading, setReading] = useState<string | null>(null);

  const rows = useMemo(
    () => tableRows(tasks, filter, sort, same, now),
    [tasks, filter, sort, same, now],
  );
  const projects = useMemo(() => projectChoices(tasks, same), [tasks, same]);
  const manyDevices = props.order.length > 1;
  const filtered = isFiltered(filter);

  // Only what can be seen in the table can be picked, so nothing out of sight is ever deleted.
  const change = (f: TableFilter) => {
    const shown = new Set(
      tableRows(tasks, f, sort, same, now).map((t) => t.key),
    );
    setFilter(f);
    setPicked((p) => new Set([...p].filter((k) => shown.has(k))));
    setLimit(page);
  };
  const narrow = (f: Partial<TableFilter>) => change({ ...filter, ...f });

  const { open, chosen, all } = choose(rows, picked, deviceOnline);
  // Also while the question is open: a task somebody goes on with meanwhile may leave the table.
  const deletion = bulkPlan('delete', chosen, me, deviceOnline);
  const nothing = deletion.take.length === 0;
  useEffect(() => {
    if (nothing) setAsking(false);
  }, [nothing]);
  const pick = useCallback(
    (key: string, on: boolean) =>
      setPicked((p) => {
        const next = new Set(p);
        if (on) next.add(key);
        else next.delete(key);
        return next;
      }),
    [],
  );

  const start = async (
    verb: BulkVerb,
    plan: BulkPlan,
    worktree?: (t: DeviceTask) => boolean,
  ) => {
    const { done } = await bulk.start(verb, plan, worktree);
    // What was not done stays picked, with the reason beside it.
    setPicked((p) => new Set([...p].filter((k) => !done.includes(k))));
  };

  const undo = bulk.last && undoOf(bulk.last, tasks);
  const record = reading === null ? undefined : tasks.find(keyIs(reading));
  const offline = whereOffline(tasks, deviceOnline, deviceName);
  const head = (by: SortKey, label: string) => (
    <th
      className={by === 'title' ? undefined : 'tm'}
      aria-sort={sort.by !== by ? 'none' : sort.up ? 'ascending' : 'descending'}
    >
      <button onClick={() => setSort(sortBy(sort, by))}>
        {label}
        {sort.by === by && <Icon name={sort.up ? 'up' : 'down'} size={11} />}
      </button>
    </th>
  );

  return (
    <section className="ses" aria-label="任务和对话">
      <div className="ses-sum">
        <span>
          <b>{tasks.length}</b> 个
        </span>
        <span>
          <b>{tasks.filter((t) => t.archived).length}</b> 个已归档
        </span>
        {offline && <span>{offline}</span>}
      </div>
      <Filters
        filter={filter}
        devices={manyDevices ? props.order : []}
        deviceName={deviceName}
        projects={projects}
        onChange={narrow}
      />
      {bulk.last && (
        <div className="ses-done" role="status">
          <div className="grow">
            {bulk.last.text}
            {bulk.last.left.map((l) => (
              <div key={l} className="meta">
                {l}
              </div>
            ))}
          </div>
          {undo && (
            <button
              className="hbtn"
              onClick={() => void start(undo.verb, undo.plan)}
            >
              撤销
            </button>
          )}
          <button className="ibtn" aria-label="知道了" onClick={bulk.putAway}>
            <Icon name="close" size={14} />
          </button>
        </div>
      )}
      <div className="grp ses-card">
        {rows.length === 0 ? (
          <div className="ses-none">
            {filtered ? '没有符合条件的任务和对话' : '还没有任务和对话'}
            {filtered && (
              <button className="btn sm" onClick={() => change(noFilter)}>
                清除筛选
              </button>
            )}
          </div>
        ) : (
          <table className={`ses-t${manyDevices ? '' : ' one'}`}>
            <colgroup>
              <col className="c-ck" />
              <col />
              <col className="c-where" />
              <col className="c-st" />
              <col className="c-tm c-made" />
              <col className="c-tm" />
            </colgroup>
            <thead>
              <tr>
                <th className="ck">
                  <Tick
                    label="全选筛选出来的"
                    checked={all}
                    some={chosen.length > 0}
                    disabled={open.length === 0}
                    onChange={(on) =>
                      setPicked(new Set(on ? open.map((t) => t.key) : []))
                    }
                  />
                </th>
                {head('title', '标题')}
                <th>{manyDevices ? '设备 · 项目' : '项目'}</th>
                <th>状态</th>
                {head('created', '创建')}
                {head('activity', '最近活动')}
              </tr>
            </thead>
            <tbody>
              {rows.slice(0, limit).map((t) => (
                <TableRow
                  key={t.key}
                  task={t}
                  me={me}
                  online={deviceOnline(t.device)}
                  picked={picked.has(t.key)}
                  device={manyDevices ? deviceName(t.device) : ''}
                  project={projectOf(t, same).name}
                  made={relativeTime(t.created_at, now)}
                  active={relativeTime(activeAt(t), now)}
                  failed={bulk.last?.failed[t.key]}
                  onPick={pick}
                  onRead={setReading}
                />
              ))}
            </tbody>
          </table>
        )}
        <More
          shown={Math.min(limit, rows.length)}
          of={rows.length}
          filtered={filtered}
          onMore={() => setLimit((n) => n + page)}
        />
      </div>
      {bulk.running ? (
        <div className="ses-bar" role="status">
          <span className="spin" />
          {doing[bulk.running.verb]} {bulk.running.finished} /{' '}
          {bulk.running.total}
        </div>
      ) : (
        chosen.length > 0 && (
          <Actions
            picked={chosen}
            away={all ? rows.length - open.length : 0}
            me={me}
            online={deviceOnline}
            onDelete={() => setAsking(true)}
            onStart={(verb, plan) => void start(verb, plan)}
          />
        )
      )}
      {asking && !nothing && (
        <BulkDeleteDialog
          plan={deletion}
          tasks={tasks}
          me={me}
          owns={props.owns}
          onCancel={() => setAsking(false)}
          onConfirm={(worktrees) => {
            setAsking(false);
            void start('delete', deletion, withWorktree(worktrees, props.owns));
          }}
        />
      )}
      {reading !== null && (
        <RecordDialog
          task={record}
          events={props.events[reading]}
          loaded={!!props.loaded[reading]}
          complete={!!props.complete[reading]}
          online={!!record && deviceOnline(record.device)}
          deviceName={record && manyDevices ? deviceName(record.device) : ''}
          project={record ? projectOf(record, same).name : ''}
          now={now}
          onOpenTask={() => props.onOpenTask(reading)}
          onClose={() => setReading(null)}
        />
      )}
    </section>
  );
}

const keyIs = (key: string) => (t: DeviceTask) => t.key === key;

function Filters(props: {
  filter: TableFilter;
  devices: string[];
  deviceName: (device: string) => string;
  projects: { key: string; name: string }[];
  onChange: (f: Partial<TableFilter>) => void;
}) {
  const { filter: f, onChange } = props;
  const one = (
    label: string,
    checked: boolean,
    set: Partial<TableFilter>,
    project?: string,
  ) => ({ label, checked, onPick: () => onChange(set), project });
  return (
    <div className="ses-filters">
      {props.devices.length > 0 && (
        <Pick
          label="设备"
          value={f.device === undefined ? '全部' : props.deviceName(f.device)}
          items={[
            one('全部', f.device === undefined, { device: undefined }),
            ...props.devices.map((d) =>
              one(props.deviceName(d), f.device === d, { device: d }),
            ),
          ]}
        />
      )}
      <Pick
        label="项目"
        value={
          props.projects.find((p) => p.key === f.project)?.name ??
          (f.project === undefined ? '全部' : '已经没有了')
        }
        items={[
          one('全部', f.project === undefined, { project: undefined }),
          ...props.projects.map((p) =>
            one(
              p.name,
              f.project === p.key,
              { project: p.key },
              p.key === 'chats' ? undefined : p.name,
            ),
          ),
        ]}
      />
      <div className="pv-seg" role="group" aria-label="归档">
        {stateChoices.map(([state, label]) => (
          <button
            key={state}
            className={f.state === state ? 'on' : undefined}
            aria-pressed={f.state === state}
            onClick={() => onChange({ state })}
          >
            {label}
          </button>
        ))}
      </div>
      <Pick
        label="最近活动"
        value={idleChoices.find(([n]) => n === f.idleDays)![1]}
        items={idleChoices.map(([n, label]) =>
          one(label, f.idleDays === n, { idleDays: n }),
        )}
      />
      <label className="ses-find">
        <Icon name="search" size={13} />
        <TitleInput value={f.title} onChange={(title) => onChange({ title })} />
      </label>
    </div>
  );
}

// TitleInput waits for an input method to finish a word: the letters typed for it match nothing, and what is filtered out
// is not picked any more.
function TitleInput(props: {
  value: string;
  onChange: (title: string) => void;
}) {
  const { value, onChange } = props;
  const [typing, setTyping] = useState<string | null>(null);
  return (
    <input
      aria-label="按标题筛选"
      placeholder="按标题筛选"
      value={typing ?? value}
      spellCheck={false}
      onChange={(e) =>
        (e.nativeEvent as InputEvent).isComposing
          ? setTyping(e.target.value)
          : onChange(e.target.value)
      }
      onCompositionEnd={(e) => {
        setTyping(null);
        onChange(e.currentTarget.value);
      }}
    />
  );
}

// Pick is a button that says what is chosen and opens the other choices.
function Pick(props: { label: string; value: string; items: MenuEntry[] }) {
  const [at, setAt] = useState<{ x: number; y: number } | null>(null);
  return (
    <>
      <button
        className="ses-pick"
        aria-haspopup="menu"
        aria-expanded={at !== null}
        onClick={(e) => {
          const r = e.currentTarget.getBoundingClientRect();
          setAt(at ? null : { x: r.left, y: r.bottom + 4 });
        }}
      >
        {props.label} <b>{props.value}</b>
        <Icon name="chevron" size={12} />
      </button>
      {at && (
        <Menu
          x={at.x}
          y={at.y}
          label={props.label}
          items={props.items}
          onClose={() => setAt(null)}
        />
      )}
    </>
  );
}

function Tick(props: {
  label: string;
  checked: boolean;
  some?: boolean;
  disabled?: boolean;
  onChange: (on: boolean) => void;
}) {
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (ref.current) ref.current.indeterminate = !!props.some && !props.checked;
  });
  return (
    <label className="ses-tick">
      <input
        ref={ref}
        type="checkbox"
        aria-label={props.label}
        checked={props.checked}
        disabled={props.disabled}
        onChange={(e) => props.onChange(e.target.checked)}
      />
    </label>
  );
}

const statusText = (t: DeviceTask, mine: boolean) =>
  ({
    idle: onlyBackground(t) ? '后台运行中' : roundDone,
    running: '运行中',
    waiting: mine ? '等你处理' : `等${t.created_by_name || '对方'}处理`,
    error: '出错',
    interrupted: '已中断',
  })[t.status];

// One row, drawn again only when something in it changes: the list has all tasks there are.
const TableRow = memo(function TableRow(props: {
  task: DeviceTask;
  me: string;
  online: boolean;
  picked: boolean;
  // '' when there is only one.
  device: string;
  project: string;
  made: string;
  active: string;
  // Why the last run left it alone.
  failed?: string;
  onPick: (key: string, on: boolean) => void;
  onRead: (key: string) => void;
}) {
  const { task: t, online } = props;
  const mine = !t.created_by || t.created_by === props.me;
  const maker = t.created_by_name || '别人';
  const locked = !online
    ? '设备离线，连上后才能看'
    : mine
      ? ''
      : `${maker}建的，内容只有${t.created_by_name || '对方'}自己能看`;
  let status: ReactNode;
  if (props.failed)
    status = (
      <span className="ses-st err" title={props.failed}>
        <Icon name="alert" size={12} />
        <span>{props.failed}</span>
      </span>
    );
  else if (!online)
    status = (
      <span className="ses-st off">
        <Icon name="wifi-off" size={12} />
        设备离线
      </span>
    );
  else
    status = (
      <span className={`ses-st${t.status === 'error' ? ' err' : ''}`}>
        <StatusIcon task={t} />
        {statusText(t, mine)}
      </span>
    );
  return (
    <tr className={!online ? 'off' : props.picked ? 'picked' : undefined}>
      <td className="ck">
        <Tick
          label={`选中 ${t.title}`}
          checked={props.picked && online}
          disabled={!online}
          onChange={(on) => props.onPick(t.key, on)}
        />
      </td>
      <td>
        <span className="ses-title">
          {locked ? (
            <span className="locked" title={`${t.title}\n${locked}`}>
              {t.title}
            </span>
          ) : (
            <button
              title={`看「${t.title}」的会话记录`}
              onClick={() => props.onRead(t.key)}
            >
              {t.title}
            </button>
          )}
          {isPinned(t, props.me) && (
            <span className="pin" title="你置顶的" aria-label="你置顶的">
              <Icon name="pin" size={12} />
            </span>
          )}
          {!mine && <span className="tag">{maker}建的</span>}
        </span>
      </td>
      <td>
        <span className="ses-where">
          {props.device && <DeviceTag name={props.device} online={online} />}
          {!t.chat && <ProjectIcon name={props.project} size={14} />}
          <span className="ses-proj" title={t.chat ? undefined : t.workdir}>
            {props.project}
          </span>
        </span>
      </td>
      <td>
        <span className="ses-state">
          {status}
          {t.archived && <span className="tag">已归档</span>}
        </span>
      </td>
      <td className="tm" title={fullTime(t.created_at)}>
        {props.made}
      </td>
      <td className="tm" title={fullTime(activeAt(t))}>
        {props.active}
      </td>
    </tr>
  );
});

// More says how much of the table shows, and shows more once it is scrolled into view.
function More(props: {
  shown: number;
  of: number;
  filtered: boolean;
  onMore: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const more = useRef(props.onMore);
  more.current = props.onMore;
  const rest = props.of > props.shown;
  useEffect(() => {
    if (!rest || !ref.current) return;
    const o = new IntersectionObserver((e) => {
      if (e.some((x) => x.isIntersecting)) more.current();
    });
    o.observe(ref.current);
    return () => o.disconnect();
  }, [rest, props.shown]);
  if (props.of === 0 || (!rest && !props.filtered)) return null;
  const total = `${props.filtered ? '筛选出' : '一共'} ${props.of} 个`;
  return (
    <div ref={ref} className="ses-more">
      {rest ? `显示 ${props.shown} 个，${total}；往下滚动看更多` : total}
    </div>
  );
}

function Actions(props: {
  picked: DeviceTask[];
  // How many rows picking everything left out, because their device is offline.
  away: number;
  me: string;
  online: (device: string) => boolean;
  onDelete: () => void;
  onStart: (verb: BulkVerb, plan: BulkPlan) => void;
}) {
  const { picked } = props;
  const plan = (verb: BulkVerb) =>
    bulkPlan(verb, picked, props.me, props.online);
  const chats = picked.filter((t) => t.chat).length;
  const more = [
    chats && `其中 ${chats} 个是对话`,
    props.away && `${props.away} 个在离线设备上没选上`,
  ].filter(Boolean);
  const button = (
    verb: BulkVerb,
    label: ReactNode,
    className: string,
    run: (p: BulkPlan) => void,
  ) => {
    const p = plan(verb);
    return (
      <button
        className={className}
        disabled={p.take.length === 0}
        title={
          p.take.length
            ? undefined
            : `选中的都不能这样做：${[...new Set(p.skipped)].join('；')}`
        }
        onClick={() => run(p)}
      >
        {label}
      </button>
    );
  };
  return (
    <div className="ses-bar" role="toolbar" aria-label="对选中的操作">
      <span className="grow">
        <b>已选 {picked.length} 个</b>
        {more.length > 0 && <span className="meta">{more.join('，')}</span>}
      </span>
      {button('archive', '归档', 'btn secondary', (p) =>
        props.onStart('archive', p),
      )}
      {button('unarchive', '取消归档', 'btn secondary', (p) =>
        props.onStart('unarchive', p),
      )}
      <i className="vr" />
      {button(
        'delete',
        <>
          <Icon name="trash" size={13} />
          删除 {picked.length} 个
        </>,
        'btn del',
        props.onDelete,
      )}
    </div>
  );
}

function BulkDeleteDialog(props: {
  plan: BulkPlan;
  tasks: DeviceTask[];
  me: string;
  owns: (device: string) => boolean;
  onConfirm: (worktrees: boolean) => void;
  onCancel: () => void;
}) {
  const ask = bulkDelete(props.plan, props.tasks, props.me, props.owns);
  const [worktrees, setWorktrees] = useState(false);
  return (
    <ConfirmDialog
      danger
      title={ask.title}
      body={
        <>
          聊天记录和附件会从 Rift 里删掉，不能恢复。项目里的文件不受影响。
          {ask.list.length > 0 && (
            <ul>
              {ask.list.map((l) => (
                <li key={l}>{l}</li>
              ))}
            </ul>
          )}
        </>
      }
      confirmLabel={ask.confirm}
      onConfirm={() => props.onConfirm(worktrees)}
      onCancel={props.onCancel}
    >
      {ask.worktrees > 0 && (
        <div className="wt-choice">
          <label className="init-opt">
            <input
              type="checkbox"
              checked={worktrees}
              onChange={(e) => setWorktrees(e.target.checked)}
            />
            同时删除它们的 {ask.worktrees} 个 worktree 目录
          </label>
          <div className="fork-opt-s">里面有没提交改动的会保留。</div>
        </div>
      )}
      {ask.claude && (
        <div className="dialog-note">Claude Code 自己留的会话记录不会删。</div>
      )}
    </ConfirmDialog>
  );
}
