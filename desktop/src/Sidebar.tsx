import {
  type KeyboardEvent as ReactKeyboardEvent,
  type ReactNode,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { archiveAll } from '../../shared/archive';
import { ago } from '../../shared/devices';
import {
  bossFolds,
  type Fold,
  foldAllText,
  givenFold,
  isFolded,
  withFolds,
} from '../../shared/foldall';
import {
  type Place,
  projectOf,
  type SameProject,
} from '../../shared/sameproject';
import {
  CHATS,
  givenKey,
  needsYou,
  type Section,
  sessionList,
  type SessionList,
  viewLabel,
} from '../../shared/sessionlist';
import { recentRows } from '../../shared/recent';
import {
  aboutRows,
  givenLine,
  givenNote,
  markText,
  otherPage,
  pageMarks,
  type SidePage,
  sidePages,
} from '../../shared/sidepages';
import { isUnseen, type Seen, unreadOf } from '../../shared/seen';
import type { DeviceTask } from '../../shared/state';
import type { Device } from '../../shared/types';
import { tasksAway } from '../../shared/outofsight';
import { Bosses, type SideBoss } from './Bosses';
import { UpdateBanner } from './AppUpdate';
import { ConfirmDialog } from './ConfirmDialog';
import { type CutActions, CutOffCard } from './CutOff';
import { DeviceFilter } from './DeviceFilter';
import { Icon } from './Icon';
import {
  loadFolded,
  loadView,
  saveFolded,
  saveView,
  toggled,
  viewMenu,
} from './listview';
import { Menu } from './Menu';
import { PortsButton } from './PortsPanel';
import { Recent } from './Recent';
import { isWeb } from './platform';
import { isMuted, newIn, projectMenu } from '../../shared/projectmenu';
import {
  DeviceTag,
  GivenRows,
  Group,
  type RowContext,
  SectionRows,
  UnseenDot,
} from './SessionList';
import { type TaskAction, taskMenu } from './taskmenu';
import { SideWorks, workMenu } from './Works';
import type { HereWork } from '../../shared/workview';
import { type Asked, type Decide, Waiting } from './Waiting';
import { PlaceBeside } from './Workplace';
import { placeTitle } from '../../shared/workplace';

// How many tasks a group shows before the rest are folded away.
const LIMIT = 5;

type Open =
  | { kind: 'task'; key: string; recent: boolean; x: number; y: number }
  | { kind: 'project'; key: string; x: number; y: number }
  | { kind: 'work'; key: string; x: number; y: number }
  | { kind: 'view'; x: number; y: number };

export function Sidebar(props: {
  tasks: DeviceTask[];
  // The user's own id, '' until known.
  me: string;
  devices: Device[];
  // All of them, with what of their work is to show.
  bosses: SideBoss[];
  // The works something of which is on the devices that show, and what there is to say where they are listed.
  works: HereWork[];
  worksNotes: string[];
  // Those that were put away, as far as onArchived had them read.
  archivedWorks: HereWork[];
  onArchived: () => void;
  onRenameWork: (w: HereWork, title: string) => void;
  onArchiveWork: (w: HereWork) => void;
  // The page that shows where there are bosses.
  page: SidePage;
  onPage: (page: SidePage) => void;
  // How often a task was opened from elsewhere or here: it is brought into sight.
  came: number;
  // What the agent of a task says it is at.
  doing: (id: string) => string;
  // The devices tasks can be on, in the order to show them; '' is this one.
  order: string[];
  deviceName: (device: string) => string;
  deviceOnline: (device: string) => boolean;
  // Which folders on which devices are one project, by placeKey.
  same: Map<string, SameProject>;
  // The one device to show, if any.
  only: string | undefined;
  onOnly: (device: string | undefined) => void;
  selected: string | null;
  onSelect: (key: string, at?: 'asked') => void;
  // The same for a row of the page itself, which stays as it is.
  onSelectHere: (key: string, at?: 'asked') => void;
  onRename: (task: DeviceTask, title: string) => void;
  onAct: (task: DeviceTask, action: TaskAction) => void;
  // Whether what a task did on the board can be ended, or that be taken back.
  ending: (task: DeviceTask) => 'end' | 'unend' | undefined;
  // The tasks being deleted, by key.
  deleting: ReadonlySet<string>;
  // What each task that waits for the user asks, by key.
  asked: ReadonlyMap<string, Asked>;
  onDecide: Decide;
  cutActions: CutActions;
  // What the user has looked at, undefined until known.
  seen: Seen | undefined;
  recentHours: number;
  onDismiss: (tasks: DeviceTask[]) => void;
  onArchiveAll: (tasks: DeviceTask[]) => void;
  onNew: () => void;
  // Opens new task with the device, and the project when given, already chosen.
  onNewIn: (device: string, workdir?: string) => void;
  onProjectSettings: (device: string, workdir: string) => void;
  // Projects the user hid here, and those that send no notifications, by placeKey.
  hidden: ReadonlySet<string>;
  onHide: (places: Place[]) => void;
  muted: ReadonlySet<string>;
  onMute: (places: Place[], muted: boolean) => void;
  // Opens task search, limited to one project when given.
  onSearch: (scope?: { name: string; places: Place[] }) => void;
  boardOpen: boolean;
  // How many things on the board wait for the user.
  boardWaiting: number;
  onBoard: () => void;
  // Opens it at what is over.
  onOlder: () => void;
  settingsOpen: boolean;
  onSettings: () => void;
  // The ports of other devices open here, and the pages opened to others.
  ports: { count: number; shared: number; open: boolean; toggle: () => void };
  // The buttons in the row of the window's own.
  nav: ReactNode;
  now: Date;
}) {
  const { tasks, me, deviceOnline: online, deviceName, only } = props;
  const [archived, setArchived] = useState(false);
  const [view, setView] = useState(() => loadView(window.localStorage));
  const [folded, setFolded] = useState(() => loadFolded(window.localStorage));
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());
  const [menu, setMenu] = useState<Open | null>(null);
  // The task being renamed, and which of its two rows is: both would take the focus from each other.
  const [editing, setEditing] = useState<{
    key: string;
    recent: boolean;
  } | null>(null);
  const [confirm, setConfirm] = useState<Section | null>(null);

  const { same, hidden, order, selected, recentHours, seen, now } = props;
  // The conversation of a work that was put away is with the work.
  const putAway = new Set(
    props.archivedWorks.flatMap((w) => w.talkTask?.key ?? []),
  );
  // The app draws itself anew for every piece of an answer; the list only changes with what it is made of.
  const lay = (inArchive: boolean): SessionList =>
    sessionList({
      tasks: inArchive ? tasks.filter((t) => !putAway.has(t.key)) : tasks,
      archived: inArchive,
      view,
      device: only,
      me,
      online,
      same,
      hidden,
      order,
      deviceName,
      expanded,
      open: selected,
      limit: LIMIT,
      recentHours,
      seen,
      now,
    });
  const made = [
    tasks,
    view,
    only,
    me,
    online,
    same,
    hidden,
    order,
    deviceName,
    expanded,
    selected,
    recentHours,
    seen,
    now,
    props.archivedWorks,
  ];
  const list = useMemo(() => lay(archived), [archived, ...made]);
  const archivedCount = useMemo(
    () =>
      lay(true).sections.reduce((n, s) => n + s.total, 0) +
      props.archivedWorks.length,
    made,
  );
  const several = props.order.length > 1;

  const lastSeen = useMemo(
    () => new Map(props.devices.map((d) => [d.info.device_id, d.last_seen])),
    [props.devices],
  );
  const forkedFrom = (t: DeviceTask) =>
    t.forked_from_task_id
      ? (tasks.find(
          (s) => s.device === t.device && s.id === t.forked_from_task_id,
        )?.title ?? '')
      : undefined;
  const rowsIn = (recent: boolean): RowContext => ({
    me,
    now: props.now,
    selected: props.selected,
    editing: editing?.recent === recent ? editing.key : null,
    deviceName,
    deviceOnline: online,
    deleting: props.deleting,
    forkedFrom,
    unseen: (t) => isUnseen(t, me, seen),
    unread: (t) => unreadOf(t, seen),
    onSelect: props.onSelectHere,
    onMenu: (t, x, y) => setMenu({ kind: 'task', key: t.key, recent, x, y }),
    onRename: props.onRename,
    onEdited: () => setEditing(null),
  });
  const c = rowsIn(false);
  // What stands above both pages leads to the one a task is on.
  const top = { ...c, onSelect: props.onSelect };
  const shut = (folds: Fold[], on: boolean) =>
    setFolded((f) => saveFolded(window.localStorage, withFolds(f, folds, on)));
  const toggle = (fold: Fold) => shut([fold], !isFolded(folded, fold));
  // The works of a boss that was given up are still there to be looked at.
  const paged = !archived && props.bosses.length + props.works.length > 0;
  const page = paged ? props.page : 'tasks';
  const about = useMemo(() => aboutRows(props.bosses), [props.bosses]);
  const marks = useMemo(
    () =>
      pageMarks({
        tasks,
        bosses: props.bosses,
        works: props.works,
        device: only,
        me,
        online,
        seen,
        hidden,
      }),
    [tasks, props.bosses, props.works, only, me, online, seen, hidden],
  );
  // All on the page that folds; days do not.
  const folds: Fold[] =
    page === 'bosses'
      ? props.bosses
          .filter(
            (b) => b.shown.first.length || b.talks.some((t) => c.unread(t)),
          )
          .map(bossFolds)
      : list.sections
          .filter((s) => s.kind !== 'day')
          .flatMap((s): Fold[] => [
            [s.key],
            ...(s.given ? [givenFold(s.key)] : []),
          ]);
  const anyOpen = folds.some((f) => !isFolded(folded, f));

  const aside = (s: Section) => {
    if (s.kind === 'device') {
      const d = s.device ?? '';
      if (online(d))
        return (
          <>
            <i className="nd" /> 在线
          </>
        );
      const at = lastSeen.get(d);
      return (
        <>
          <i className="nd hollow" /> 离线{at ? ` · ${ago(at, props.now)}` : ''}
        </>
      );
    }
    if (s.devices.length === 1)
      return (
        <DeviceTag
          name={deviceName(s.devices[0])}
          online={online(s.devices[0])}
        />
      );
    return s.kind === 'project' && s.devices.length > 1
      ? `${s.devices.length} 台设备`
      : undefined;
  };
  const isProject = (s: Section) => !!s.places?.some((p) => p.project);
  const actions = (s: Section) => {
    if (archived) return undefined;
    if (s.kind === 'device')
      return (
        <button
          className="sec-act"
          aria-label={`在 ${s.name} 上新建任务`}
          title="新建任务"
          disabled={!online(s.device ?? '')}
          onClick={() => props.onNewIn(s.device ?? '')}
        >
          <Icon name="pen" size={13} />
        </button>
      );
    if (!isProject(s)) return undefined;
    const start = newIn({ tasks, places: s.places ?? [], online });
    return (
      <>
        <button
          className="sec-act"
          aria-label={`${s.name} 的更多操作`}
          aria-haspopup="menu"
          aria-expanded={menu?.kind === 'project' && menu.key === s.key}
          title="更多操作"
          onClick={(e) => {
            const r = e.currentTarget.getBoundingClientRect();
            setMenu(
              menu?.kind === 'project' && menu.key === s.key
                ? null
                : { kind: 'project', key: s.key, x: r.left, y: r.bottom + 4 },
            );
          }}
        >
          <Icon name="more" size={14} />
        </button>
        <button
          className="sec-act"
          aria-label={`在 ${s.name} 中新建任务`}
          title="新建任务"
          disabled={!start}
          onClick={() => start && props.onNewIn(start.device, start.path)}
        >
          <Icon name="pen" size={13} />
        </button>
      </>
    );
  };
  const section = (s: Section) => {
    const rows = (
      <SectionRows
        section={s}
        expanded={expanded.has(s.key) && s.total > LIMIT}
        onExpand={() => setExpanded((e) => toggled(e, s.key))}
        c={c}
      >
        {s.given && (
          <GivenRows
            given={s.given}
            line={givenLine(s.given, { about, me, online })}
            open={!isFolded(folded, givenFold(s.key))}
            onToggle={() => toggle(givenFold(s.key))}
            expanded={
              expanded.has(givenKey(s.key)) && s.given.tasks.length > LIMIT
            }
            onExpand={() => setExpanded((e) => toggled(e, givenKey(s.key)))}
            yours={(t) => !!about.get(t.key)?.yours}
            note={(t) => givenNote(t, about.get(t.key), props.doing(t.id))}
            c={c}
          />
        )}
      </SectionRows>
    );
    if (s.kind === 'day')
      return (
        <section key={s.key} aria-label={s.name || '任务'}>
          {s.name && <div className="tsec">{s.name}</div>}
          {rows}
        </section>
      );
    return (
      <Group
        key={s.key}
        name={s.name}
        open={!folded.has(s.key)}
        onToggle={() => toggle([s.key])}
        here={
          s.rows.some((r) => r.task.key === selected) ||
          !!s.given?.tasks.some((t) => t.key === selected)
        }
        unseen={s.unseen}
        title={s.places
          ?.map((p) =>
            several ? `${deviceName(p.device)}：${p.path}` : p.path,
          )
          .join('\n')}
        icon={isProject(s) ? s.name.split(' · ')[0] : undefined}
        muted={!!s.places && isMuted(s.places, props.muted)}
        off={s.kind === 'device' && !online(s.device ?? '')}
        aside={aside(s)}
        actions={actions(s)}
        busy={menu?.kind === 'project' && menu.key === s.key}
      >
        {rows}
      </Group>
    );
  };

  const filter = props.order.map((id) => ({
    id,
    name: deviceName(id),
    online: online(id),
    waiting: tasks.filter((t) => t.device === id && needsYou(t, me, online))
      .length,
  }));
  const empty =
    page === 'tasks' &&
    !(archived && props.archivedWorks.length) &&
    list.waiting.length + list.pinned.length + list.sections.length === 0;
  // The app keeps what it saw of a device that is off; a browser does not, and its tasks would go without a word.
  const away = empty || isWeb() ? tasksAway(props.devices, tasks, only) : [];
  const menuTask =
    menu?.kind === 'task' ? tasks.find((t) => t.key === menu.key) : undefined;
  const menuWork =
    menu?.kind === 'work'
      ? [...props.works, ...props.archivedWorks].find((w) => w.key === menu.key)
      : undefined;
  const menuProject =
    menu?.kind === 'project'
      ? list.sections.find((s) => s.key === menu.key)
      : undefined;
  const taking = confirm
    ? archiveAll(tasks, confirm.places ?? [], me, online)
    : null;
  const gave = taking
    ? taking.tasks.filter((t) => confirm?.given?.tasks.includes(t)).length
    : 0;

  const nav = useRef<HTMLElement>(null);
  // Where each page was scrolled to when it was left.
  const at = useRef<Partial<Record<SidePage, number>>>({});
  useLayoutEffect(() => {
    if (nav.current) nav.current.scrollTop = at.current[page] ?? 0;
  }, [page]);
  // The one that was opened is brought into sight once its page shows; turning the page alone moves nothing.
  const shown = useRef(props.came);
  useLayoutEffect(() => {
    if (shown.current === props.came) return;
    const row = nav.current?.querySelector('.item.on, .here');
    if (!row) return;
    shown.current = props.came;
    row.scrollIntoView({ block: 'nearest' });
  }, [page, props.came]);

  return (
    <aside className="side">
      <div className="drag">{props.nav}</div>
      <div className="side-top">
        <button className="side-btn" onClick={props.onNew}>
          <Icon name="plus" size={15} />
          新建<kbd>⌘N</kbd>
        </button>
        <button className="side-btn" onClick={() => props.onSearch()}>
          <Icon name="search" size={15} />
          搜索任务<kbd>⌘K</kbd>
        </button>
        <button
          className={`side-btn${props.boardOpen ? ' on' : ''}`}
          aria-pressed={props.boardOpen}
          onClick={props.onBoard}
        >
          <Icon name="board" size={15} />
          任务板
          {props.boardWaiting > 0 && (
            <span className="cnt" aria-label={`${props.boardWaiting} 件等你`}>
              {props.boardWaiting}
            </span>
          )}
        </button>
      </div>
      {several && (
        <DeviceFilter devices={filter} only={only} onOnly={props.onOnly} />
      )}
      <div className="lhead">
        {archived ? (
          <>
            <button
              className="sec-act"
              aria-label="返回任务列表"
              title="返回"
              onClick={() => setArchived(false)}
            >
              <Icon name="back" size={14} />
            </button>
            已归档
          </>
        ) : paged ? (
          <PageTabs page={page} marks={marks} onPage={props.onPage} />
        ) : (
          '任务'
        )}
        <span className="ends">
          {page === 'tasks' && (
            <button
              className="sec-act"
              aria-label={`分组和排序：${viewLabel(view)}`}
              title={`分组和排序：${viewLabel(view)}`}
              aria-haspopup="menu"
              aria-expanded={menu?.kind === 'view'}
              onClick={(e) => {
                const r = e.currentTarget.getBoundingClientRect();
                setMenu(
                  menu?.kind === 'view'
                    ? null
                    : { kind: 'view', x: r.right - 168, y: r.bottom + 4 },
                );
              }}
            >
              <Icon name="sort" size={14} />
            </button>
          )}
          {folds.length > 0 && (
            <button
              className="sec-act"
              aria-label={foldAllText(anyOpen)}
              title={foldAllText(anyOpen)}
              onClick={() => shut(folds, anyOpen)}
            >
              <Icon name={anyOpen ? 'fold-all' : 'unfold-all'} size={14} />
            </button>
          )}
        </span>
      </div>
      <nav
        ref={nav}
        className="side-list"
        onScroll={(e) => {
          at.current[page] = e.currentTarget.scrollTop;
        }}
        aria-label={archived ? '已归档的任务' : '任务'}
      >
        {empty && (
          <div className="empty-hint">
            {away.length > 0 && only === undefined && '看得到的设备上'}
            {archived
              ? '没有已归档的任务'
              : only === undefined
                ? '还没有任务，新建的会排在这里'
                : away.length === 0 && '这台设备上还没有任务'}
          </div>
        )}
        <Waiting
          rows={list.waiting}
          asked={props.asked}
          c={top}
          onDecide={props.onDecide}
        />
        <CutOffCard rows={list.cut} c={top} actions={props.cutActions} />
        {page === 'bosses' && (
          <Bosses
            bosses={props.bosses}
            c={c}
            folded={folded}
            onFold={toggle}
            expanded={expanded}
            onExpand={(key) => setExpanded((e) => toggled(e, key))}
            onOlder={props.onOlder}
            project={(t) => (t.chat ? CHATS : projectOf(t, same))}
            names={(device) =>
              only === undefined && (isWeb() ? several : device !== '')
            }
          />
        )}
        {!archived && page === 'tasks' && (
          <Recent
            rows={recentRows(list, hidden)}
            c={rowsIn(true)}
            onDismiss={props.onDismiss}
          />
        )}
        {(archived || page === 'bosses') && (
          <SideWorks
            works={archived ? props.archivedWorks : props.works}
            notes={archived ? [] : props.worksNotes}
            several={props.bosses.length > 1}
            selected={selected}
            now={now}
            online={online}
            unread={c.unread}
            unseen={c.unseen}
            editing={editing?.key ?? null}
            expanded={expanded}
            onExpand={(key) => setExpanded((e) => toggled(e, key))}
            onSelect={props.onSelectHere}
            onMenu={(w, x, y) => setMenu({ kind: 'work', key: w.key, x, y })}
            onTaskMenu={c.onMenu}
            onRename={props.onRenameWork}
            onEdited={() => setEditing(null)}
          />
        )}
        {page === 'tasks' && list.sections.map(section)}
        {away.map((n) => (
          <div key={n} className="empty-hint" role="note">
            {n}
          </div>
        ))}
      </nav>
      {menu?.kind === 'view' && (
        <Menu
          x={menu.x}
          y={menu.y}
          label="分组和排序"
          items={viewMenu(view, (v) =>
            setView(saveView(window.localStorage, v)),
          )}
          onClose={() => setMenu(null)}
        />
      )}
      {menu?.kind === 'task' && menuTask && (
        <Menu
          x={menu.x}
          y={menu.y}
          label="任务操作"
          items={taskMenu(menuTask, {
            me,
            online: online(menuTask.device),
            unread: c.unread(menuTask),
            ending: props.ending(menuTask),
            onRename: () =>
              setEditing({ key: menuTask.key, recent: menu.recent }),
            onCopyPath: () => void window.rift.copy(menuTask.workdir),
            onAct: (a) => props.onAct(menuTask, a),
          })}
          cards={{
            [placeTitle]: (from) => (
              <PlaceBeside
                task={menuTask}
                from={from}
                onClose={() => setMenu(null)}
              />
            ),
          }}
          onClose={() => setMenu(null)}
        />
      )}
      {menu?.kind === 'work' && menuWork && (
        <Menu
          x={menu.x}
          y={menu.y}
          label="工作的操作"
          items={workMenu(menuWork, {
            onRename: () => setEditing({ key: menuWork.key, recent: false }),
            onArchive: () => props.onArchiveWork(menuWork),
          })}
          onClose={() => setMenu(null)}
        />
      )}
      {menu && menuProject && (
        <Menu
          x={menu.x}
          y={menu.y}
          label={`${menuProject.name} 的操作`}
          items={projectMenu({
            tasks,
            places: menuProject.places ?? [],
            me,
            web: isWeb(),
            online,
            deviceName,
            muted: props.muted,
            onSettings: (p) => props.onProjectSettings(p.device, p.path),
            onNew: (p) => props.onNewIn(p.device, p.path),
            onSearch: () =>
              props.onSearch({
                name: menuProject.name,
                places: menuProject.places ?? [],
              }),
            onShowInFinder: (p) => void window.rift.showInFolder(p.path),
            onCopy: (p) => void window.rift.copy(p.path),
            onMute: props.onMute,
            onArchiveAll: () => setConfirm(menuProject),
            onHide: props.onHide,
          })}
          onClose={() => setMenu(null)}
        />
      )}
      {confirm && taking && (
        <ConfirmDialog
          title={`归档「${confirm.name}」里 ${taking.tasks.length} 个没在运行的任务？`}
          body={`${gave ? `其中 ${gave} 件是总管派的。` : ''}${taking.left ? `不会归档的：${taking.left}。` : ''}归档后可以在左侧栏底部的“已归档”里找回。`}
          confirmLabel={`归档 ${taking.tasks.length} 个任务`}
          disabled={taking.tasks.length === 0}
          onCancel={() => setConfirm(null)}
          onConfirm={() => {
            setConfirm(null);
            props.onArchiveAll(taking.tasks);
          }}
        />
      )}
      <div className="side-foot">
        <UpdateBanner />
        {(archivedCount > 0 || archived) && (
          <button
            className={`foot-row${archived ? ' on' : ''}`}
            aria-pressed={archived}
            onClick={() => {
              if (!archived) props.onArchived();
              setArchived((v) => !v);
            }}
          >
            <Icon name="archive" />
            已归档
            <span className="foot-count tnum">{archivedCount}</span>
          </button>
        )}
        <div className="foot-two">
          <button
            className={`foot-row${props.settingsOpen ? ' on' : ''}`}
            onClick={props.onSettings}
          >
            <Icon name="settings" />
            设置
          </button>
          <PortsButton {...props.ports} />
        </div>
      </div>
    </aside>
  );
}

// PageTabs turns between what the user began and the bosses (decision 0293). Only the page that does not show is marked.
function PageTabs(props: {
  page: SidePage;
  marks: ReturnType<typeof pageMarks>;
  onPage: (page: SidePage) => void;
}) {
  const row = useRef<HTMLDivElement>(null);
  const onKey = (e: ReactKeyboardEvent) => {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    e.preventDefault();
    const to = otherPage(props.page);
    props.onPage(to);
    row.current?.querySelector<HTMLElement>(`[data-page=${to}]`)?.focus();
  };
  return (
    <div
      ref={row}
      className="pages"
      role="tablist"
      aria-label="任务和总管"
      onKeyDown={onKey}
    >
      {sidePages.map(([page, name]) => {
        const on = page === props.page;
        const mark = on ? undefined : props.marks[page];
        return (
          <button
            key={page}
            role="tab"
            data-page={page}
            aria-selected={on}
            aria-label={mark ? `${name}，${markText[mark]}` : name}
            tabIndex={on ? 0 : -1}
            onClick={() => props.onPage(page)}
          >
            {name}
            {mark === 'you' && <i className="aw" />}
            {mark === 'new' && <UnseenDot />}
          </button>
        );
      })}
    </div>
  );
}
