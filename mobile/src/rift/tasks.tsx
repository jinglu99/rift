import {
  type Deleted,
  deleteReply,
  leftBehind,
  tooOld,
} from '@shared/deletion';
import { deviceOrder } from '@shared/devices';
import {
  type Boards,
  kindOf,
  placeOf,
  taskPlaces,
  type Thing,
} from '@shared/board';
import type { Ended } from '@shared/ended';
import type { DeviceCategories } from '@shared/bosses';
import type { HistoryStatus } from '@shared/history';
import { unlisted } from '@shared/lastseen';
import type { ListedProject } from '@shared/projects';
import { type DeleteOptions, type Route, routes } from '@shared/routes';
import {
  placeKey,
  placesOf,
  type SameProject,
  sameProjects,
  unlistedDirs,
} from '@shared/sameproject';
import { seenTeller } from '@shared/seen';
import { asSidePage, type SidePage } from '@shared/sidepages';
import {
  asRecentHours,
  asView,
  type ListView,
  needsYou,
} from '@shared/sessionlist';
import {
  type DeviceTask,
  pendingRequests,
  resolvedText,
  taskKey,
  type State,
} from '@shared/state';
import type {
  Category,
  Device,
  PermissionDecisionRequest,
  PermissionDecisionResponse,
  SendMode,
  WorktreeStatus,
  Todo,
} from '@shared/types';
import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
} from 'react';

import { type QueueOp, RiftError, type StepAction } from './client';
import { useRiftClient } from './context';
import { useAccount, useUser } from './session';
import { asKeys, useStored } from './stored';
import { useBoards } from './use-boards';
import { useCategories } from './use-categories';
import { useDevices } from './use-devices';
import { useLastSeen } from './use-last-seen';
import { type ProjectMarks, useMarks } from './use-marks';
import { useProjects } from './use-projects';
import { useResumeGrace } from './use-resume-grace';
import { type SeenStore, useSeen } from './use-seen';
import { useTasks } from './use-tasks';
import { useWorks, type Works } from './use-works';

// Each action resolves with an error message to show, or null when it was accepted.
type Done = Promise<string | null>;

export type TaskStore = {
  devices: Device[] | null;
  devicesError: string | null;
  state: State;
  // Devices whose event stream is reconnecting; their tasks may be behind.
  syncing: string[];
  // The user's own id, '' until known.
  me: string;
  // The devices tasks can be on, in the order to show them; those that are offline are among them.
  order: string[];
  deviceName(device: string): string;
  deviceOnline(device: string): boolean;
  // Projects per device, as it listed them or as last seen; missing when neither is known.
  projects: Record<string, ListedProject[] | undefined>;
  // Which folders on which devices are one project, by placeKey.
  same: Map<string, SameProject>;
  // Of which places the user wants to hear nothing, by placeKey, and what each goes by on all devices.
  muted: ReadonlySet<string>;
  markKeys: ReadonlyMap<string, string>;
  mute: ProjectMarks['mute'];
  reloadProjects(device: string): void;
  // What the business on each of the user's own devices is sorted into, once it has told.
  categories: DeviceCategories;
  putCategories(device: string, list: Category[]): void;
  // What there is to do, by device.
  boards: Boards;
  // Why the last reading of a device's board came to nothing.
  boardsFailed: Record<string, string>;
  // Takes in what a device answered to a change of a thing that was so.
  putTodo(device: string, t: Todo, was?: Thing): void;
  // What the user ended unchecked since the app began (decision 0273).
  ended: Ended;
  // Several tasks in several projects that are one thing to the user (decision 0296).
  works: Works;
  // How the task list is grouped and sorted, and which of its groups are folded, by key. A boss is there while it is
  // open, by openedBoss (decision 0237).
  view: ListView;
  setView(view: ListView): void;
  folded: string[];
  toggleFolded(key: string): void;
  // Which page of the list shows where there are bosses (decision 0293).
  sidePage: SidePage;
  turnPage(page: SidePage): void;
  // Puts all of keys there, or takes them away.
  keepFolded(keys: string[], there: boolean): void;
  // How many hours a task stays among the recent ones.
  recentHours: number;
  setRecentHours(hours: number): void;
  // Loading of an opened task's history (decision 0095): openHistory starts it once if needed.
  history(device: string, taskId: string): HistoryStatus;
  openHistory(device: string, taskId: string): void;
  retryHistory(device: string, taskId: string): void;
  // The older page above the loaded window, loaded as the reader scrolls up.
  earlierHistory(device: string, taskId: string): HistoryStatus;
  openEarlier(device: string, taskId: string, before: number): void;
  retryEarlierHistory(device: string, taskId: string): void;
  decide(
    device: string,
    taskId: string,
    requestId: string,
    req: PermissionDecisionRequest,
  ): Done;
  send(
    device: string,
    taskId: string,
    text: string,
    mode?: SendMode,
    attachments?: string[],
  ): Done;
  interrupt(device: string, taskId: string): Done;
  rename(device: string, taskId: string, title: string): Done;
  setPinned(device: string, taskId: string, pinned: boolean): Done;
  // What the user has looked at on this phone (decision 0149).
  seen: SeenStore['seen'];
  see: SeenStore['see'];
  dismiss: SeenStore['dismiss'];
  archive(device: string, taskId: string, deleteWorktree?: boolean): Done;
  unarchive(device: string, taskId: string): Done;
  // left names a folder that is still there although it should have gone too.
  remove(
    task: DeviceTask,
    opt?: DeleteOptions,
  ): Promise<Deleted & { left?: string }>;
  // Fails with why the device does not say, as to anybody but its owner.
  worktreeStatus(device: string, taskId: string): Promise<WorktreeStatus>;
  stepAction(
    device: string,
    taskId: string,
    toolUseId: string,
    action: StepAction,
  ): Done;
  queued(device: string, taskId: string, qid: string, op: QueueOp): Done;
  resumeQueue(device: string, taskId: string): Done;
  // Any other change, as every client words it.
  act(route: Route): Done;
};

// Only has to tell retries of one message apart from other messages, so it need not be secret.
function msgId(): string {
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

async function attempt(fn: () => Promise<unknown>): Done {
  try {
    await fn();
    return null;
  } catch (e) {
    // A late answer gets back the decision that won, which says more than "already handled".
    if (
      e instanceof RiftError &&
      e.status === 409 &&
      (e.body as PermissionDecisionResponse)?.decision
    ) {
      return resolvedText(e.body as PermissionDecisionResponse);
    }
    return e instanceof Error ? e.message : String(e);
  }
}

const noClient = '还没有连上 Rift';
const idle: HistoryStatus = { loading: false, error: '' };

const TasksContext = createContext<TaskStore | null>(null);

// One device list and one event stream per device, shared by the task list and task detail screens.
export function TasksProvider({ children }: { children: ReactNode }) {
  const client = useRiftClient();
  const { devices: polled, error } = useDevices(client);
  const devices = useResumeGrace(polled);
  const { state, dispatch, syncing, loader, histories, earlierHistories } =
    useTasks(client, devices);
  const {
    projects: own,
    reload: reloadProjects,
    forget,
  } = useProjects(client, devices);
  const { categories, putCategories } = useCategories(
    client,
    devices,
    state.tasks,
  );
  const user = useUser();
  const {
    boards,
    failed: boardsFailed,
    ended,
    putTodo,
    names: boardNames,
    forgetBoards,
  } = useBoards({
    client,
    devices,
    heard: polled,
    moved: state.boards,
    user,
    kind: (t) => kindOf(t, categories),
  });
  const works = useWorks({
    client,
    devices,
    moved: state.works,
    user,
    boards,
    tasks: state.tasks,
  });
  const account = useAccount();
  const me = account?.account?.user_id ?? '';
  const { seen, see, dismiss, changing } = useSeen(user);
  const { forget: forgetWorks } = works;
  const forgetAll = useCallback(
    (left: string[]) => {
      forget(left);
      forgetBoards(left);
      forgetWorks(left);
    },
    [forget, forgetBoards, forgetWorks],
  );
  const { names, listed } = useLastSeen({
    user,
    client,
    serverOnline: !!account?.server_online,
    devices,
    tasks: state.tasks,
    projects: own,
    deviceName: (id) => deviceName(id),
    called: (id) => taskPlaces(boards).get(id)?.title,
    unchecked: (id) => {
      const thing = taskPlaces(boards).get(id);
      return thing && placeOf(thing) === 'finished';
    },
    dispatch,
    boards,
    works: works.seen,
    forget: forgetAll,
  });
  const deviceName = useCallback(
    (id: string) =>
      devices?.find((d) => d.info.device_id === id)?.info.name ??
      names[id] ??
      (boardNames[id] || id),
    [devices, names, boardNames],
  );
  const deviceOnline = useCallback(
    (id: string) => !!devices?.some((d) => d.info.device_id === id && d.online),
    [devices],
  );
  const { projects, muted, markKeys, mute } = useMarks({
    client,
    devices,
    tasks: state.tasks,
    listed,
    marked: state.marked,
    online: deviceOnline,
    reload: reloadProjects,
  });
  const tellSeen = useMemo(
    () =>
      client &&
      seenTeller((t, req) =>
        client.setSeen(t.device, t.id, req).then(
          () => true,
          (e: unknown) =>
            e instanceof RiftError && e.status > 0 && e.status < 500,
        ),
      ),
    [client],
  );
  useEffect(() => {
    if (seen) tellSeen?.(Object.values(state.tasks), me, seen, deviceOnline);
  }, [tellSeen, state.tasks, me, seen, deviceOnline]);
  const order = useMemo(() => {
    const known = devices ?? [];
    return deviceOrder(known, unlisted(state.tasks, projects, known), true);
  }, [devices, state.tasks, projects]);
  const same = useMemo(
    () =>
      sameProjects(
        placesOf(Object.values(state.tasks), projects),
        order,
        // The phone itself has no projects to be put with.
        '',
      ),
    [state.tasks, projects, order],
  );
  // Work in a folder its device did not list may be in a project made since; each folder is asked about once.
  const askedAbout = useRef(new Set<string>());
  useEffect(() => {
    for (const [device, dirs] of unlistedDirs(
      Object.values(state.tasks),
      own,
    )) {
      const fresh = dirs
        .map((d) => placeKey(device, d))
        .filter((k) => !askedAbout.current.has(k));
      for (const k of fresh) askedAbout.current.add(k);
      if (fresh.length) reloadProjects(device);
    }
  }, [state.tasks, own, reloadProjects]);
  const [view, changeView] = useStored('rift.tasklist.view', asView);
  const [folded, changeFolded] = useStored('rift.tasklist.folded', asKeys);
  const [sidePage, changePage] = useStored('rift.tasklist.page', asSidePage);
  const [recentHours, changeRecentHours] = useStored(
    'rift.tasklist.recent_hours',
    asRecentHours,
  );

  // A request waiting for you shows in the list, so such tasks need their history at once.
  useEffect(() => {
    for (const t of Object.values(state.tasks))
      if (needsYou(t, me, deviceOnline))
        loader.ensure(
          { key: t.key, device: t.device, id: t.id },
          !!state.loaded[t.key],
        );
  }, [loader, state.tasks, state.loaded, me, deviceOnline]);

  // An approval request on an older page is loaded as well, until the card can be shown.
  useEffect(() => {
    for (const t of Object.values(state.tasks)) {
      if (!needsYou(t, me, deviceOnline)) continue;
      if (!state.loaded[t.key] || state.complete[t.key]) continue;
      const evs = state.events[t.key] ?? [];
      if (evs.length === 0 || pendingRequests(evs).length > 0) continue;
      loader.ensureEarlier(
        { key: t.key, device: t.device, id: t.id },
        evs[0].seq,
        false,
      );
    }
  }, [
    loader,
    state.tasks,
    state.events,
    state.loaded,
    state.complete,
    me,
    deviceOnline,
  ]);
  const with_ = useCallback(
    (fn: (c: NonNullable<typeof client>) => Promise<unknown>): Done =>
      client ? attempt(() => fn(client)) : Promise.resolve(noClient),
    [client],
  );
  const store = useMemo(
    (): TaskStore => ({
      devices,
      devicesError: error,
      state,
      syncing,
      me,
      order,
      deviceName,
      deviceOnline,
      projects,
      same,
      muted,
      markKeys,
      mute,
      reloadProjects,
      categories,
      putCategories,
      boards,
      boardsFailed,
      ended,
      works,
      putTodo,
      view,
      setView: (v) => changeView(() => v),
      folded,
      toggleFolded: (key) =>
        changeFolded((keys) =>
          keys.includes(key) ? keys.filter((k) => k !== key) : [...keys, key],
        ),
      sidePage,
      turnPage: (page) => changePage(() => page),
      keepFolded: (of, there) =>
        changeFolded((keys) => [
          ...keys.filter((k) => !of.includes(k)),
          ...(there ? of : []),
        ]),
      recentHours,
      setRecentHours: (hours) => changeRecentHours(() => hours),
      history: (device, taskId) => histories[taskKey(device, taskId)] ?? idle,
      openHistory: (device, taskId) => {
        const key = taskKey(device, taskId);
        loader.ensure({ key, device, id: taskId }, !!state.loaded[key]);
      },
      retryHistory: (device, taskId) =>
        loader.retry({ key: taskKey(device, taskId), device, id: taskId }),
      earlierHistory: (device, taskId) =>
        earlierHistories[taskKey(device, taskId)] ?? idle,
      openEarlier: (device, taskId, before) => {
        const key = taskKey(device, taskId);
        loader.ensureEarlier(
          { key, device, id: taskId },
          before,
          !!state.complete[key],
        );
      },
      retryEarlierHistory: (device, taskId) =>
        loader.retryEarlier({
          key: taskKey(device, taskId),
          device,
          id: taskId,
        }),
      decide: (device, taskId, requestId, req) =>
        with_((c) => c.respond(device, taskId, requestId, req)),
      send: (device, taskId, text, mode, attachments) =>
        with_((c) =>
          c.send(device, taskId, {
            text,
            client_msg_id: msgId(),
            ...(mode ? { mode } : {}),
            ...(attachments?.length ? { attachment_ids: attachments } : {}),
          }),
        ),
      interrupt: (device, taskId) => with_((c) => c.interrupt(device, taskId)),
      rename: (device, taskId, title) => {
        const t = state.tasks[taskKey(device, taskId)];
        if (t) changing(t);
        // A boss is called what its settings say.
        if (t?.role === 'boss')
          return with_((c) =>
            c.run(
              routes.updateCategory(device, t.category_id, {
                ways: { name: title },
              }),
            ),
          );
        return with_((c) => c.setTitle(device, taskId, title));
      },
      seen,
      see,
      dismiss,
      setPinned: (device, taskId, pinned) =>
        with_((c) =>
          c.setPinned(device, taskId, pinned).catch((e: unknown) => {
            // An older riftd has no such route, and says so in plain text.
            if (e instanceof RiftError && e.status === 404 && !e.body)
              throw new Error(tooOld);
            throw e;
          }),
        ),
      archive: (device, taskId, deleteWorktree) =>
        with_((c) => c.archive(device, taskId, deleteWorktree)),
      unarchive: (device, taskId) => with_((c) => c.unarchive(device, taskId)),
      remove: async (t, opt) => {
        if (!client) return { error: noClient };
        try {
          const r = await client.deleteTask(t.device, t.id, opt);
          return { done: true, left: leftBehind(t, r) };
        } catch (e) {
          return e instanceof RiftError
            ? deleteReply({
                ok: false,
                status: e.status,
                error: e.message,
                data: e.body,
              })
            : { error: String(e) };
        }
      },
      worktreeStatus: (device, taskId) =>
        client
          ? client.worktreeStatus(device, taskId)
          : Promise.reject(new Error(noClient)),
      stepAction: (device, taskId, toolUseId, action) =>
        with_((c) => c.stepAction(device, taskId, toolUseId, action)),
      queued: (device, taskId, qid, op) =>
        with_((c) => c.queued(device, taskId, qid, op)),
      resumeQueue: (device, taskId) =>
        with_((c) => c.resumeQueue(device, taskId)),
      act: (route) => with_((c) => c.run(route)),
    }),
    [
      devices,
      error,
      state,
      syncing,
      me,
      order,
      deviceName,
      deviceOnline,
      projects,
      same,
      muted,
      markKeys,
      mute,
      reloadProjects,
      categories,
      putCategories,
      boards,
      boardsFailed,
      ended,
      works,
      putTodo,
      view,
      changeView,
      folded,
      changeFolded,
      sidePage,
      changePage,
      recentHours,
      changeRecentHours,
      client,
      with_,
      loader,
      histories,
      earlierHistories,
      seen,
      see,
      dismiss,
      changing,
    ],
  );
  return (
    <TasksContext.Provider value={store}>{children}</TasksContext.Provider>
  );
}

export function useTaskStore(): TaskStore {
  const s = useContext(TasksContext);
  if (!s) throw new Error('useTaskStore needs a TasksProvider');
  return s;
}
