import {
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useReducer,
  useRef,
  useState,
} from 'react';
import { banner } from './account';
import { LoginPage, MustChangePassword, ServerBanner } from './AccountViews';
import { KeptDialog } from './KeptSettings';
import {
  type LocalUse,
  nothingKept,
  readLocalUse,
  saveLocalUse,
} from './localuse';
import { BootPage, useTick } from './Boot';
import { boot } from './startup';
import { prefsList, useAgentPrefs } from './agentprefs';
import { NewTask } from './NewTask';
import { usePorts } from './ports';
import { PortsPanel } from './PortsPanel';
import { SettingsView } from './SettingsView';
import { type SettingsAt, firstSettings } from '../../shared/settingsnav';
import { Sidebar } from './Sidebar';
import {
  type DeviceTask,
  initialState,
  pendingRequests,
  reduce,
  resolvedText,
  taskKey,
  taskOf,
} from '../../shared/state';
import { checkTitle } from './rename';
import { projectsToLoad } from './remoteprojects';
import { type Focus, type Place, TaskView } from './TaskView';
import { panelTask } from './panels/command';
import { isWeb } from './platform';
import {
  APPEARANCE_KEY,
  chatPixels,
  loadAppearance,
  saveAppearance,
} from './appearance';
import { loadDefaultMode, saveDefaultMode } from '../../shared/defaultmode';
import { loadRecentHours, saveRecentHours } from './listview';
import type { DiffView } from '../../shared/diffblock';
import { DiffViews, loadDiffView, saveDiffView } from './diffview';
import { loadSendKey, saveSendKey, SendKeys } from './sendkey';
import { SidebarHandle, useWindowWidth } from './SideHandle';
import {
  loadSidebar,
  saveSidebar,
  type SidebarState,
  sidebarWidth,
} from './sidebarwidth';
import { SearchDialog, type SearchScope } from './SearchDialog';
import { loadDock, saveDock } from './dockbadge';
import { loadHidden, setHidden, wholeProject } from '../../shared/hidden';
import {
  type Context,
  loadEnabled,
  saveEnabled,
  StatusWatcher,
} from '../../shared/notify';
import { asksToGoOn } from '../../shared/sessionlist';
import { bossWork } from '../../shared/bosswork';
import { endingOf } from '../../shared/taskmenu';
import { CutNews, isCut } from '../../shared/cutoff';
import { StopNews, waitsAs } from '../../shared/line';
import { newId } from './uuid';
import { useMarks } from './usemarks';
import type { CutActions } from './CutOff';
import type { ProjectRef } from './Projects';
import type { ServiceState } from './rift';
import { useHistories } from './history';
import { useSeeing, useSeen } from './seen';
import {
  isUnseen,
  seenTeller,
  unreadIn,
  unreadOf,
  unreadText,
} from '../../shared/seen';
import { seenUntil } from '../../shared/unseen';
import type { Asked, Decide } from './Waiting';
import { Icon } from './Icon';
import { departed, unlisted } from '../../shared/lastseen';
import { useLastSeen } from './lastseen';
import { useBulk } from './bulkrun';
import {
  asksIn,
  changeFor,
  doingNow,
  type EndAct,
  GO_ON,
  kindOf,
  notEnded,
  placeOf,
  startPrompt,
  taskPlaces,
  type Thing,
  thingKey,
  things,
  uncheckedTasks,
  waitingIn,
} from '../../shared/board';
import { BOARD_AT, BoardPage } from './Board';
import { DraftsHere } from './drafts';
import { TopNav } from './TopNav';
import { begin, pageKey, step, visit } from './visits';
import { useBoards } from './useboard';
import { LimitPage } from './BossModels';
import { useBosses } from './categories';
import { Cleanup } from './Cleanup';
import { useCleanJobs } from './cleanjobs';
import { TaskFacts, withWork } from './Bosses';
import { ArchiveWork, WorkPeek, Works } from './Works';
import { useWorks } from './useworks';
import {
  asWorks,
  boardsApart,
  bossOfWork,
  type HereWork,
  inWorks,
  standsApart,
  talkOf,
  worksNotes,
  worksOn,
} from '../../shared/workview';
import { deviceIcon } from './Devices';
import { allTold } from '../../shared/sidepages';
import { useSidePage } from './sidepage';
import type { PlaceFacts } from './Workplace';
import { useTaskActions } from './taskactions';
import { taskPlace } from '../../shared/chat';
import type { Quote } from '../../shared/quote';
import { type ListedProject, projectNamer } from '../../shared/projects';
import {
  type About,
  placeKey,
  placesOf,
  projectOf,
  sameProjects,
  taskDir,
  unlistedDirs,
} from '../../shared/sameproject';
import {
  boardNotes,
  type Look,
  missing,
  UNLISTED,
} from '../../shared/outofsight';
import {
  apart,
  bossFor,
  bossy,
  type DeviceCategories,
  onDevice,
  within,
} from '../../shared/bosses';
import { ownDevices } from '../../shared/bosspage';
import { jobAt } from '../../shared/cleanjob';
import { cleaners } from '../../shared/cleanup';
import { needsYou } from '../../shared/sessionlist';
import { agentHosts, taskAgentHost } from '../../shared/agentchoice';
import type { ModelPick } from '../../shared/agentpick';
import { CHAT } from '../../shared/chat';
import type { Spot } from '../../shared/spot';
import type { Boss } from '../../shared/bosses';
import { offersOf } from '../../shared/projectref';
import { forEachTask } from '../../shared/bulk';
import { deviceOrder, noneThere, ownMachines } from '../../shared/devices';
import type {
  AccessibleDevice,
  Device,
  Info,
  LocalAccount,
  LocalSettings,
  PermissionDecisionResponse,
  PortMap,
  Project,
  SettledNote,
  TodoChange,
  TodoWords,
} from '../../shared/types';
import { takenNow } from '../../shared/settled';

function useNow(ms: number): Date {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const t = setInterval(() => setNow(new Date()), ms);
    return () => clearInterval(t);
  }, [ms]);
  return now;
}

// The new-task box stays mounted but hidden behind settings, and can keep focus for a moment after hiding.
const typing = (e: KeyboardEvent) =>
  e.target instanceof HTMLElement &&
  (e.target.isContentEditable ||
    ['INPUT', 'TEXTAREA', 'SELECT'].includes(e.target.tagName)) &&
  e.target.checkVisibility();

// The same each time: another empty list would look like something new in the conversation.
const noThings: Thing[] = [];

export function App(props: { onAppearance: () => void }) {
  const [state, dispatch] = useReducer(reduce, initialState);
  // Set in a window that only holds this task's right-hand panels.
  const [panelsFor] = useState(() => panelTask(window.location.hash));
  const [selected, setSelected] = useState<string | null>(panelsFor);
  // Tells the sidebar that a task is opened, which then turns to its page.
  const opened = useRef<(inList?: string) => void>(() => {});
  // The tasks whose panels are in such a window.
  const [popped, setPopped] = useState<string[]>([]);
  const [info, setInfo] = useState<Info | null>(null);
  const [settings, setSettings] = useState<SettingsAt | null>(null);
  // Where settings was last left this run, so opening it again goes back there.
  const lastSettings = useRef<SettingsAt | null>(null);
  const [devices, setDevices] = useState<Device[]>([]);
  const [service, setService] = useState<ServiceState>({ state: 'starting' });
  const [notice, setNotice] = useState('');
  // The projects of each device as it listed them; settings changes these. lastProjects are those of devices that have
  // not answered since the start, as last seen: enough for the list, not to be edited.
  const [projects, setProjects] = useState<Record<string, Project[]>>({});
  const [lastProjects, setLastProjects] = useState<
    Record<string, ListedProject[]>
  >({});
  const known = useMemo(
    () => ({ ...lastProjects, ...projects }),
    [lastProjects, projects],
  );
  const [hidden, setHiddenKeys] = useState(() =>
    loadHidden(window.localStorage),
  );
  const [notifyOn, setNotifyOn] = useState(() =>
    loadEnabled(window.localStorage),
  );
  const [dockOn, setDockOn] = useState(() => loadDock(window.localStorage));
  const [diffView, setDiffView] = useState(() =>
    loadDiffView(window.localStorage),
  );
  const diffViews = useMemo(
    () => ({
      view: diffView,
      setView: (v: DiffView) => {
        setDiffView(v);
        saveDiffView(window.localStorage, v);
      },
    }),
    [diffView],
  );
  const [sendKey, setSendKey] = useState(() =>
    loadSendKey(window.localStorage),
  );
  const [defaultMode, setDefaultMode] = useState(() =>
    loadDefaultMode(window.localStorage),
  );
  const [recentHours, setRecentHours] = useState(() =>
    loadRecentHours(window.localStorage),
  );
  const [appearance, setAppearance] = useState(() =>
    loadAppearance(window.localStorage),
  );
  const [side, setSide] = useState(() => loadSidebar(window.localStorage));
  const leftWidth = sidebarWidth(side, useWindowWidth());
  const changeSide = (s: SidebarState, done = true) => {
    setSide(s);
    if (done) saveSidebar(window.localStorage, s);
  };
  // Where the new-task page starts, and with what; each new one is another object.
  const [draft, setDraft] = useState<{
    device?: string;
    workdir?: string;
    pick?: ModelPick;
    prompt?: string;
    todo?: string;
    about?: About;
  }>({});
  // The board shows instead of a task or the new-task page.
  const [board, setBoard] = useState(false);
  const [portsOpen, setPortsOpen] = useState(false);
  const showPorts = useCallback(() => setPortsOpen(true), []);
  // Counts how often the board was opened at what is over; 0 is at its beginning.
  const [boardEnded, setBoardEnded] = useState(0);
  // The boss whose finished tasks the user is cleaning up, by its category.
  const [cleaning, setCleaning] = useState('');
  // It was opened to see what came of the last time.
  const [cleanedShown, setCleanedShown] = useState(false);
  const openCleaned = useRef(() => {});
  // n remounts the dialog so each opening starts empty with its own scope.
  const [search, setSearch] = useState<{
    n: number;
    scope: SearchScope | null;
  } | null>(null);
  // Where the task that is opened is to be read: at a message, or at what it asks. Its page finds that out by itself when
  // neither is said.
  const [focus, setFocus] = useState<Focus>();
  const [toAsk, setToAsk] = useState(0);
  const looks = useRef(0);
  // How far the user has read in the tasks they did not read to the end, by key.
  const [read] = useState(() => new Map<string, number>());
  const lookAt = useCallback((at?: number | 'asked', spot?: Spot) => {
    const n = ++looks.current;
    setFocus(typeof at === 'number' ? { seq: at, n, spot } : undefined);
    setToAsk(at === 'asked' ? n : 0);
  }, []);
  // Where the user left the conversations they were in, by key, and what they have written and not sent.
  const [places] = useState(() => new Map<string, Place>());
  const drafts = useContext(DraftsHere);
  // Whether some of that is on the new-task page.
  const [drafted, setDrafted] = useState(false);
  // The pages the user has been at. What brought them to the one that shows now makes no difference.
  const page = { selected, board, settings };
  const [been, setBeen] = useState(() => begin(page));
  const visits = visit(been, page);
  if (visits !== been) setBeen(visits);
  // Where a quote led the reader away from, now that at is open: where they were in the conversation from, or else the
  // message at seq that has the quote.
  const [left, setLeft] = useState<{
    at: string;
    from: string;
    seq: number;
    spot?: Spot;
  }>();
  // A task that the message written in the conversation key is to be about, picked in a window of panels.
  const [about, setAbout] = useState<{
    key: string;
    task: string;
    n: number;
  }>();
  // The conversation the user is choosing something to quote from.
  const [browsed, setBrowsed] = useState('');
  // The one device the sidebar shows; every start begins with all of them.
  const [onlyDevice, setOnlyDevice] = useState<string>();
  const [account, setAccount] = useState<LocalAccount | null>(null);
  // Bumped after logging in, so the device list asked for before (and refused) is read again at once.
  const [loggedInAt, setLoggedInAt] = useState(0);
  const [localUse, setLocalUse] = useState(() =>
    readLocalUse(window.localStorage),
  );
  const useLocally = (v: LocalUse) =>
    setLocalUse(saveLocalUse(window.localStorage, v));
  // What this computer keeps from before the login, while the user is asked about it; adding it starts the new-task
  // page over, which had read the account's providers without it.
  const [kept, setKept] = useState<LocalSettings | null>(null);
  const [added, setAdded] = useState(0);
  const now = useNow(30_000);
  const online = state.connection === 'up';
  const ready = service.state === 'ready';

  const viewing =
    selected && !board && settings === null && state.tasks[selected]
      ? selected
      : null;
  const notifyCtx = useRef<Omit<Context, 'focused'>>({
    enabled: notifyOn,
    muted: new Set(),
    viewing,
  });
  const [watcher] = useState(() => new StatusWatcher(Date.now()));
  const [cutNews] = useState(() => new CutNews(window.localStorage));
  const [stopNews] = useState(() => new StopNews(window.localStorage));

  useEffect(() => {
    const off = window.rift.onService(setService);
    void window.rift.service().then(setService);
    return off;
  }, []);

  useEffect(() => {
    if (!ready) return;
    return window.rift.subscribe(
      (notice) => {
        dispatch({ type: 'notice', notice });
        const ctx = {
          ...notifyCtx.current,
          focused: document.hasFocus(),
        };
        const note = watcher.see(notice, ctx, cutNews, stopNews);
        if (note && panelsFor === null) void window.rift.notify(note);
      },
      (connection) => dispatch({ type: 'connection', connection }),
    );
  }, [ready, watcher, cutNews, stopNews, panelsFor]);

  useEffect(() => {
    if (panelsFor === null) return window.rift.panelWindows?.onOpen(setPopped);
  }, [panelsFor]);

  useEffect(
    () =>
      window.rift.onOpenTask((key, quote) => {
        setSelected(key);
        opened.current();
        setBoard(false);
        setSettings(null);
        lookAt(quote ? undefined : 'asked');
        if (quote) setAbout((a) => ({ key, task: quote, n: (a?.n ?? 0) + 1 }));
      }),
    [lookAt],
  );

  const loadInfo = () =>
    void window.rift.info().then((r) => r.ok && setInfo(r.data));

  useEffect(() => {
    if (online) loadInfo();
  }, [online]);

  const loadAccount = useCallback(
    () => void window.rift.account().then((r) => r.ok && setAccount(r.data)),
    [],
  );

  useEffect(() => {
    if (!online) return;
    loadAccount();
    const t = setInterval(loadAccount, settings ? 5_000 : 15_000);
    return () => clearInterval(t);
  }, [online, settings, loadAccount]);

  // Logging in to another account or out clears this device's task history in riftd; reloading drops the stale copy shown here.
  const accountChanged = (fresh: boolean) => {
    if (fresh) window.location.reload();
    else {
      loadAccount();
      loadInfo();
      setLoggedInAt(Date.now());
    }
  };

  // After a login that ends the use without an account, however it was made. Asked of the account as each poll reads it,
  // so a riftd that did not answer is asked again.
  useEffect(() => {
    if (!account?.logged_in || !localUse || panelsFor !== null) return;
    void window.rift.localSettings().then((r) => {
      if (!r.ok) return;
      if (!nothingKept(r.data)) setKept(r.data);
      useLocally('');
    });
  }, [account, localUse, panelsFor]);

  const retry = async () => {
    setService({ state: 'starting' });
    setService(await window.rift.retryService());
  };

  useEffect(() => {
    if (!online) return;
    const load = () => {
      void window.rift.devices().then((r) => r.ok && setDevices(r.data));
      // Settings shows whether this device's agents are installed and signed in; they change while it is open.
      if (settings) loadInfo();
    };
    load();
    const t = setInterval(load, settings ? 5_000 : 15_000);
    return () => clearInterval(t);
  }, [online, settings !== null, loggedInAt]);

  const loadProjects = useCallback(async (device: string) => {
    const r = await window.rift.projects(device);
    if (!r.ok) return null;
    setProjects((p) => ({ ...p, [device]: r.data }));
    return r.data;
  }, []);

  // Projects of this device and of the other online devices, for names and icons.
  useEffect(() => {
    if (online && !isWeb()) void loadProjects('');
  }, [online, loadProjects]);
  // Each device poll asks again for devices whose projects failed or came back empty; read through a ref
  // so an empty answer waits for the next poll instead of asking again at once.
  const projectsNow = useRef(projects);
  projectsNow.current = projects;
  useEffect(() => {
    if (!online) return;
    for (const id of projectsToLoad(devices, projectsNow.current))
      void loadProjects(id);
  }, [online, devices, loadProjects]);
  // Names and groups may have been changed from another client while this window was in the background.
  const refreshed = useRef(Date.now());
  useEffect(() => {
    const again = () => {
      if (!online || Date.now() - refreshed.current < 30_000) return;
      refreshed.current = Date.now();
      for (const id of Object.keys(projects))
        if (deviceOnline(id)) void loadProjects(id);
    };
    window.addEventListener('focus', again);
    return () => window.removeEventListener('focus', again);
  });

  const select = (id: string | null, at?: number | 'asked', spot?: Spot) => {
    setLeft(undefined);
    setSelected(id);
    opened.current();
    setBoard(false);
    setSettings(null);
    lookAt(at, spot);
  };

  const hide = (places: ProjectRef[], h: boolean) =>
    setHiddenKeys((c) =>
      places.reduce(
        (keys, p) =>
          setHidden(window.localStorage, keys, placeKey(p.device, p.path), h),
        c,
      ),
    );

  // comeBack puts the reader where they left the conversation; at its end that is what they have not seen since.
  const comeBack = (key: string | null) => {
    const at = key === null ? undefined : places.get(key);
    if (!at || at.spot === 'end') lookAt();
    else lookAt(at.seq, at.spot);
  };
  const closeSettings = () => {
    if (settings === null) return;
    setSettings(null);
    comeBack(selected);
  };
  const goThrough = (by: -1 | 1) => {
    const i = step(
      visits,
      by,
      (p) =>
        p.settings !== null ||
        p.board ||
        p.selected === null ||
        !!state.tasks[p.selected],
    );
    if (i === null) return undefined;
    return () => {
      const to = visits.all[i];
      // The one behind settings or the board may be gone.
      const key = to.selected && state.tasks[to.selected] ? to.selected : null;
      setBeen({ ...visits, at: i });
      setLeft(undefined);
      setSelected(key);
      setBoard(to.board);
      setSettings(to.settings);
      if (to.settings) lastSettings.current = to.settings;
      comeBack(key);
    };
  };

  // newTask opens the new-task page, for a device and project when they are given.
  const newTask = (device?: string, workdir?: string) => {
    // What is written there stays with where it was for.
    if (device !== undefined || !drafted) setDraft({ device, workdir });
    select(null);
  };
  // With one device in the list, a new task is for that one.
  const newTaskHere = () =>
    newTask(only !== undefined && deviceOnline(only) ? only : undefined);

  useEffect(() => {
    const remote = devices
      .filter((d) => d.online && !d.local)
      .map((d) => d.info.device_id);
    void window.rift.watchDevices(remote);
  }, [devices]);

  const me = account?.account?.user_id ?? '';
  const locally = !!account && !account.logged_in && localUse === 'on';
  // Nobody's tasks but the ones on this computer, which still end without the user looking.
  const user = account
    ? account.logged_in
      ? me
      : locally
        ? 'local'
        : ''
    : undefined;
  const signedIn = !!user && !account?.account?.must_change_password;
  const looked = useSeen(user);
  // A window of panels does not show the conversation.
  useSeeing(
    viewing && panelsFor === null ? state.tasks[viewing] : undefined,
    looked,
    viewing ? state.events[viewing] : undefined,
    read,
  );
  // Which categories there are is only known further down.
  const categoriesNow = useRef<DeviceCategories>({});
  const {
    boards,
    failed: boardsFailed,
    ended,
    names: boardNames,
    put: putTodo,
    forget: forgetBoards,
  } = useBoards({
    connected: online,
    devices,
    moved: state.boards,
    user,
    kind: (t) => kindOf(t, categoriesNow.current),
  });
  const lastNames = useLastSeen({
    user,
    tasks: state.tasks,
    projects: known,
    deviceName: (id) => deviceName(id),
    called: (id) => thingsBy.get(id)?.title,
    unchecked: (id) => {
      const thing = thingsBy.get(id);
      return thing && placeOf(thing) === 'finished';
    },
    onRestore: (seen) => {
      dispatch({ type: 'restore', tasks: seen.tasks });
      setLastProjects(seen.projects);
    },
  });
  const deviceName = useCallback(
    (device: string) =>
      device
        ? (devices.find((d) => d.info.device_id === device)?.info.name ??
          lastNames[device] ??
          (boardNames[device] || device))
        : '本机',
    [devices, lastNames, boardNames],
  );
  // As last heard: while riftd does not answer, a banner says so and the list must not jump around for a short break.
  const deviceOnline = useCallback(
    (device: string) =>
      device === '' ||
      devices.some((d) => d.info.device_id === device && d.online),
    [devices],
  );
  const owns = useCallback(
    (device: string) =>
      devices.find((d) => d.info.device_id === device)?.mine !== false,
    [devices],
  );
  const tasks = useMemo(() => Object.values(state.tasks), [state.tasks]);
  const [tellSeen] = useState(() =>
    seenTeller(async (t, req) => {
      const r = await window.rift.setSeen(t.device, t.id, req);
      return r.ok || (r.status > 0 && r.status < 500);
    }),
  );
  useEffect(() => {
    if (looked.seen && panelsFor === null)
      tellSeen(tasks, me, looked.seen, deviceOnline);
  }, [tellSeen, tasks, me, looked.seen, deviceOnline, panelsFor]);
  const unread = unreadText(unreadIn(tasks, looked.seen));
  const docked = dockOn ? unread : '';
  useEffect(() => {
    if (panelsFor === null) void window.rift.setBadge(docked);
  }, [docked, panelsFor]);
  const order = useMemo(
    () => deviceOrder(devices, unlisted(state.tasks, known, devices), isWeb()),
    [devices, state.tasks, known],
  );
  // This device's own id, which other devices' projects are put together with.
  const self =
    info?.device_id ?? devices.find((d) => d.local)?.info.device_id ?? '';
  const { listed, muted, mute } = useMarks({
    connected: online,
    devices,
    tasks,
    known,
    self,
    marked: state.marked,
    online: deviceOnline,
    reload: loadProjects,
  });
  notifyCtx.current = { enabled: notifyOn, muted, viewing };
  const same = useMemo(
    () => sameProjects(placesOf(tasks, listed), order, self),
    [tasks, listed, order, self],
  );
  // Work in a folder its device did not list may be in a project made since; each folder is asked about once.
  const askedAbout = useRef(new Set<string>());
  useEffect(() => {
    for (const [device, dirs] of unlistedDirs(tasks, projects)) {
      const fresh = dirs
        .map((d) => placeKey(device, d))
        .filter((k) => !askedAbout.current.has(k));
      for (const k of fresh) askedAbout.current.add(k);
      if (fresh.length) void loadProjects(device);
    }
  }, [tasks, projects, loadProjects]);
  const machines = useMemo(() => ownMachines(devices), [devices]);
  // The works of all devices, which stand by themselves: what is done in one is in no list of its boss (decision 0296).
  const {
    seen: seenWorks,
    works: wholes,
    read: worksRead,
    lost: lostWork,
    put: putWork,
    again: readWorks,
    forget: forgetWorks,
    archived: archivedWorks,
    loadArchived,
  } = useWorks({
    connected: online,
    devices,
    keeps: !!info?.keeps_works,
    self,
    moved: state.works,
    user,
    boards,
    tasks,
  });
  const elsewhere = useMemo(
    () => standsApart(wholes, lostWork),
    [wholes, lostWork],
  );
  const ownBoards = useMemo(
    () => boardsApart(boards, elsewhere),
    [boards, elsewhere],
  );
  const boardWaiting = useMemo(
    () => waitingIn(asWorks(things(boards), wholes)),
    [boards, wholes],
  );
  const unchecked = useMemo(() => uncheckedTasks(boards), [boards]);
  const thingsBy = useMemo(() => taskPlaces(boards), [boards]);
  // settle ends something: what is there to be looked at is fine, or the check is not waited for. Or it takes that back.
  const changeThing = useCallback(
    async (t: Thing, req: TodoChange) => {
      const r = await window.rift.changeTodo(t.device, t.id, req);
      if (r.ok) putTodo(t.device, r.data, t);
      return r.ok ? null : r.error;
    },
    [putTodo],
  );
  const settle = useCallback(
    async (t: Thing, act: EndAct) => {
      const req = changeFor(t, act);
      return req ? changeThing(t, req) : null;
    },
    [changeThing],
  );
  const setupThing = (t: Thing) => {
    setDraft({
      device: t.device,
      workdir: t.project,
      prompt: startPrompt(t),
      todo: t.id,
      about:
        t.place ??
        projects[t.device]?.find((p) => p.path === t.project) ??
        undefined,
    });
    select(null);
  };
  const {
    bosses: withWholes,
    categories,
    put: putCategories,
  } = useBosses({
    connected: online,
    tasks,
    devices,
    order,
    deviceOnline,
    now,
    open: selected ? state.tasks[selected] : undefined,
  });
  categoriesNow.current = categories;
  const living = useMemo(
    () => withWholes.map((b) => apart(b, elsewhere, deviceOnline)),
    [withWholes, elsewhere, deviceOnline],
  );
  // How much waits is the same below the boss, beside its conversation and on the phone (decision 0228).
  const works = useMemo(
    () =>
      new Map(
        living.map((b) => [b.key, bossWork(b, ownBoards, deviceOnline, ended)]),
      ),
    [living, ownBoards, deviceOnline, ended],
  );
  const bosses = useMemo(
    () => living.map((b) => withWork(b, works.get(b.key)!)),
    [living, works],
  );
  const look = useMemo<Look>(
    () => ({
      gone: state.gone,
      heard: state.heard,
      order,
      online: deviceOnline,
      deviceName,
    }),
    [state.gone, state.heard, order, deviceOnline, deviceName],
  );
  const openThing = useCallback(
    (t: Thing) => {
      drafts.set(BOARD_AT, t.key);
      setBoard(true);
      setBoardEnded(0);
      setSettings(null);
    },
    [drafts],
  );
  const otherTasks = useMemo(
    () => ({
      find: (device: string, id: string) => taskOf(state.tasks, device, id),
      missing: (id: string) => missing('这个任务', id, look),
      deviceName,
      doing: (id: string) => doingNow(boards, id),
      placeOf: (id: string) => {
        const thing = thingsBy.get(id);
        return thing && placeOf(thing);
      },
      nameOf: (id: string) => thingsBy.get(id)?.title,
      thing: (device: string, id: string) =>
        things(boards).find((t) => t.key === thingKey(device, id)),
      waits: (t: Thing) =>
        waitsAs(
          t,
          [...works.values()].flatMap((w) => w.hands ?? []),
        ),
      openThing: panelsFor === null ? openThing : undefined,
      openCleaned: panelsFor === null ? () => openCleaned.current() : undefined,
      taken: (n: SettledNote, device: string) =>
        takenNow(n, { boards, device, online: deviceOnline }),
      takeBack: (t: Thing) => settle(t, 'next'),
      change: changeThing,
      toWords: (w: TodoWords, device: string) => {
        const chat = taskOf(state.tasks, w.device_id || device, w.chat_id);
        if (!chat) return `${missing('那段对话', w.chat_id, look)}。`;
        if (!deviceOnline(chat.device))
          return `那段对话在「${deviceName(chat.device)}」上，它现在离线。`;
        setLeft(undefined);
        setSelected(chat.key);
        opened.current();
        setBoard(false);
        setSettings(null);
        lookAt(w.seq);
        return '';
      },
      online: deviceOnline,
      open: (key: string, at?: 'asked') => {
        // A window of panels stays with its own conversation.
        if (panelsFor !== null)
          return void window.rift.panelWindows?.openTask(key);
        setSelected(key);
        opened.current();
        setBoard(false);
        setSettings(null);
        lookAt(at);
      },
    }),
    [
      state.tasks,
      deviceOnline,
      deviceName,
      boards,
      thingsBy,
      works,
      openThing,
      panelsFor,
      lookAt,
      settle,
      changeThing,
      look,
    ],
  );
  // A device that is gone from the list takes the filter with it.
  const only =
    onlyDevice !== undefined && order.includes(onlyDevice)
      ? onlyDevice
      : undefined;
  // Every boss is in the sidebar whichever device it shows, with what is done on that one (decision 0293).
  const listedBosses = useMemo(
    () =>
      only === undefined
        ? bosses
        : living.map((all) => {
            const b = onDevice(all, only, deviceOnline);
            return withWork(b, bossWork(b, ownBoards, deviceOnline, ended));
          }),
    [only, bosses, living, ownBoards, deviceOnline, ended],
  );

  // The device list can be short right after riftd starts, so rift-server is asked before anything is forgotten.
  const serverOnline = !!account?.server_online;
  // Which other devices there are is only known once rift-server was reached.
  const cutOffServer =
    !!account?.logged_in && !serverOnline && devices.every((d) => d.local);
  useEffect(() => {
    const ids = unlisted(
      state.tasks,
      { ...listed, ...boards, ...seenWorks },
      devices,
    );
    if (!serverOnline || ids.length === 0) return;
    let live = true;
    void window.rift
      .server<AccessibleDevice[]>('GET', 'accessible-devices')
      .then((r) => {
        if (!live) return;
        const left = departed(ids, r.ok ? r.data : null);
        if (left.length === 0) return;
        for (const device of left) dispatch({ type: 'forget', device });
        const others = <T,>(p: Record<string, T>) =>
          Object.fromEntries(
            Object.entries(p).filter(([id]) => !left.includes(id)),
          );
        setProjects(others);
        setLastProjects(others);
        forgetBoards(left);
        forgetWorks(left);
      });
    return () => {
      live = false;
    };
    // oxlint-disable-next-line react-hooks/exhaustive-deps -- each poll of the devices asks once
  }, [devices, serverOnline]);

  const openSearch = (scope: SearchScope | null = null) =>
    setSearch((s) => ({ n: (s?.n ?? 0) + 1, scope }));
  const goSettings = (at: SettingsAt) => {
    lastSettings.current = at;
    setSettings(at);
  };
  // openSettings opens settings where it was left, or at a given place; already open, it stays put.
  const openSettings = (at?: SettingsAt) => {
    if (at) goSettings(at);
    else setSettings((s) => s ?? lastSettings.current ?? firstSettings());
  };

  useEffect(() => {
    if (panelsFor !== null) return;
    const onKey = (e: KeyboardEvent) => {
      const by = pageKey(e);
      if (by && !e.defaultPrevented && signedIn) {
        // Also with nowhere to go: a browser would leave the app.
        e.preventDefault();
        // What lies over the page belongs to it.
        const over = document.querySelector(
          '[aria-modal="true"], [role="menu"]',
        );
        if (!e.isComposing && !over) goThrough(by)?.();
      }
      if (e.metaKey && e.key === 'k' && !e.shiftKey && !e.altKey) {
        e.preventDefault();
        setSearch((s) => (s ? s : { n: 1, scope: null }));
      }
      if (e.metaKey && e.key === 'n') {
        e.preventDefault();
        newTaskHere();
      } else if (
        e.metaKey &&
        e.key === 'b' &&
        !e.shiftKey &&
        !e.altKey &&
        settings === null
      ) {
        e.preventDefault();
        changeSide({ ...side, folded: !side.folded });
      } else if (e.metaKey && e.key === ',') {
        e.preventDefault();
        openSettings();
      } else if (e.key === 'Escape' && !e.defaultPrevented && !typing(e))
        closeSettings();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  // Another window of this app changed them.
  const { onAppearance } = props;
  useEffect(() => {
    const changed = (e: StorageEvent) => {
      setSendKey(loadSendKey(window.localStorage));
      setDiffView(loadDiffView(window.localStorage));
      setDefaultMode(loadDefaultMode(window.localStorage));
      setRecentHours(loadRecentHours(window.localStorage));
      if (e.key !== null && e.key !== APPEARANCE_KEY) return;
      setAppearance(loadAppearance(window.localStorage));
      onAppearance();
    };
    window.addEventListener('storage', changed);
    return () => window.removeEventListener('storage', changed);
  }, [onAppearance]);

  useEffect(() => {
    if (!notice) return;
    // Long ones name a folder that is still there, which takes longer to read.
    const t = setTimeout(() => setNotice(''), 5_000 + notice.length * 60);
    return () => clearTimeout(t);
  }, [notice]);

  // The title on screen only changes when riftd confirms, so a failed rename leaves the old one.
  const rename = async (t: DeviceTask, raw: string) => {
    const c = checkTitle(raw);
    if ('error' in c) {
      setNotice(`没能改名：${c.error}`);
      return;
    }
    const w = talkOf(wholes, t);
    if (w) return renameWork(w, c.title);
    if (c.title === t.title) return;
    looked.changing(t);
    // A boss is called what its settings say.
    const r =
      t.role === 'boss'
        ? await window.rift.updateCategory(t.device, t.category_id ?? '', {
            ways: { name: c.title },
          })
        : await window.rift.setTitle(t.device, t.id, c.title);
    if (!r.ok) setNotice(`没能改名：${r.error}`);
  };

  const renameWork = async (w: HereWork, raw: string) => {
    const c = checkTitle(raw);
    if ('error' in c) return setNotice(`没能改名：${c.error}`);
    if (c.title === w.title) return;
    const r = await window.rift.changeWork(w.device, w.id, {
      version: w.version,
      title: c.title,
    });
    if (r.ok) putWork(w.device, r.data);
    else {
      setNotice(`没能改名：${r.error}`);
      readWorks(w.device);
    }
  };

  const actions = useTaskActions({
    tasks,
    me,
    onNotice: setNotice,
    onDeleted: (t) => setSelected((s) => (s === t.key ? null : s)),
    onRead: (t) => looked.dismiss([t]),
    onEnd: async (t, act) => {
      const thing = thingsBy.get(t.id);
      const why = thing && (await settle(thing, act));
      if (why) setNotice(notEnded(act, why));
    },
  });
  const archiveMany = async (list: DeviceTask[]) => {
    const { failed } = await forEachTask(list, actions.archive);
    if (failed.length)
      setNotice(
        `有 ${failed.length} 个没能归档：${failed[0].task.title}，${failed[0].error}`,
      );
  };

  // Read when a run is over: by then settings may show something else, or be closed.
  const onSessions = useRef(false);
  onSessions.current = settings?.cat === 'sessions';
  const bulk = useBulk((verb, o) => {
    if (verb === 'delete')
      setSelected((s) => (s && o.done.includes(s) ? null : s));
    if (!onSessions.current)
      setNotice(
        o.left.length
          ? `${o.text}还有 ${o.left.length} 个文件夹没有删，“设置 → 任务和对话”里写了是哪些。`
          : o.text,
      );
  });

  const task = selected ? state.tasks[selected] : undefined;
  const sidePage = useSidePage({
    // A window of panels has no list, and must not turn that of the main one.
    key: board || panelsFor !== null ? null : selected,
    open: task,
    bosses,
    told: devices.length > 0 && allTold(order, deviceOnline, state.marked),
    works: { list: wholes, read: worksRead },
  });
  opened.current = sidePage.opened;
  // A folder of a task to be opened beside its conversation, asked for where that is not on screen.
  const [folder, setFolder] = useState<{
    key: string;
    act: 'files' | 'terminal' | 'review';
  }>();
  const folderShown = useCallback(() => setFolder(undefined), []);
  const called = useMemo(() => projectNamer(listed), [listed]);
  const placed = {
    of: (t: DeviceTask): PlaceFacts => {
      const on = devices.find((d) => d.info.device_id === t.device);
      return {
        // As its own device calls it, whatever the others do.
        project: called(t.device, taskDir(t)) ?? projectOf(t, same),
        // By its name, as it stands beside what others are called.
        deviceName: (t.device === '' && info?.name) || deviceName(t.device),
        online: deviceOnline(t.device),
        server: !!on && deviceIcon(on) === 'server',
        me,
      };
    },
    open: (t: DeviceTask, act: 'files' | 'terminal') => {
      select(t.key);
      setFolder({ key: t.key, act });
    },
  };
  // The work whose conversation is on screen; those put away are read once one of them is.
  const whole = talkOf(wholes, task) ?? talkOf(archivedWorks, task);
  const lookingBack =
    !!task?.archived && task.role === 'boss_chat' && !whole && online;
  useEffect(() => {
    if (lookingBack) loadArchived();
  }, [lookingBack, loadArchived]);
  const [archiving, setArchiving] = useState<HereWork | null>(null);
  // The work that is looked at without its conversation, by its key.
  const [peeking, setPeeking] = useState('');
  const peeked =
    wholes.find((w) => w.key === peeking) ??
    archivedWorks.find((w) => w.key === peeking);
  const peek = peeked && <WorkPeek w={peeked} onClose={() => setPeeking('')} />;
  // The conversation the user is to write in at once, and how often that was asked for.
  const [attend, setAttend] = useState({ key: '', n: 0 });
  const forWorks = {
    works: wholes,
    bossOf: (w: HereWork) => bossOfWork(w, categories),
    keeps: (device: string) =>
      device === '' || device === self
        ? info
          ? !!info.keeps_works
          : undefined
        : ((d) => d && !!d.info.keeps_works)(
            devices.find((d) => d.info.device_id === device),
          ),
    open: (w: HereWork, write?: boolean) => {
      const key = w.talkTask?.key;
      if (!key) return setPeeking(w.key);
      otherTasks.open(key);
      if (write) setAttend((a) => ({ key, n: a.n + 1 }));
    },
    review: (t: DeviceTask) => {
      select(t.key);
      setFolder({ key: t.key, act: 'review' });
    },
    end: async (w: HereWork) => {
      const r = await window.rift.endWork(w.device, w.id, w.version);
      if (r.ok) putWork(w.device, r.data);
      // It is not how it was when it was read.
      else readWorks(w.device);
      return r.ok ? null : r.error;
    },
    letOthers: async (t: DeviceTask) => {
      const r = await window.rift.letOthers(t.device, t.id);
      return r.ok ? null : r.error;
    },
    putAway: async (t: DeviceTask) => (await actions.archive(t)) || null,
    archive: setArchiving,
  };
  const cleansOf = task?.role === 'boss' ? (task.category_id ?? '') : '';
  const cleanJobs = useCleanJobs(
    cleansOf,
    cleansOf ? cleaners(ownDevices(devices, ''), categories, cleansOf).ask : [],
  );
  useEffect(() => {
    if (panelsFor !== null && task) document.title = task.title;
  }, [panelsFor, task]);
  const taskOnline = !!task && deviceOnline(task.device);
  const deleted =
    !!selected &&
    !task &&
    !!state.gone[selected] &&
    !actions.deleting.has(selected);
  // A device that is offline cannot answer; its task loads once it is back.
  // The list shows what a task waits for, so those that do need theirs at once.
  const waits = tasks.filter((t) => needsYou(t, me, deviceOnline));
  const waiting = waits.length;
  const histories = useHistories(
    [
      ...(task && taskOnline ? [task] : []),
      ...(panelsFor === null ? waits.filter((t) => t !== task) : []),
      ...tasks.filter(
        (t) => t.key === browsed && t !== task && !waits.includes(t),
      ),
    ],
    (key) => !!state.loaded[key],
  );
  const history = histories(task?.key);
  const away = order.filter((d) => !deviceOnline(d)).map(deviceName);
  // What a "#" in a message to a boss can become (decision 0294). The boss knows this device by its name.
  const offersFor = useCallback(
    (b: Boss) =>
      offersOf({
        same: same.values(),
        deviceName: (d) =>
          d === ''
            ? (devices.find((x) => x.local)?.info.name ??
              info?.name ??
              deviceName(d))
            : deviceName(d),
        online: deviceOnline,
        own: owns,
        boss: b,
        categories,
      }),
    [same, devices, info, deviceName, deviceOnline, owns, categories],
  );
  const follow = (q: Quote, from: number, spot?: Spot): string => {
    if (!task) return '';
    if (q.kind === 'work') {
      const its = tasks.find((t) => t.id === q.task);
      if (!its)
        return `${missing('这个任务', q.task ?? '', look)}。这里是引用时留下的内容。`;
      if (!deviceOnline(its.device))
        return `这个任务在「${deviceName(its.device)}」上，它现在离线。这里是引用时留下的内容。`;
      select(its.key);
      setLeft({ at: its.key, from: task.key, seq: from, spot });
      return '';
    }
    if (q.seq === undefined) return '';
    const there = q.task ? tasks.find((t) => t.id === q.task) : task;
    if (!there)
      return `${missing('原来的对话', q.task ?? '', look)}。这里是引用时留下的内容。`;
    if (!deviceOnline(there.device))
      return `这段对话在「${deviceName(there.device)}」上，它现在离线。这里是引用时留下的内容。`;
    select(there.key, q.seq);
    setLeft({ at: there.key, from: task.key, seq: from, spot });
    return '';
  };
  const place = projectNamer(listed);
  const asked = new Map(
    waits.map((t): [string, Asked] => {
      const [request] = pendingRequests(state.events[t.key] ?? []);
      return [
        t.key,
        {
          request,
          problem: request
            ? ''
            : histories(t.key).error || histories(t.key).earlier.error,
        },
      ];
    }),
  );
  // An approval request on an older page is loaded as well, until the sidebar card can show it.
  useEffect(() => {
    for (const t of waits) {
      if (!state.loaded[t.key] || state.complete[t.key]) continue;
      const evs = state.events[t.key] ?? [];
      if (evs.length === 0 || pendingRequests(evs).length > 0) continue;
      histories(t.key).ensureEarlier(evs[0].seq, false);
    }
  });
  const decide: Decide = async (t, requestId, decision) => {
    const r = await window.rift.respond(t.device, t.id, requestId, {
      decision,
    });
    if (r.ok) return null;
    // A late answer gets back the decision that won, which says more than that there was one.
    const won = r.data as PermissionDecisionResponse | undefined;
    return r.status === 409 && won?.decision ? resolvedText(won) : r.error;
  };

  // The stream brings what became of it.
  const cutActions = useMemo<CutActions>(() => {
    const act =
      (what: 'continueTask' | 'continueLater') => async (t: DeviceTask) => {
        const r = await window.rift[what](t.device, t.id, t.cut_off?.id ?? '');
        return r.ok ? null : r.error;
      };
    return { goOn: act('continueTask'), later: act('continueLater') };
  }, []);

  // goOn has a task that was cut off or failed go on, as the user asked.
  const goOn = async (t: DeviceTask) => {
    if (isCut(t)) return cutActions.goOn(t);
    const r = await window.rift.send(t.device, t.id, {
      text: GO_ON,
      client_msg_id: newId(),
    });
    return r.ok ? null : r.error;
  };

  const talkAside = async (t: DeviceTask) => {
    const r = await window.rift.startBossChat(t.device, t.category_id ?? '');
    if (r.ok) otherTasks.open(taskKey(t.device, r.data.id));
    else setNotice(`没能另开一段：${r.error}`);
  };

  const installing = service.state === 'starting' && !!service.install;
  const tick = useTick(installing, 1_000);
  const starting = boot({
    web: isWeb(),
    service,
    connection: state.connection,
    everConnected: state.everConnected,
    accountKnown: account !== null,
    now: tick,
  });
  const inSettings = settings !== null;
  // The settings take the place of the sidebar, and with it of what opens from there.
  useEffect(() => {
    if (inSettings) setPortsOpen(false);
  }, [inSettings]);
  const ports = usePorts({
    // A window of panels shows only the list, once it is asked for.
    on: online && (panelsFor === null || portsOpen),
    open: portsOpen,
    devices,
  });
  const portTask = (m: PortMap) =>
    m.task_id ? state.tasks[taskKey(m.device_id, m.task_id)] : undefined;
  const portsPanel = portsOpen && !inSettings && (
    <PortsPanel
      maps={ports.maps}
      opened={ports.opened}
      devices={devices}
      // The app's own time is up to a minute old, and minutes are counted here.
      now={new Date()}
      titleOf={(m) => portTask(m)?.title}
      onTask={(m) => {
        const t = portTask(m);
        if (!t) return;
        setPortsOpen(false);
        otherTasks.open(t.key);
      }}
      onDevice={(device) => {
        setPortsOpen(false);
        openSettings({ cat: 'devices', device });
      }}
      onLoad={ports.load}
      onLoadOpened={ports.loadOpened}
      onClose={() => setPortsOpen(false)}
      above={panelsFor === null && !side.folded}
    />
  );
  const onNew = !inSettings && !board && !task && !deleted;
  const prefs = useAgentPrefs(account?.account?.user_id ?? '');
  const reloadPrefs = prefs.reload;
  // Read again on the way back from settings, when the server comes back, and for each new task, which
  // also picks up edits made on another device.
  useEffect(() => {
    if (!inSettings) void reloadPrefs();
  }, [inSettings, online, serverOnline, draft, reloadPrefs]);

  const nav = (more?: ReactNode) => (
    <TopNav onBack={goThrough(-1)} onForward={goThrough(1)}>
      {more}
    </TopNav>
  );
  const sidebar = (
    <Sidebar
      tasks={tasks}
      me={me}
      devices={devices}
      bosses={listedBosses}
      works={worksOn(wholes, only)}
      worksNotes={worksNotes({
        seen: seenWorks,
        works: wholes,
        devices,
        deviceName,
      })}
      archivedWorks={worksOn(archivedWorks, only)}
      onArchived={loadArchived}
      onRenameWork={(w, title) => void renameWork(w, title)}
      onArchiveWork={setArchiving}
      page={sidePage.page}
      onPage={sidePage.turn}
      came={sidePage.came}
      doing={otherTasks.doing}
      order={order}
      deviceName={deviceName}
      deviceOnline={deviceOnline}
      same={same}
      only={only}
      onOnly={setOnlyDevice}
      selected={task && !board ? task.key : null}
      onSelect={select}
      onSelectHere={(key, at) => {
        select(key, at);
        sidePage.opened(key);
      }}
      onRename={(t, title) => void rename(t, title)}
      onAct={actions.act}
      ending={(t) => endingOf(thingsBy.get(t.id), ended)}
      deleting={actions.deleting}
      asked={asked}
      onDecide={decide}
      cutActions={cutActions}
      seen={looked.seen}
      recentHours={recentHours}
      onDismiss={looked.dismiss}
      onArchiveAll={(list) => void archiveMany(list)}
      onNew={newTaskHere}
      onNewIn={newTask}
      onProjectSettings={(device, path) =>
        openSettings({ cat: 'projects', project: { device, path } })
      }
      hidden={hidden}
      onHide={(places) => hide(places, true)}
      muted={muted}
      onMute={mute}
      onSearch={(scope) => openSearch(scope ?? null)}
      boardOpen={board}
      boardWaiting={boardWaiting}
      onBoard={() => {
        // Not where it was left: what is most urgent.
        drafts.set(BOARD_AT, undefined);
        setBoard(true);
        setBoardEnded(0);
        setSettings(null);
      }}
      onOlder={() => {
        drafts.set(BOARD_AT, undefined);
        setBoard(true);
        setBoardEnded((n) => n + 1);
        setSettings(null);
      }}
      ports={{
        count: ports.maps.length,
        shared: ports.opened.reduce((n, o) => n + o.grants.length, 0),
        open: portsOpen,
        toggle: () => setPortsOpen((o) => !o),
      }}
      settingsOpen={false}
      onSettings={() => openSettings()}
      nav={nav(
        <button
          className="nb"
          aria-label="收起左侧栏"
          title="收起左侧栏（⌘B）"
          onClick={() => changeSide({ ...side, folded: true })}
        >
          <Icon name="sidebar" size={16} />
        </button>,
      )}
      now={now}
    />
  );

  // What the page's head starts with while the sidebar is folded away.
  const calls =
    waiting + tasks.filter((t) => asksToGoOn(t, me, deviceOnline)).length;
  const lead =
    side.folded &&
    !inSettings &&
    nav(
      <>
        <button
          className="nb"
          aria-label={[
            '展开左侧栏',
            calls > 0 && `${calls} 个等你处理`,
            unread && `${unread} 条没看过`,
          ]
            .filter(Boolean)
            .join('，')}
          title="展开左侧栏（⌘B）"
          onClick={() => changeSide({ ...side, folded: false })}
        >
          <Icon name="sidebar" size={16} />
          {calls > 0 && <i className="lead-dot" />}
          {unread && <b className="unread">{unread}</b>}
        </button>
        <button
          className="nb"
          aria-label="新建"
          title="新建（⌘N）"
          onClick={newTaskHere}
        >
          <Icon name="plus" size={16} />
        </button>
      </>,
    );

  const bossAsks = useMemo(
    () => (task && bossy(task) ? asksIn(boards, task, self) : noThings),
    [boards, task, self],
  );
  const boss = task && bossy(task) ? bossFor(bosses, task) : undefined;
  // What a message to it can be about: all it gave away, or in the conversation of a work what is done in that.
  const aboutAll = useMemo(() => {
    const b = boss && withWholes.find((x) => x.key === boss.key);
    if (!b) return undefined;
    const of = whole ? within(b, inWorks([whole]), deviceOnline) : b;
    return { boss: of, work: bossWork(of, boards, deviceOnline, ended) };
  }, [boss, withWholes, whole, boards, deviceOnline, ended]);
  const offers = useMemo(() => boss && offersFor(boss), [boss, offersFor]);
  const toLimit = (boss: string) => openSettings({ cat: 'bosses', boss });
  openCleaned.current = () => {
    if (!task?.category_id) return;
    setCleanedShown(true);
    setCleaning(task.category_id);
  };
  const taskView = task && (
    <LimitPage.Provider value={toLimit}>
      <TaskView
        task={task}
        deviceName={deviceName(task.device)}
        agentHost={taskAgentHost(task, info, devices)}
        events={state.events[task.key] ?? []}
        history={history}
        complete={!!state.complete[task.key]}
        carried={state.carried[task.key]}
        connected={online}
        deviceOnline={taskOnline}
        everConnected={state.everConnected}
        me={me}
        onRename={(title) => void rename(task, title)}
        onAct={(action) => actions.act(task, action)}
        onForked={(t) => select(taskKey(task.device, t.id))}
        focus={focus}
        asked={toAsk}
        read={read}
        places={places}
        seenUntil={seenUntil(task, me, looked.seen)}
        lead={lead}
        leftWidth={leftWidth}
        panelsOnly={panelsFor !== null}
        poppedOut={panelsFor === null && popped.includes(task.key)}
        hosts={agentHosts(task.device, info, devices)}
        prefs={prefsList(prefs.state)}
        onManageAgent={(agent) =>
          openSettings({ cat: 'agents', agent, host: task.device })
        }
        onLogin={(agent) =>
          openSettings({
            cat: 'providers',
            setup: { device: task.device, agent, need: 'login' },
          })
        }
        boss={boss}
        bossSide={
          boss &&
          aboutAll && {
            boss,
            work: works.get(boss.key)!,
            all: aboutAll!,
            me,
            now,
            unseen: (t) => isUnseen(t, me, looked.seen),
            unread: (t) => unreadOf(t, looked.seen),
            asks: (t) => asked.get(t.key)?.request,
            onAct: actions.act,
            settle,
            ended,
            goOn,
            away,
          }
        }
        offers={boss && offers}
        whole={whole}
        attend={attend.key === task.key ? attend.n : 0}
        onArchiveWork={() => whole && setArchiving(whole)}
        about={about?.key === task.key ? about : undefined}
        folder={folder?.key === task.key ? folder.act : undefined}
        onFolder={folderShown}
        chatWidth={chatPixels(appearance.width)}
        bosses={categories[task.device]}
        nameOfDevice={(id) =>
          devices.find((d) => d.info.device_id === id)?.info.name ??
          '一台已经不在的设备'
        }
        asks={bossAsks}
        boardOn={{ name: deviceName, online: deviceOnline }}
        onTodo={putTodo}
        onBossSettings={(boss) =>
          openSettings(boss ? { cat: 'bosses', boss } : { cat: 'bosses' })
        }
        onClean={
          task.role === 'boss' &&
          Object.values(categories).some((l) => l?.some((c) => c.clean))
            ? () => {
                setCleanedShown(false);
                setCleaning(task.category_id ?? '');
              }
            : undefined
        }
        cleaning={cleanJobs.going ? jobAt(cleanJobs.batch) : undefined}
        onTalkAside={() => void talkAside(task)}
        chats={{
          tasks,
          me,
          bosses,
          online: deviceOnline,
          deviceName,
          place: (t) => taskPlace(t, deviceName, place),
          events: (key) => state.events[key] ?? [],
          complete: (key) => !!state.complete[key],
          history: histories,
          look: setBrowsed,
        }}
        onQuoted={follow}
        onStopLooking={() => {
          lookAt();
          setLeft(undefined);
        }}
        back={
          left?.at === task.key
            ? {
                label:
                  left.from === left.at
                    ? '回到刚才的位置'
                    : `回到${tasks.find((t) => t.key === left.from)?.title ?? '刚才'}的对话`,
                go: () => select(left.from, left.seq, left.spot),
              }
            : undefined
        }
        onLegacyMemory={() =>
          openSettings({ cat: 'memory', on: task.device, legacy: true })
        }
        onNewTask={(pick, prompt) => {
          setDraft({
            device: task.device,
            workdir: task.chat ? CHAT : task.workdir,
            pick,
            prompt,
          });
          select(null);
        }}
      />
    </LimitPage.Provider>
  );

  if (starting) return <BootPage boot={starting} onRetry={retry} />;

  // Also while the connection is down: the app behind these pages is of no use, and what was typed would be lost.
  if (account && !account.logged_in && !locally)
    return (
      <LoginPage
        onDone={(switched) => accountChanged(switched)}
        onLocal={isWeb() ? undefined : () => useLocally('on')}
      />
    );
  if (account?.account?.must_change_password)
    return <MustChangePassword onDone={() => accountChanged(false)} />;

  if (panelsFor !== null)
    return (
      <DiffViews.Provider value={diffViews}>
        <SendKeys.Provider value={sendKey}>
          <TaskFacts
            others={otherTasks}
            unchecked={unchecked}
            showPorts={showPorts}
            places={placed}
          >
            <Works.Provider value={forWorks}>
              <div className={`win panelwin${isWeb() ? '' : ' lights'}`}>
                {taskView ?? (
                  <main className="main">
                    <div className="drag" />
                    <div className="task-gone">
                      <p>{deleted ? '这个任务已经删除' : '正在加载…'}</p>
                    </div>
                  </main>
                )}
                {actions.dialog}
                {peek}
                {portsPanel}
                {notice && (
                  <div className="toast" role="alert">
                    {notice}
                  </div>
                )}
              </div>
            </Works.Provider>
          </TaskFacts>
        </SendKeys.Provider>
      </DiffViews.Provider>
    );

  return (
    <DiffViews.Provider value={diffViews}>
      <SendKeys.Provider value={sendKey}>
        <TaskFacts
          others={otherTasks}
          unchecked={unchecked}
          showPorts={showPorts}
          places={placed}
        >
          <Works.Provider value={forWorks}>
            <div
              className={`win${inSettings ? ' set' : side.folded ? ' folded' : ''}${isWeb() ? '' : ' lights'}`}
              style={
                inSettings
                  ? undefined
                  : ({ '--side': `${leftWidth}px` } as React.CSSProperties)
              }
            >
              <ServerBanner
                banner={banner(
                  account,
                  now,
                  devices.some((d) => d.path === 'server_relay'),
                )}
              />
              {inSettings && settings && account ? (
                <SettingsView
                  at={settings}
                  onGo={goSettings}
                  onClose={closeSettings}
                  nav={nav()}
                  waiting={waiting}
                  hidden={hidden}
                  onUnhide={(p) => hide(wholeProject(same, p), false)}
                  notify={notifyOn}
                  onNotify={(on) =>
                    setNotifyOn(saveEnabled(window.localStorage, on))
                  }
                  dock={dockOn}
                  onDock={(on) => setDockOn(saveDock(window.localStorage, on))}
                  sendKey={sendKey}
                  onSendKey={(k) => {
                    setSendKey(k);
                    saveSendKey(window.localStorage, k);
                  }}
                  defaultMode={defaultMode}
                  onDefaultMode={(m) => {
                    setDefaultMode(m);
                    saveDefaultMode(window.localStorage, m);
                  }}
                  recentHours={recentHours}
                  onRecentHours={(h) =>
                    setRecentHours(saveRecentHours(window.localStorage, h))
                  }
                  appearance={appearance}
                  onAppearance={(a) => {
                    setAppearance(a);
                    saveAppearance(window.localStorage, a);
                    props.onAppearance();
                  }}
                  info={info}
                  online={online}
                  service={service}
                  devices={devices}
                  now={now}
                  account={account}
                  onAccountChanged={() => window.location.reload()}
                  onLogin={() => useLocally('login')}
                  projects={projects}
                  categories={categories}
                  tasks={state.tasks}
                  onCategories={putCategories}
                  onOpenTask={select}
                  listed={listed}
                  order={order}
                  self={self}
                  deviceName={deviceName}
                  onProjects={loadProjects}
                  sessions={{
                    tasks,
                    me,
                    now,
                    order,
                    deviceName,
                    deviceOnline,
                    owns,
                    same,
                    bulk,
                    events: state.events,
                    loaded: state.loaded,
                    complete: state.complete,
                    onOpenTask: select,
                  }}
                />
              ) : (
                <>
                  {sidebar}
                  <SidebarHandle state={side} onChange={changeSide} />
                  {portsPanel}
                </>
              )}
              {board && !inSettings && (
                <BoardPage
                  key={boardEnded}
                  ended={boardEnded > 0}
                  boards={boards}
                  works={wholes}
                  justEnded={ended}
                  online={deviceOnline}
                  self={!isWeb()}
                  computers={machines.length}
                  allAway={isWeb() && noneThere(machines)}
                  categories={categories}
                  devices={Object.keys(boards).filter(deviceOnline)}
                  deviceName={deviceName}
                  notes={(of, failed = boardsFailed) =>
                    boardNotes({
                      devices,
                      boards: of,
                      failed,
                      unlisted: cutOffServer,
                    })
                  }
                  projects={listed}
                  moved={state.boards}
                  onTodo={putTodo}
                  now={now}
                  lead={lead}
                  onOpenTask={(device, id) =>
                    select(
                      taskOf(state.tasks, device, id)?.key ??
                        taskKey(device, id),
                      'asked',
                    )
                  }
                  onSetup={setupThing}
                  onCategories={putCategories}
                  onSettings={() => openSettings({ cat: 'bosses' })}
                />
              )}
              {!inSettings && !board && taskView}
              {deleted && !inSettings && !board && (
                <main className="main">
                  {lead && <div className="head">{lead}</div>}
                  <div className="task-gone">
                    <Icon name="trash" size={20} />
                    <p>这个任务已经删除</p>
                    <button className="btn secondary" onClick={newTaskHere}>
                      新建任务
                    </button>
                  </div>
                </main>
              )}
              {/* Kept mounted behind the other pages for as long as something is written on it. */}
              {(drafted || (!task && !deleted)) && (
                <div style={{ display: onNew ? 'contents' : 'none' }}>
                  <NewTask
                    key={added}
                    initial={draft}
                    info={info}
                    devices={devices}
                    online={online}
                    shown={onNew}
                    onDraft={setDrafted}
                    lead={lead}
                    defaultMode={defaultMode}
                    projects={projects}
                    tasks={tasks}
                    bosses={bosses}
                    offersFor={offersFor}
                    away={away}
                    onBoss={(b) => {
                      setDrafted(false);
                      select(b.key);
                    }}
                    deviceName={deviceName}
                    onProjects={loadProjects}
                    onCreated={(t, device) => {
                      setDraft({});
                      // Sent: the page goes as the conversation comes, not a moment later.
                      setDrafted(false);
                      void loadProjects(device);
                      select(taskKey(device, t.id));
                    }}
                    onManageProjects={() => openSettings({ cat: 'projects' })}
                    prefs={prefsList(prefs.state)}
                    onManageAgent={(agent) =>
                      openSettings({ cat: 'agents', agent })
                    }
                  />
                </div>
              )}
              {cleaning && (
                <Cleanup
                  id={cleaning}
                  name={
                    bosses.find((b) => b.task.category_id === cleaning)?.name ??
                    '总管'
                  }
                  own={ownDevices(devices, '')}
                  categories={categories}
                  now={now}
                  result={cleanedShown}
                  onOpenTask={(device, id) => {
                    setCleaning('');
                    select(taskKey(device, id));
                  }}
                  onClose={() => {
                    setCleaning('');
                    void cleanJobs.read();
                  }}
                />
              )}
              {search && (
                <SearchDialog
                  key={search.n}
                  scope={search.scope}
                  devices={order.map((id) => ({
                    id,
                    online: deviceOnline(id),
                  }))}
                  deviceName={deviceName}
                  projectName={projectNamer(listed)}
                  note={cutOffServer ? `${UNLISTED}任务` : undefined}
                  onClose={() => setSearch(null)}
                  onOpen={(key, seq) => {
                    setSearch(null);
                    select(key, seq || undefined);
                  }}
                />
              )}
              {actions.dialog}
              {peek}
              {archiving && (
                <ArchiveWork
                  w={wholes.find((w) => w.key === archiving.key) ?? archiving}
                  onDone={(r) => {
                    putWork(archiving.device, r.work);
                    setArchiving(null);
                    if (archivedWorks.length || whole) loadArchived();
                  }}
                  onClose={() => setArchiving(null)}
                />
              )}
              {kept && (
                <KeptDialog
                  kept={kept}
                  onDone={(done) => {
                    setKept(null);
                    if (!done) return;
                    setAdded((n) => n + 1);
                    void reloadPrefs();
                  }}
                />
              )}
              {notice && (
                <div className="toast" role="alert">
                  {notice}
                </div>
              )}
            </div>
          </Works.Provider>
        </TaskFacts>
      </SendKeys.Provider>
    </DiffViews.Provider>
  );
}
