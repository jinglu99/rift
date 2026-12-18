import { agentShort, relativeTime } from '../../shared/format';
import { Icon, type IconName } from './Icon';
import {
  type KeyboardEvent as ReactKeyboardEvent,
  type ReactNode,
  useEffect,
  useRef,
  useState,
} from 'react';
import { TitleEditor } from './TitleEditor';
import { type DeviceTask, groupTasks } from '../../shared/state';
import { ProjectIcon } from './ProjectIcon';
import { isWeb } from './platform';
import { sortDevices } from '../../shared/devices';
import { loadCollapsed, toggleCollapsed } from './collapse';
import { archiveBlocker, archivableIn, inView } from '../../shared/archive';
import { ConfirmDialog } from './ConfirmDialog';
import {
  chatArchivePrompt,
  chatFolderSharers,
  chatGroup,
} from '../../shared/chat';
import { WorktreeArchiveDialog } from './WorktreeArchiveDialog';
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
  // Project groups the user hid on this desktop (keys from hiddenKey).
  hidden: ReadonlySet<string>;
  onHide: (device: string, workdir: string) => void;
  // Projects whose tasks send no notifications (keys from hiddenKey).
  muted: ReadonlySet<string>;
  onMute: (device: string, workdir: string, muted: boolean) => void;
  // Opens new task with the device, and the project when given, already chosen.
  onNewIn: (device: string, workdir?: string) => void;
  onProjectSettings: (device: string, workdir: string) => void;
  onArchive: (
    task: DeviceTask,
    archived: boolean,
    deleteWorktree?: boolean,
  ) => void;
  onArchiveProject: (device: string, workdir: string) => void;
  // Opens task search, limited to one project when given.
  onSearch: (scope?: { device: string; workdir: string; name: string }) => void;
}) {
  const devices = props.devices.length
    ? sortDevices(props.devices).map((d) => ({
        key: d.info.device_id || 'local',
        name: d.info.name,
        on: props.online && d.online,
      }))
    : isWeb()
      ? []
      : [{ key: 'local', name: props.info?.name ?? '本机', on: props.online }];
  const [archivedView, setArchivedView] = useState(false);
  const group = (tasks: DeviceTask[]) =>
    groupTasks(
      tasks,
      sortDevices(props.devices)
        .filter((d) => !d.local)
        .map((d) => d.info.device_id),
      props.deviceName,
      props.projectName,
    )
      .map((g) => {
        const dirs = g.dirs.filter((d) => !props.hidden.has(d.key));
        return {
          ...g,
          dirs,
          waiting: dirs.reduce((n, d) => n + d.waiting, 0),
        };
      })
      .filter((g) => g.dirs.length > 0);
  const archivedGroups = group(inView(props.tasks, true));
  const archivedChats = chatGroup(inView(props.tasks, true), props.deviceName);
  const archivedCount =
    archivedGroups.reduce(
      (n, g) => n + g.dirs.reduce((m, d) => m + d.tasks.length, 0),
      0,
    ) + (archivedChats?.tasks.length ?? 0);
  const groups = archivedView
    ? archivedGroups
    : group(inView(props.tasks, false));
  const chats = archivedView
    ? archivedChats
    : chatGroup(inView(props.tasks, false), props.deviceName);
  const [chatConfirm, setChatConfirm] = useState<DeviceTask | null>(null);
  const [worktreeConfirm, setWorktreeConfirm] = useState<DeviceTask | null>(
    null,
  );
  const chatSharers = chatConfirm
    ? chatFolderSharers(props.tasks, chatConfirm)
    : 0;
  const [confirm, setConfirm] = useState<{
    device: string;
    workdir: string;
    name: string;
  } | null>(null);
  const confirmCount = confirm
    ? archivableIn(props.tasks, confirm.device, confirm.workdir).length
    : 0;
  const [collapsed, setCollapsed] = useState(() =>
    loadCollapsed(window.localStorage),
  );
  const [menu, setMenu] = useState<
    | { kind: 'task'; key: string; x: number; y: number }
    | {
        kind: 'dir';
        key: string;
        device: string;
        workdir: string;
        name: string;
        x: number;
        y: number;
      }
    | null
  >(null);
  const [editing, setEditing] = useState<string | null>(null);
  const toggle = (key: string) =>
    setCollapsed((c) => toggleCollapsed(window.localStorage, c, key));
  const forkedFrom = (t: DeviceTask) =>
    !t.forked_from_task_id
      ? undefined
      : (props.tasks.find(
          (s) => s.device === t.device && s.id === t.forked_from_task_id,
        )?.title ?? '');
  const row = (t: DeviceTask, device?: string) =>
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
        device={device}
        forkedFrom={forkedFrom(t)}
        on={t.key === props.selected}
        now={props.now}
        onSelect={props.onSelect}
        onMenu={(x, y) => setMenu({ kind: 'task', key: t.key, x, y })}
      />
    );
  return (
    <aside className="side">
      <div className="drag" />
      <div className="side-top">
        <button className="side-btn" onClick={props.onNew}>
          <Icon name="plus" size={15} />
          新建<kbd>⌘N</kbd>
        </button>
        <button className="side-btn" onClick={() => props.onSearch()}>
          <Icon name="search" size={15} />
          搜索任务<kbd>⌘K</kbd>
        </button>
      </div>
      <nav
        className="side-list"
        aria-label={archivedView ? '已归档的任务' : '任务'}
      >
        {archivedView && (
          <div className="arch-head">
            <button
              className="sec-act"
              aria-label="返回任务列表"
              title="返回"
              onClick={() => setArchivedView(false)}
            >
              <Icon name="back" size={14} />
            </button>
            <span>已归档</span>
          </div>
        )}
        {groups.length === 0 &&
          !chats &&
          (archivedView ? (
            <div className="empty-hint">没有已归档的任务</div>
          ) : (
            <>
              <div className="sec">还没有任务</div>
              <div className="empty-hint">新建的任务会按设备和项目排在这里</div>
            </>
          ))}
        {chats && (
          <section key={chats.key} aria-label={chats.name}>
            <GroupHead
              open={!collapsed.has(chats.key)}
              waiting={chats.waiting}
              onToggle={() => toggle(chats.key)}
              className="sec dev"
            >
              {chats.name}
            </GroupHead>
            {!collapsed.has(chats.key) &&
              chats.tasks.map((t) => row(t, t.deviceName))}
          </section>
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
                actions={
                  !archivedView && (
                    <button
                      className="sec-act"
                      aria-label={`在 ${g.name} 上新建任务`}
                      title="新建任务"
                      onClick={() => props.onNewIn(g.device)}
                    >
                      <Icon name="pen" size={13} />
                    </button>
                  )
                }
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
                        pinned={menu?.key === d.key}
                        muted={props.muted.has(d.key)}
                        actions={
                          d.project &&
                          !archivedView && (
                            <>
                              <button
                                className="sec-act"
                                aria-label={`${d.name} 的更多操作`}
                                aria-haspopup="menu"
                                aria-expanded={menu?.key === d.key}
                                title="更多操作"
                                // Keeps the outside-click handler from closing the menu just before this click toggles it.
                                onMouseDown={(e) => e.stopPropagation()}
                                onClick={(e) => {
                                  const r =
                                    e.currentTarget.getBoundingClientRect();
                                  setMenu(
                                    menu?.key === d.key
                                      ? null
                                      : {
                                          kind: 'dir',
                                          key: d.key,
                                          device: g.device,
                                          workdir: d.workdir,
                                          name: d.name,
                                          x: r.left,
                                          y: r.bottom + 4,
                                        },
                                  );
                                }}
                              >
                                <Icon name="more" size={14} />
                              </button>
                              <button
                                className="sec-act"
                                aria-label={`在 ${d.name} 中新建任务`}
                                title="新建任务"
                                onClick={() =>
                                  props.onNewIn(g.device, d.workdir)
                                }
                              >
                                <Icon name="pen" size={13} />
                              </button>
                            </>
                          )
                        }
                      >
                        {d.name}
                      </GroupHead>
                      {dirOpen && d.tasks.map((t) => row(t))}
                    </section>
                  );
                })}
            </section>
          );
        })}
      </nav>
      {menu?.kind === 'task' && (
        <TaskMenu
          task={props.tasks.find((t) => t.key === menu.key)}
          x={menu.x}
          y={menu.y}
          onClose={() => setMenu(null)}
          onRename={() => setEditing(menu.key)}
          onArchive={props.onArchive}
          onArchiveChat={setChatConfirm}
          onArchiveWorktree={setWorktreeConfirm}
        />
      )}
      {menu?.kind === 'dir' && (
        <Menu
          x={menu.x}
          y={menu.y}
          label={`${menu.name} 的操作`}
          onClose={() => setMenu(null)}
          items={[
            {
              label: '项目设置',
              icon: 'settings',
              onPick: () => props.onProjectSettings(menu.device, menu.workdir),
            },
            {
              label: '新建任务',
              icon: 'pen',
              onPick: () => props.onNewIn(menu.device, menu.workdir),
            },
            {
              label: '搜索任务',
              icon: 'search',
              onPick: () =>
                props.onSearch({
                  device: menu.device,
                  workdir: menu.workdir,
                  name: menu.name,
                }),
            },
            ...(isWeb()
              ? []
              : [
                  {
                    label: '在访达中打开',
                    icon: 'folder' as const,
                    onPick: () => void window.rift.showInFolder(menu.workdir),
                    disabled: menu.device !== '',
                    hint: menu.device !== '' ? '项目在另一台设备上' : undefined,
                  },
                ]),
            {
              label: '复制路径',
              icon: 'copy',
              onPick: () => void window.rift.copy(menu.workdir),
            },
            props.muted.has(menu.key)
              ? {
                  label: '取消免打扰',
                  icon: 'bell',
                  onPick: () => props.onMute(menu.device, menu.workdir, false),
                }
              : {
                  label: '消息免打扰',
                  icon: 'bell-off',
                  onPick: () => props.onMute(menu.device, menu.workdir, true),
                },
            {
              label: '归档所有任务',
              icon: 'archive',
              onPick: () =>
                setConfirm({
                  device: menu.device,
                  workdir: menu.workdir,
                  name: menu.name,
                }),
              disabled:
                archivableIn(props.tasks, menu.device, menu.workdir).length ===
                0,
              hint:
                archivableIn(props.tasks, menu.device, menu.workdir).length ===
                0
                  ? '没有已结束的任务'
                  : undefined,
            },
            {
              label: '隐藏项目',
              icon: 'eye-off',
              onPick: () => props.onHide(menu.device, menu.workdir),
            },
          ]}
        />
      )}
      {confirm && (
        <ConfirmDialog
          title={`归档「${confirm.name}」里 ${confirmCount} 个已结束的任务？`}
          body="运行中和等你处理的任务不会归档。归档后可以在左侧栏底部的“已归档”里找回。"
          confirmLabel={`归档 ${confirmCount} 个任务`}
          disabled={confirmCount === 0}
          onCancel={() => setConfirm(null)}
          onConfirm={() => {
            setConfirm(null);
            props.onArchiveProject(confirm.device, confirm.workdir);
          }}
        />
      )}
      {worktreeConfirm && (
        <WorktreeArchiveDialog
          task={worktreeConfirm}
          onCancel={() => setWorktreeConfirm(null)}
          onConfirm={(del) => {
            setWorktreeConfirm(null);
            props.onArchive(worktreeConfirm, true, del);
          }}
        />
      )}
      {chatConfirm && (
        <ConfirmDialog
          title={`归档「${chatConfirm.title}」？`}
          body={chatArchivePrompt(chatConfirm.workdir, chatSharers)}
          confirmLabel={chatSharers > 0 ? '归档' : '归档并删除'}
          onCancel={() => setChatConfirm(null)}
          onConfirm={() => {
            setChatConfirm(null);
            props.onArchive(chatConfirm, true);
          }}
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
        {(archivedCount > 0 || archivedView) && (
          <button
            className={`foot-row${archivedView ? ' on' : ''}`}
            aria-pressed={archivedView}
            onClick={() => setArchivedView((v) => !v)}
          >
            <Icon name="archive" />
            已归档
            <span className="foot-count tnum">{archivedCount}</span>
          </button>
        )}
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
  // Buttons shown on hover; pinned keeps them shown while their menu is open.
  actions?: ReactNode;
  pinned?: boolean;
  muted?: boolean;
  children: string;
}) {
  return (
    <div className={`sec-row${props.pinned ? ' pinned' : ''}`}>
      <button
        className={`${props.className}${props.open ? ' open' : ''}`}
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
        <span className="name">{props.children}</span>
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
        {!props.open && props.waiting > 0 && (
          <span
            className="wait tnum"
            aria-label={`${props.waiting} 个等你处理`}
          >
            {props.waiting}
          </span>
        )}
      </button>
      {props.actions && <div className="sec-acts">{props.actions}</div>}
    </div>
  );
}

function TaskItem(props: {
  task: DeviceTask;
  // Device name shown after the title, for groups that mix devices.
  device?: string;
  // The title of the task this one was forked from; '' when that task is gone.
  forkedFrom?: string;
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
        <div className="t">
          {props.forkedFrom !== undefined && (
            <span
              className="t-fork"
              role="img"
              aria-label="分叉出来的任务"
              title={
                props.forkedFrom
                  ? `从「${props.forkedFrom}」分叉`
                  : '从另一个任务分叉'
              }
            >
              <Icon name="fork" size={11} />
            </span>
          )}
          {t.title}
          {props.device && <span className="t-dev"> · {props.device}</span>}
        </div>
        {(sub || t.branch) && (
          <div className="s">
            {t.branch && (
              <span className="t-branch" title={`分支 ${t.branch}`}>
                <Icon name="branch" size={11} />
                {t.branch}
              </span>
            )}
            {t.branch && sub && ' · '}
            {sub}
          </div>
        )}
      </div>
      <span className="time">{relativeTime(t.updated_at, props.now)}</span>
    </button>
  );
}

function TaskMenu(props: {
  task: DeviceTask | undefined;
  x: number;
  y: number;
  onClose: () => void;
  onRename: () => void;
  onArchive: (task: DeviceTask, archived: boolean) => void;
  onArchiveChat: (task: DeviceTask) => void;
  onArchiveWorktree: (task: DeviceTask) => void;
}) {
  const t = props.task;
  const blocker = t && !t.archived ? archiveBlocker(t.status) : undefined;
  const items: MenuItem[] = [
    { label: '重命名', icon: 'pen', onPick: props.onRename },
  ];
  if (t?.chat && !t.archived)
    items.push({
      label: '归档',
      icon: 'archive',
      onPick: () => props.onArchiveChat(t),
      disabled: blocker !== undefined,
      hint: blocker,
    });
  else if (t && !t.chat)
    items.push(
      t.archived
        ? {
            label: '取消归档',
            icon: 'archive',
            onPick: () => props.onArchive(t, false),
          }
        : {
            label: '归档',
            icon: 'archive',
            onPick: () =>
              t.worktree_of
                ? props.onArchiveWorktree(t)
                : props.onArchive(t, true),
            disabled: blocker !== undefined,
            hint: blocker,
          },
    );
  return (
    <Menu
      x={props.x}
      y={props.y}
      label="任务操作"
      onClose={props.onClose}
      items={items}
    />
  );
}

type MenuItem = {
  label: string;
  icon: IconName;
  onPick: () => void;
  disabled?: boolean;
  hint?: string;
};

// A drawn menu rather than Electron's, so it looks like the rest of the app and e2e can reach it.
function Menu(props: {
  x: number;
  y: number;
  label: string;
  items: MenuItem[];
  onClose: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const close = useRef(props.onClose);
  close.current = props.onClose;
  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null;
    ref.current
      ?.querySelector<HTMLButtonElement>('button:not(:disabled)')
      ?.focus();
    const down = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) close.current();
    };
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        close.current();
        opener?.focus();
      }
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
  const move = (e: ReactKeyboardEvent) => {
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (!step || !ref.current) return;
    e.preventDefault();
    const items = [
      ...ref.current.querySelectorAll<HTMLButtonElement>(
        'button:not(:disabled)',
      ),
    ];
    const at = items.indexOf(document.activeElement as HTMLButtonElement);
    items[(at + step + items.length) % items.length]?.focus();
  };
  const height = props.items.length * 32 + 16;
  return (
    <div
      ref={ref}
      className="ctx-menu"
      role="menu"
      aria-label={props.label}
      onKeyDown={move}
      style={{
        left: Math.min(props.x, window.innerWidth - 220),
        top: Math.max(8, Math.min(props.y, window.innerHeight - height)),
      }}
    >
      {props.items.map((it) => (
        <button
          key={it.label}
          role="menuitem"
          disabled={it.disabled}
          onClick={() => {
            props.onClose();
            it.onPick();
          }}
        >
          <Icon name={it.icon} size={14} />
          <span className="mi-label">
            {it.label}
            {it.hint && <span className="mi-hint">{it.hint}</span>}
          </span>
        </button>
      ))}
    </div>
  );
}
