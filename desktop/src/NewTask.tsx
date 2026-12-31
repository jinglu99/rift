import {
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import type { Boss } from '../../shared/bosses';
import { Whom } from './Bosses';
import { TalkBox } from './TalkBox';
import { breakLine, enterDoes, sendHint, SendKeys } from './sendkey';
import { agentHosts } from '../../shared/agentchoice';
import { sortDevices } from '../../shared/devices';
import {
  type ModelPick,
  type PickPlace,
  initialPick,
  pickAvailability,
  pickLabel,
  pickTaskFields,
} from '../../shared/agentpick';
import { beginThere, goesAlong } from '../../shared/board';
import { modeName } from '../../shared/format';
import { DraftStrip, useDraftAttachments } from './AttachmentViews';
import { canSendMessage, hasUploading } from '../../shared/attachments';
import {
  type Asked,
  askedSaid,
  awaySaid,
  taskFrom,
  unheard,
  unsentFiles,
  whomIn,
} from '../../shared/newaway';
import { Icon } from './Icon';
import { PickMenu, type PickItem } from './PickMenu';
import { AgentModelPicker } from './AgentModelPicker';
import { readLastPick, rememberPick } from './agentprefs';
import { FolderPicker } from './FolderPicker';
import { isWeb, noDeviceOnline } from './platform';
import { ProjectIcon } from './ProjectIcon';
import { SlashMenu, useSlash } from './SlashMenu';
import type { Reply } from './riftd';
import { newId } from './uuid';
import { joinMessage, messageProblem, splitMessage } from '../../shared/pasted';
import { asOfNow, inSentence, type Offer } from '../../shared/projectref';
import type { Quote } from '../../shared/quote';
import { projectLabels, sortProjects } from '../../shared/projects';
import { CHAT, defaultPick } from '../../shared/chat';
import {
  canCarry,
  worktreeInfo,
  worktreeNote,
  worktreeRequest,
} from '../../shared/newworktree';
import { BasePicker, Carry, GroupPickers, WorktreeTray } from './WorktreeTray';
import {
  freshChoice,
  groupLabel,
  groupRequest,
  readChoice,
  readyRepos,
  rememberChoice,
} from '../../shared/groupworktree';
import { NewGroupDialog } from './NewGroupDialog';
import { useDownloads } from './ProjectRepos';
import { PastedStrip, typed, usePastes } from './Pasted';
import { type About, sameOn } from '../../shared/sameproject';
import type { DeviceTask } from '../../shared/state';
import type {
  AgentKind,
  AgentPrefs,
  CreateTaskRequest,
  Device,
  Info,
  PermissionMode,
  Project,
  ProvidersView,
  Task,
  WorktreeOptions,
} from '../../shared/types';

// '' is this device; others are addressed by device ID through the local riftd.
// mine is false for devices shared by someone else, where riftd refuses chats.
type Choice = {
  id: string;
  name: string;
  info: Info | null;
  mine: boolean;
  // It was chosen and cannot be reached now.
  away?: boolean;
};

export function choices(
  info: Info | null,
  devices: Device[],
  local = !isWeb(),
): Choice[] {
  const remote = sortDevices(devices)
    .filter((d) => d.online && !d.local)
    .map((d) => ({
      id: d.info.device_id,
      name: d.info.name,
      info: d.info,
      mine: d.mine !== false,
    }));
  // Without a device of its own, the web app opens on the user's own devices before shared ones.
  if (!local)
    return [...remote.filter((c) => c.mine), ...remote.filter((c) => !c.mine)];
  return [{ id: '', name: info?.name ?? '本机', info, mine: true }, ...remote];
}

// pickedOf is the device that was chosen, which it stays while it is away; undefined when it left the account.
export function pickedOf(
  id: string,
  options: Choice[],
  devices: Device[],
): Choice | undefined {
  const there = options.find((o) => o.id === id);
  if (there || !id) return there;
  const d = devices.find((x) => x.info.device_id === id && !x.local);
  return (
    d && {
      id,
      name: d.info.name,
      info: d.info,
      mine: d.mine !== false,
      away: true,
    }
  );
}

// keeperOf is the device that keeps the thing a task is begun for, also when it is away.
function keeperOf(id: string, info: Info | null, devices: Device[]) {
  if (!id) return { id, name: info?.name ?? '本机', info };
  const d = devices.find((x) => x.info.device_id === id);
  return { id, name: d?.info.name ?? '那台设备', info: d?.info };
}

class Failed extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

function unwrap<T>(r: Reply<T>): T {
  if (!r.ok) throw new Failed(r.status, r.error);
  return r.data;
}

const NONE: Project[] = [];

const WHOM = 'rift.whom';
const placeOf = (b: Boss) => `${b.device} ${b.task.category_id}`;

function lastWhom(): string {
  try {
    return window.localStorage.getItem(WHOM) ?? '';
  } catch {
    return '';
  }
}

function lastPick(): ModelPick | null {
  try {
    return readLastPick(window.localStorage);
  } catch {
    return null;
  }
}

const modeIcon = {
  ask: 'shield-ask',
  auto: 'shield-check',
  all: 'shield-open',
} as const;

// ProjectPicker is a drawn dropdown so each option can show the project's icon.
function ProjectPicker(props: {
  projects: Project[];
  // Offers "对话" first; its value is CHAT.
  chat: boolean;
  value: string;
  empty: string;
  onPick: (path: string) => void;
  onAdd?: () => void;
  onNewGroup?: () => void;
  onManage: () => void;
}) {
  // Where the list opens: fixed to the window, since the toolbar clips what overflows it.
  const [at, setAt] = useState<{ left: number; bottom: number } | null>(null);
  const open = !!at;
  const setOpen = (o: boolean) => {
    if (!o) return setAt(null);
    const r = ref.current!.getBoundingClientRect();
    setAt({
      left: Math.max(8, Math.min(r.left, window.innerWidth - 268)),
      bottom: window.innerHeight - r.top + 6,
    });
  };
  const ref = useRef<HTMLDivElement>(null);
  const labels = projectLabels(props.projects);
  const current = props.projects.find((p) => p.path === props.value);

  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    const esc = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false);
    const gone = () => setOpen(false);
    document.addEventListener('mousedown', close);
    document.addEventListener('keydown', esc);
    window.addEventListener('resize', gone);
    return () => {
      document.removeEventListener('mousedown', close);
      document.removeEventListener('keydown', esc);
      window.removeEventListener('resize', gone);
    };
  }, [open]);

  const pick = (fn: () => void) => {
    setOpen(false);
    fn();
  };

  return (
    <div className="ppick" ref={ref}>
      <button
        type="button"
        className="pick shrink"
        aria-label="项目"
        aria-haspopup="listbox"
        aria-expanded={open}
        title={current?.path}
        onClick={() => setOpen(!open)}
      >
        {props.value === CHAT ? (
          <>
            <Icon name="message" size={13} />
            <span className="ell">对话</span>
          </>
        ) : current ? (
          <>
            <ProjectIcon name={current.name} size={14} />
            <span className="ell">{labels.get(current.path)}</span>
          </>
        ) : (
          <>
            <Icon name="folder" size={13} />
            <span className="ell">{props.empty}</span>
          </>
        )}
      </button>
      {open && (
        <div
          className="slash"
          role="listbox"
          aria-label="选择项目"
          style={{ position: 'fixed', right: 'auto', ...at }}
        >
          {props.chat && (
            <div
              role="option"
              aria-selected={props.value === CHAT}
              className={`slash-row${props.value === CHAT ? ' on' : ''}`}
              title="不用选项目，Rift 为这个对话新建一个文件夹"
              onClick={() => pick(() => props.onPick(CHAT))}
            >
              <Icon name="message" size={16} />
              <span className="slash-name">对话</span>
            </div>
          )}
          {sortProjects(props.projects).map((p) => (
            <div
              key={p.path}
              role="option"
              aria-selected={p.path === props.value}
              className={`slash-row${p.path === props.value ? ' on' : ''}`}
              title={p.path}
              onClick={() => pick(() => props.onPick(p.path))}
            >
              <ProjectIcon name={p.name} size={16} />
              <span className="slash-name">{labels.get(p.path)}</span>
              {p.multi_repo && (
                <span className="slash-hint">{groupLabel(p)}</span>
              )}
            </div>
          ))}
          {props.onAdd && (
            <div
              role="option"
              aria-selected={false}
              className="slash-row"
              onClick={() => pick(props.onAdd!)}
            >
              <span className="slash-hint">添加项目…</span>
            </div>
          )}
          {props.onNewGroup && (
            <div
              role="option"
              aria-selected={false}
              className="slash-row"
              onClick={() => pick(props.onNewGroup!)}
            >
              <span className="slash-hint">新建项目组…</span>
            </div>
          )}
          <div
            role="option"
            aria-selected={false}
            className="slash-row"
            onClick={() => pick(props.onManage)}
          >
            <span className="slash-hint">管理项目…</span>
          </div>
        </div>
      )}
    </div>
  );
}

export function NewTask(props: {
  info: Info | null;
  devices: Device[];
  online: boolean;
  // Shown at the start of the head.
  lead?: ReactNode;
  defaultMode: PermissionMode;
  // False while settings covers it; providers are read again when it comes back, as they may have changed there.
  shown: boolean;
  // Projects per device ('' is this one), loaded by App; onProjects reloads one device.
  projects: Record<string, Project[] | undefined>;
  // All known tasks, for defaulting to "对话" when the device's latest new task was one.
  tasks: DeviceTask[];
  // The bosses a conversation can be with instead; without any the page is only about new tasks.
  bosses: Boss[];
  // The projects a message to one can be about, and the devices that are away, by name.
  offersFor: (b: Boss) => Offer[];
  away: string[];
  // Something was said to one of them.
  onBoss: (b: Boss) => void;
  deviceName: (device: string) => string;
  onProjects: (device: string) => Promise<Project[] | null>;
  onCreated: (t: Task, device: string) => void;
  // Device and project chosen up front, e.g. from a sidebar group's new task button; a task page's "用它新开任务"
  // also brings the model and what was typed. A new one while this page is open changes the place and keeps what was
  // typed; without a device it changes nothing.
  initial: {
    device?: string;
    workdir?: string;
    pick?: ModelPick;
    prompt?: string;
    // The thing on the board the task is to do.
    todo?: string;
    // The project of that thing, to be found again on another device.
    about?: About;
  };
  onManageProjects: () => void;
  // Whether something is written here that is not sent yet: the page then stays while another one shows.
  onDraft: (has: boolean) => void;
  // The account's model settings per agent; empty when the server has none or is too old.
  prefs: AgentPrefs[];
  onManageAgent: (agent: AgentKind) => void;
}) {
  const { initial } = props;
  const [begun] = useState(() => splitMessage(initial.prompt ?? ''));
  const [prompt, setPrompt] = useState(begun.text);
  // What the page wrote there for the user, which is no draft of theirs until they change it.
  const [filled, setFilled] = useState(
    initial.todo ? initial.prompt?.trim() : '',
  );
  const [device, setDevice] = useState(initial.device ?? '');
  // Whom this is for: a boss, or '' for a new agent, as whoever opens the page with a place or a model means.
  const [whom, setWhom] = useState(() =>
    initial.workdir || initial.pick || initial.todo ? '' : lastWhom(),
  );
  const there = (id: string) =>
    id === '' || props.devices.some((d) => d.info.device_id === id && d.online);
  const bosses = whomIn(props.bosses, there);
  const isWhom = (b: Boss) =>
    b.task.category_id === whom.slice(whom.indexOf(' ') + 1);
  // It may have moved to another device since. The web app forgets what is on a device that went away.
  const seen = useRef<Boss>(undefined);
  const boss =
    bosses.find((b) => placeOf(b) === whom) ??
    bosses.find(isWhom) ??
    (seen.current && isWhom(seen.current) && !there(seen.current.device)
      ? seen.current
      : undefined);
  useEffect(() => void (seen.current = boss));
  const pickWhom = (key: string) => {
    const b = bosses.find((x) => x.key === key);
    const next = b ? placeOf(b) : '';
    setWhom(next);
    try {
      window.localStorage.setItem(WHOM, next);
    } catch {
      // Asked anew next time.
    }
  };
  const [workdir, setWorkdir] = useState(initial.workdir ?? '');
  // Once set (by the user or the opener), the choice is kept instead of following the default.
  const [picked, setPicked] = useState(!!initial.workdir);
  const [runInit, setRunInit] = useState(true);
  const [wtOn, setWtOn] = useState(false);
  const [wtBranch, setWtBranch] = useState('');
  const [wtBase, setWtBase] = useState('');
  const [wtCarry, setWtCarry] = useState(false);
  const [wtOpts, setWtOpts] = useState<WorktreeOptions | null>(null);
  const [wtErr, setWtErr] = useState('');
  const [wtRepos, setWtRepos] = useState(freshChoice);
  const [plan, setPlan] = useState(false);
  // null follows the default from settings, which may change while this page waits behind them.
  const [ownMode, setMode] = useState<PermissionMode | null>(null);
  const mode = ownMode ?? props.defaultMode;
  const sendKey = useContext(SendKeys);
  // userPick is what the user chose here; null follows the last pick or the agent's default (initialPick).
  const [userPick, setUserPick] = useState<ModelPick | null>(
    initial.pick ?? null,
  );
  const [last] = useState(lastPick);
  const [providers, setProviders] = useState<ProvidersView | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const ref = useRef<HTMLTextAreaElement>(null);

  useEffect(() => {
    if (props.shown) ref.current?.focus();
  }, [props.shown]);

  const options = choices(props.info, props.devices);
  const none = options.length === 0;
  // The web app begins with the first there is, which is the one chosen from then on.
  const [first, setFirst] = useState('');
  const chosen = pickedOf(device || first, options, props.devices) ??
    options[0] ?? { id: '', name: '', info: null, mine: false };
  useEffect(() => {
    if (!device && !first && chosen.id) setFirst(chosen.id);
  }, [device, first, chosen.id]);
  const other = options.find((o) => o.id !== chosen.id);
  const keeper = initial.todo
    ? keeperOf(initial.device ?? '', props.info, props.devices)
    : undefined;
  const goes = keeper && goesAlong(keeper, chosen);
  const hosts = agentHosts(chosen.id, props.info, props.devices);
  // What goes to a boss belongs to its conversation, which is there already.
  const to = boss
    ? { device: boss.device, task: boss.task.id }
    : { device: chosen.id, task: '' };
  const att = useDraftAttachments(to.device, to.task, setError, undefined, {
    online: there(to.device),
  });
  const pasted = usePastes(att.onPaste, begun.pastes);
  // The projects named in what is said to a boss (decision 0294); a new agent is not told of them.
  const [refs, setRefs] = useState<Quote[]>([]);
  useEffect(() => setRefs((all) => inSentence(all, prompt)), [prompt]);
  const offers = useMemo(
    () => (boss ? props.offersFor(boss) : []),
    [boss, props.offersFor],
  );
  const quotes = boss ? refs.map((q) => asOfNow(q, offers)) : [];
  const message = joinMessage({
    text: prompt,
    pastes: pasted.pastes,
    quotes,
  });
  const has = (message !== '' && message !== filled) || att.drafts.length > 0;
  const { onDraft } = props;
  useEffect(() => onDraft(has), [has, onDraft]);

  // What was asked for and nobody heard the answer to, for as long as the user has not written something else.
  const [lastAsked, setAsked] = useState<Asked | null>(null);
  const asked = lastAsked?.message === message ? lastAsked : null;
  const moved =
    !!asked && (asked.device !== to.device || !asked.request !== !!boss);
  const arrived = asked ? taskFrom(props.tasks, asked) : undefined;
  const nameOf = (id: string) =>
    id ? props.deviceName(id) : props.info?.name || '这台电脑';
  const lostThing =
    !boss &&
    !!keeper &&
    !there(keeper.id) &&
    (goes?.how !== 'stays' || !keeper.info?.riftd_version);
  const away = boss ? !there(boss.device) : !!chosen.away;
  const files = att.drafts.length;
  const said = asked
    ? askedSaid({
        device: nameOf(asked.device),
        boss: !asked.request,
        online: there(asked.device),
        had: asked.had,
        found: !!arrived,
        moved,
      })
    : lostThing
      ? awaySaid({ device: nameOf(keeper.id), thing: true, files })
      : away
        ? awaySaid({
            device: boss ? props.deviceName(boss.device) : chosen.name,
            boss: boss?.name,
            other: (boss ? options[0] : other)?.name,
            files,
          })
        : null;
  // Whether nothing can begin now.
  const held = asked
    ? !!arrived || moved || !!asked.had || !there(asked.device)
    : lostThing || away;

  const target = chosen.id;
  const gone = !!chosen.away;
  // Providers as the execution device sees them: its keys and routes decide what it can use.
  useEffect(() => {
    // What it said last holds while it is away.
    if (gone) return;
    let live = true;
    setProviders(null);
    if (props.online && props.shown)
      void window.rift.providers(target).then((r) => {
        if (live) setProviders(r.ok ? r.data : null);
      });
    return () => {
      live = false;
    };
  }, [props.online, props.shown, target, gone]);
  const web = isWeb();
  const place: PickPlace = {
    execName: chosen.id ? chosen.name : '这台电脑',
    hosts,
    providers,
    web,
  };
  const auto = userPick ? null : initialPick(last, props.prefs, place);
  const pick = userPick ?? auto?.pick ?? null;
  const notice = auto?.notice ?? '';
  const engine = pick?.agent ?? 'claude-code';
  const host = hosts.find((h) => h.id === pick?.host) ?? hosts[0];

  const projects = props.projects[target] ?? NONE;
  const { onProjects } = props;
  useEffect(() => {
    if (props.online && !gone) void onProjects(target);
  }, [props.online, target, onProjects, gone]);

  // Default to "对话" or the most recently used project, and redo it as the list arrives.
  const canChat = chosen.mine;
  const { tasks } = props;
  const { device: home, workdir: from } = initial;
  // The project to find again on another device: that of the thing on the board, or the one chosen before the change.
  const [about, setAbout] = useState(initial.about);
  useEffect(() => {
    const fallback = () => {
      if (about) {
        const back = initial.about && target === home ? from : undefined;
        return back || (sameOn(about, projects) ?? '');
      }
      const d = defaultPick(tasks, target, projects);
      return d === CHAT && !canChat
        ? (sortProjects(projects)[0]?.path ?? '')
        : d;
    };
    setWorkdir((w) => {
      if (!picked) return fallback();
      if (w === CHAT) return canChat ? w : fallback();
      return w && projects.some((p) => p.path === w) ? w : fallback();
    });
  }, [projects, tasks, target, canChat, picked, about, initial, home, from]);

  const chat = workdir === CHAT;
  const project = projects.find((p) => p.path === workdir);
  const hasScript = !chat && !!project?.init_script?.trim();

  // Only the owner may make worktrees, so a shared device never offers one.
  const offersWorktree = !chat && !!workdir && chosen.mine;
  const isGroup = !!project?.multi_repo;
  const reload = useCallback(() => onProjects(target), [onProjects, target]);
  useDownloads(project, reload);
  const ready = readyRepos(project);
  useEffect(() => {
    if (!isGroup) return;
    try {
      setWtRepos(readChoice(window.localStorage, target, workdir));
    } catch {
      setWtRepos(freshChoice);
    }
  }, [isGroup, target, workdir]);
  const wtFor = useRef('');
  useEffect(() => {
    const key = `${chosen.id}\n${workdir}\n${ready}\n${offersWorktree}`;
    // What was chosen for it stays when its device comes back.
    if (wtFor.current === key && (gone || wtOpts)) return;
    wtFor.current = key;
    setWtOpts(null);
    setWtErr('');
    setWtOn(false);
    if (!offersWorktree || !props.online || gone) return;
    let live = true;
    void window.rift.worktreeOptions(chosen.id, workdir).then((r) => {
      if (!live) return;
      if (!r.ok) return setWtErr(r.error);
      setWtOpts(r.data);
      setWtBranch(r.data.default_branch ?? '');
      setWtBase(r.data.current ?? '');
      setWtCarry(false);
    });
    return () => {
      live = false;
    };
    // Not wtOpts: that it came is no reason to ask again.
  }, [offersWorktree, chosen.id, workdir, props.online, ready, gone]);
  const wt = isGroup
    ? groupRequest(wtOpts, wtBranch, wtRepos)
    : worktreeRequest(wtOpts, {
        on: wtOn,
        branch: wtBranch,
        base: wtBase,
        carry: wtCarry,
      });

  const pickProject = (path: string) => {
    setWorkdir(path);
    setPicked(true);
    setRunInit(true);
  };

  const pickDevice = (id: string) => {
    setDevice(id);
    setWorkdir('');
    setPicked(false);
    setAbout(initial.about);
    // Another device's login is listed relative to the execution device, so it is chosen again there.
    setUserPick((p) => (p?.host ? { ...p, host: '' } : p));
  };

  // changeTo goes on on another device: in the same project where it has that, else the user picks one.
  const changeTo = (id: string) => {
    pickDevice(id);
    if (chat) pickProject(CHAT);
    else if (project && !initial.about) setAbout(project);
    setError('');
  };
  const doneHere = () => {
    att.reset();
    setPrompt('');
    pasted.set([]);
    setAsked(null);
  };
  const go = () => {
    if (arrived && asked) {
      doneHere();
      props.onCreated(arrived, asked.device);
    } else if (asked) setAsked(null);
    else if (boss) setWhom('');
    else if (other) changeTo(other.id);
  };

  const placed = useRef(initial);
  useEffect(() => {
    if (placed.current === initial || initial.device === undefined) return;
    placed.current = initial;
    setAbout(initial.about);
    if (initial.device !== chosen.id) pickDevice(initial.device);
    if (initial.pick) setUserPick(initial.pick);
    if (initial.prompt) {
      setWhom('');
      const said = splitMessage(initial.prompt);
      // What the user wrote themselves stays below it.
      const mine = message !== '' && message !== filled;
      setPrompt(mine && prompt ? `${said.text}\n\n${prompt}` : said.text);
      pasted.set(mine ? [...said.pastes, ...pasted.pastes] : said.pastes);
      setFilled(initial.todo ? initial.prompt.trim() : '');
    }
    if (initial.workdir) {
      setWhom('');
      pickProject(initial.workdir);
    }
    ref.current?.focus();
  });

  const addProject = async () => {
    const r = await window.rift.addWorkdir();
    if (!r) return;
    if (!r.ok) {
      setError(r.error);
      return;
    }
    const added = r.data.find((d) => !projects.some((p) => p.path === d));
    await onProjects('');
    if (added) pickProject(added);
  };
  // Another device of the owner gets its project picked from its own folders (decision 0105).
  const [browsing, setBrowsing] = useState(false);
  const [newGroup, setNewGroup] = useState(false);
  const addRemoteProject = async (path: string) => {
    const r = await window.rift.addWorkdirAt(target, path);
    if (!r.ok) return r.error;
    const added = r.data.find((d) => !projects.some((p) => p.path === d));
    setBrowsing(false);
    await onProjects(target);
    if (added) pickProject(added);
    return '';
  };

  const slash = useSlash(
    { device: chosen.id, agent: engine, workdir: chat ? '' : workdir, chat },
    prompt,
    setPrompt,
  );

  const start = async () => {
    const p = message;
    if (busy || held || hasUploading(att.drafts)) return;
    const problem = unsentFiles(att.drafts) || messageProblem(p);
    if (problem) return setError(problem);
    if (!canSendMessage(p, att.drafts)) return;
    if (none) {
      setError(noDeviceOnline);
      return;
    }
    if (!workdir) {
      setError('先选一个项目');
      return;
    }
    if (!pick) {
      setError(notice || '请先选一个模型');
      return;
    }
    if (wt && !wt.branch) {
      setError('先填写 worktree 的分支名');
      return;
    }
    if (isGroup && wtRepos.on && !wtOpts && !wtErr) {
      setError('还在检查项目组里的仓库，请稍等');
      return;
    }
    if (wt?.repos?.length === 0) {
      setError('至少选一个仓库，或者关掉“新建 worktree”');
      return;
    }
    const usable = pickAvailability(pick, place);
    if (!usable.ok) {
      setError(`「${pickLabel(pick, place)}」现在用不了：${usable.note}`);
      return;
    }
    setBusy(true);
    setError('');
    const ids = await att.ids();
    if (!ids) return setBusy(false);
    // Asked again under the same id, the device never makes a second one.
    const id = asked?.id ?? newId();
    const request: CreateTaskRequest = {
      workdir: chat ? '' : workdir,
      ...(chat ? { chat: true } : {}),
      permission_mode: mode,
      ...pickTaskFields(pick),
      prompt: p,
      client_msg_id: id,
      ...(hasScript && !runInit ? { skip_init_script: true } : {}),
      ...(plan ? { plan: true } : {}),
      ...(goes?.how === 'here' ? { todo_id: initial.todo } : {}),
      ...(ids.length > 0 ? { attachment_ids: ids } : {}),
      ...(wt ? { worktree: wt } : {}),
    };
    let making = false;
    let task: string | undefined;
    const make = (link: Partial<CreateTaskRequest> = {}) => {
      making = true;
      task = link.todo_task_id;
      return window.rift.createTask(chosen.id, { ...request, ...link });
    };
    const r =
      keeper && goes?.how === 'along'
        ? await beginThere(
            {
              id: initial.todo ?? '',
              from: keeper.info?.device_id ?? '',
              to: chosen.info?.device_id ?? '',
            },
            async (req) =>
              unwrap(
                await window.rift.handTodo(keeper.id, initial.todo ?? '', req),
              ),
            async (link) => unwrap(await make(link)),
          ).then(
            (data) => ({ ok: true as const, data }),
            (e: Error) => ({
              ok: false as const,
              status: e instanceof Failed ? e.status : 400,
              error: e.message,
            }),
          )
        : await make();
    setBusy(false);
    if (r.ok) {
      try {
        rememberPick(window.localStorage, pick);
        if (isGroup && wtOpts?.ok)
          rememberChoice(window.localStorage, chosen.id, workdir, wtRepos);
      } catch {
        // Without storage the agent's default is picked next time.
      }
      doneHere();
      props.onCreated(r.data, chosen.id);
      return;
    }
    const had = !!asked && r.status === 409 && r.error.includes('创建过');
    if (!had && !(making && unheard(r.status, r.error)))
      return setError(r.error);
    setAsked({
      id,
      device: chosen.id,
      message: p,
      request,
      before:
        asked?.before ??
        props.tasks.filter((t) => t.device === chosen.id).map((t) => t.id),
      task: task ?? asked?.task,
      had,
    });
  };

  const note = said && (
    <div className="new-said" role="status">
      <Icon name="wifi-off" size={18} />
      <div>
        <b>{[said.title, said.hold].filter(Boolean).join('，')}</b>
        {said.text}
      </div>
      {said.go && (
        <button type="button" className="btn secondary" onClick={go}>
          {said.go}
        </button>
      )}
    </div>
  );
  const who = (bosses.length > 0 || boss) && (
    <Whom
      bosses={boss && !bosses.includes(boss) ? [boss, ...bosses] : bosses}
      online={there}
      value={boss?.key ?? ''}
      deviceName={props.deviceName}
      onPick={pickWhom}
    />
  );
  return (
    <main className="main">
      <div className="head">
        {props.lead}
        <span className="title">新建{bosses.length ? '' : '任务'}</span>
      </div>
      <div className="center">
        {boss ? (
          <>
            <div className="hello">要{boss.name}做什么？</div>
            <div className="big">
              {who}
              {note}
            </div>
            <TalkBox
              boss={boss}
              online={props.online}
              text={prompt}
              onText={setPrompt}
              pastes={pasted.pastes}
              onPastes={pasted.set}
              offers={offers}
              away={props.away}
              quotes={quotes}
              onQuotes={setRefs}
              att={att}
              error={note ? '' : error}
              onError={setError}
              held={held}
              asked={moved ? null : asked}
              onAsked={setAsked}
              shown={props.shown}
              onSaid={() => {
                setAsked(null);
                props.onBoss(boss);
              }}
            />
          </>
        ) : (
          <>
            <div className="hello">
              要做什么？
              <small>
                {none
                  ? noDeviceOnline
                  : pick?.provider_id
                    ? `文件和命令都在 ${chosen.id ? chosen.name : '这台电脑'} 上运行，Agent 使用模型供应商「${providers?.providers.find((v) => v.provider.id === pick.provider_id)?.provider.name ?? '模型供应商'}」。`
                    : host.id
                      ? `文件和命令都在 ${chosen.id ? chosen.name : '这台电脑'} 上运行，Agent 在 ${host.name} 上运行，用那台设备上登录的账号。`
                      : chosen.id
                        ? `文件和命令都在 ${chosen.name} 上运行，Agent 使用那台设备上登录的账号。`
                        : '文件和命令都在这台电脑上运行，Agent 使用这台电脑上登录的账号。'}
              </small>
            </div>
            <div className="big">
              {who}
              {note}
              {!note && error && (
                <div className="form-err" role="alert">
                  {error}
                </div>
              )}
              {!note && !error && notice && (
                <div className="gh-note pick-note">{notice}</div>
              )}
              {!note && !error && goes?.note && (
                <div className="gh-note pick-note">{goes.note}</div>
              )}
              <div className={offersWorktree ? 'wt-wrap' : undefined}>
                <div
                  className={`box${att.dragging ? ' dropping' : ''}`}
                  {...att.dragProps}
                >
                  <SlashMenu
                    items={slash.items}
                    selected={slash.selected}
                    onPick={slash.pick}
                  />
                  <DraftStrip
                    drafts={att.drafts}
                    disabled={busy || !props.online}
                    onRemove={att.remove}
                    onRetry={att.retry}
                  />
                  <PastedStrip
                    pastes={pasted.pastes}
                    disabled={busy || !props.online}
                    onChange={pasted.set}
                    onType={(p) => setPrompt(typed(p))}
                  />
                  <textarea
                    ref={ref}
                    value={prompt}
                    aria-label="要做的事"
                    placeholder={`描述要做的事，可粘贴或拖入图片和文件，${sendHint(sendKey)}`}
                    onChange={(e) => setPrompt(e.target.value)}
                    onPaste={pasted.onPaste}
                    onKeyDown={(e) => {
                      if (slash.onKeyDown(e)) return;
                      const does = enterDoes(e.nativeEvent, sendKey);
                      if (does === 'newline') breakLine(e);
                      else if (does) {
                        e.preventDefault();
                        void start();
                      }
                    }}
                  />
                  <div className="bar">
                    <div className="opts">
                      <button
                        type="button"
                        className="pick"
                        aria-label="添加附件"
                        title="添加图片或文件"
                        disabled={busy || !props.online || held}
                        onClick={() => void att.pick()}
                      >
                        <Icon name="paperclip" size={14} />
                      </button>
                      <PickMenu
                        label="执行设备"
                        className={`mono shrink${gone ? ' away' : ''}`}
                        title={`执行设备：${chosen.name}，文件和命令在这台设备上运行`}
                        items={[
                          { kind: 'heading', label: '执行设备' },
                          ...(gone
                            ? [
                                {
                                  kind: 'radio' as const,
                                  label: chosen.name,
                                  hint: '离线',
                                  checked: true,
                                  disabled: true,
                                  onPick: () => {},
                                },
                              ]
                            : []),
                          ...options.map(
                            (o): PickItem => ({
                              kind: 'radio',
                              label: o.name,
                              hint: o.id ? undefined : '本机',
                              checked: o.id === chosen.id,
                              onPick: () => pickDevice(o.id),
                            }),
                          ),
                        ]}
                      >
                        <Icon name="laptop" size={13} />
                        <span className="ell hide-narrow">{chosen.name}</span>
                        {gone && <span className="hide-narrow">· 离线</span>}
                      </PickMenu>
                      <AgentModelPicker
                        className="first"
                        place={place}
                        prefs={props.prefs}
                        current={pick}
                        fallback="选一个模型"
                        title={
                          pick
                            ? pickLabel(pick, place)
                            : notice || 'Agent 和模型'
                        }
                        way={null}
                        onPick={setUserPick}
                        onEffort={(effort) =>
                          pick && setUserPick({ ...pick, effort })
                        }
                        onManage={props.onManageAgent}
                      />
                      <ProjectPicker
                        projects={projects}
                        chat={canChat}
                        value={workdir}
                        empty={
                          projects.length > 0
                            ? '选一个项目'
                            : chosen.id && !chosen.mine
                              ? '这台设备还没有项目，请在它上面添加'
                              : chosen.id
                                ? '这台设备还没有项目'
                                : '还没有项目'
                        }
                        onPick={pickProject}
                        onNewGroup={
                          none || !chosen.mine
                            ? undefined
                            : () => setNewGroup(true)
                        }
                        onAdd={
                          none
                            ? undefined
                            : !chosen.id
                              ? () => void addProject()
                              : chosen.mine
                                ? () => setBrowsing(true)
                                : undefined
                        }
                        onManage={props.onManageProjects}
                      />
                      <PickMenu
                        label="权限模式"
                        className={plan ? 'on' : ''}
                        title={`权限：${modeName[mode]}${plan ? '；先出计划：Agent 先写计划，你确认后再动手' : ''}`}
                        items={[
                          { kind: 'heading', label: '权限' },
                          ...(Object.keys(modeName) as PermissionMode[]).map(
                            (m): PickItem => ({
                              kind: 'radio',
                              label: modeName[m],
                              icon: modeIcon[m],
                              checked: mode === m,
                              onPick: () => setMode(m),
                            }),
                          ),
                          { kind: 'divider' },
                          {
                            kind: 'check',
                            label: '先出计划',
                            hint: '先写计划，你确认后再动手',
                            icon: 'plan',
                            checked: plan,
                            onPick: () => setPlan((v) => !v),
                          },
                        ]}
                      >
                        <Icon name={modeIcon[mode]} size={14} />
                        {plan && <Icon name="plan" size={14} />}
                      </PickMenu>
                    </div>
                    <button
                      className="send"
                      aria-label="开始"
                      onClick={start}
                      disabled={
                        busy ||
                        !props.online ||
                        !pick ||
                        held ||
                        !canSendMessage(message, att.drafts)
                      }
                    >
                      <Icon name="up" size={16} />
                    </button>
                  </div>
                </div>
                {offersWorktree && (
                  <WorktreeTray
                    on={isGroup ? wtRepos.on : wtOn}
                    ok={!!wtOpts?.ok}
                    note={worktreeNote(wtOpts, wtErr)}
                    info={worktreeInfo(wtOpts)}
                    onToggle={(on) =>
                      isGroup ? setWtRepos((c) => ({ ...c, on })) : setWtOn(on)
                    }
                    branch={wtBranch}
                    onBranch={setWtBranch}
                  >
                    {isGroup && wtOpts ? (
                      <GroupPickers
                        device={chosen.id}
                        path={workdir}
                        opts={wtOpts}
                        choice={wtRepos}
                        onChange={setWtRepos}
                      />
                    ) : (
                      <>
                        <BasePicker
                          device={chosen.id}
                          workdir={workdir}
                          value={wtBase}
                          known={wtOpts?.branches ?? []}
                          onPick={(b) => setWtBase(b.name)}
                        />
                        {wtOpts?.has_changes && canCarry(wtOpts, wtBase) && (
                          <Carry checked={wtCarry} onChange={setWtCarry} />
                        )}
                      </>
                    )}
                  </WorktreeTray>
                )}
              </div>
              {busy && !!wt?.repos && (
                <div className="gh-note" role="status">
                  正在为 {wt.repos.length} 个仓库新建 worktree…
                </div>
              )}
              {hasScript && (
                <label className="init-opt">
                  <input
                    type="checkbox"
                    checked={runInit}
                    onChange={(e) => setRunInit(e.target.checked)}
                  />
                  运行初始化脚本
                </label>
              )}
            </div>
          </>
        )}
      </div>
      {newGroup && (
        <NewGroupDialog
          device={target}
          deviceName={chosen.name || '本机'}
          onCreated={(p) => {
            setNewGroup(false);
            void onProjects(target).then(() => pickProject(p.path));
          }}
          onCancel={() => setNewGroup(false)}
        />
      )}
      {browsing && (
        <FolderPicker
          device={target}
          deviceName={chosen.name}
          onPick={addRemoteProject}
          onCancel={() => setBrowsing(false)}
        />
      )}
    </main>
  );
}
