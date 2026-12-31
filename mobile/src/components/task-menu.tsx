import { changeFor, doingNow, taskPlaces } from '@shared/board';
import { chatArchivePrompt, chatFolderUsers } from '@shared/chat';
import { deletePrompt, runningPrompt } from '@shared/deletion';
import { bossy, byBoss } from '@shared/bosses';
import type { DeviceTask } from '@shared/state';
import { knownGit, placeLine, placeTitle } from '@shared/workplace';
import { unreadOf } from '@shared/seen';
import { routes } from '@shared/routes';
import { endingOf, type TaskAction, taskChoices } from '@shared/taskmenu';
import type { Todo, WorktreeStatus } from '@shared/types';
import {
  canDeleteWorktree,
  deleteOptions,
  worktreeArchiveNote,
} from '@shared/newworktree';
import {
  createContext,
  type Dispatch,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useReducer,
  useRef,
  useState,
} from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import type { IconName } from '@/components/icon';
import { PlaceSheet, usePlaceOf } from '@/components/place';
import { RenameTask } from '@/components/rename-task';
import { Sheet, SheetError, SheetItem, SheetSwitch } from '@/components/sheet';
import { useSettled } from '@/components/use-settled';
import { useTaskStore } from '@/rift/tasks';
import { useAsk } from '@/rift/use-ask';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// One thing on screen about a task: its menu, a question before something is lost, or what came of it.
type Ask = {
  id: number;
  task: DeviceTask;
  at: 'menu' | 'where' | 'rename' | 'archive' | 'delete' | 'running' | 'note';
  busy?: boolean;
  // Why what was asked for did not work.
  error?: string;
  note?: string;
  // Its worktree, once the device has told, and whether it goes too.
  worktree?: WorktreeStatus;
  also?: boolean;
};

type Move =
  | { type: 'show'; ask: Ask }
  | { type: 'close'; id: number }
  // What failed goes on the sheet it was asked for on, or on one of its own when the user has closed that.
  | { type: 'failed'; ask: Ask; what: string; error: string };

// The first is on screen. One that comes up later waits: it must not get under a tap meant for another.
function line(q: Ask[], m: Move): Ask[] {
  if (m.type === 'close') return q.filter((a) => a.id !== m.id);
  const open = q.some((a) => a.id === m.ask.id);
  const ask: Ask =
    m.type === 'show'
      ? m.ask
      : open
        ? { ...m.ask, error: m.error }
        : {
            ...m.ask,
            at: 'note',
            note: `没能${m.what}「${nameOf(m.ask.task)}」：${m.error}`,
          };
  return open ? q.map((a) => (a.id === ask.id ? ask : a)) : [...q, ask];
}

export const nameOf = (t: DeviceTask) => t.title || '未命名任务';

const verbs: Record<TaskAction, string> = {
  end: '结束',
  unend: '撤回',
  read: '标为看过',
  pin: '置顶',
  unpin: '取消置顶',
  rename: '重命名',
  archive: '归档',
  unarchive: '取消归档',
  delete: '删除',
};

const icons: Record<TaskAction, IconName> = {
  end: 'check',
  unend: 'rewind',
  read: 'check',
  pin: 'pin',
  unpin: 'pin-off',
  rename: 'pen',
  archive: 'archive',
  unarchive: 'archive',
  delete: 'trash',
};

// What needs an answer before it is done; the rest is done at once.
const asksFirst = (
  task: DeviceTask,
  act: TaskAction,
): act is 'rename' | 'archive' | 'delete' =>
  act === 'rename' ||
  act === 'delete' ||
  (act === 'archive' && (!!task.chat || !!task.worktree_of));

const doNow = (
  store: ReturnType<typeof useTaskStore>,
  task: DeviceTask,
  act: TaskAction,
) => {
  const { device, id } = task;
  if (act === 'read') {
    store.dismiss([task]);
    return Promise.resolve(null);
  }
  return act === 'archive'
    ? store.archive(device, id, false)
    : act === 'unarchive'
      ? store.unarchive(device, id)
      : store.setPinned(device, id, act === 'pin');
};

const MenuContext = createContext<{
  ask(task: DeviceTask, at: Ask['at']): Ask;
  move: Dispatch<Move>;
}>({ ask: (task, at) => ({ id: 0, task, at }), move: () => {} });

// useTaskMenu opens what a long press on a task offers, which asks first where something is lost.
export function useTaskMenu() {
  const { ask, move } = useContext(MenuContext);
  return useCallback(
    (task: DeviceTask) => move({ type: 'show', ask: ask(task, 'menu') }),
    [ask, move],
  );
}

// useTaskAction does one thing of that menu for a sheet that has closed: what it asks or why it failed comes up alone.
export function useTaskAction() {
  const { ask, move } = useContext(MenuContext);
  const store = useTaskStore();
  return async (task: DeviceTask, act: TaskAction) => {
    if (asksFirst(task, act)) {
      move({ type: 'show', ask: ask(task, act) });
      return;
    }
    const error = await doNow(store, task, act);
    if (error)
      move({ type: 'failed', ask: ask(task, 'menu'), what: verbs[act], error });
  };
}

// TaskMenuProvider shows one at a time for the whole app: what comes of a task of the page below must not cover a
// question asked on this one.
export function TaskMenuProvider({ children }: { children: ReactNode }) {
  const [asks, move] = useReducer(line, []);
  const last = useRef(0);
  const menu = useMemo(
    () => ({
      ask: (task: DeviceTask, at: Ask['at']): Ask => ({
        id: ++last.current,
        task,
        at,
      }),
      move,
    }),
    [],
  );
  return (
    <MenuContext.Provider value={menu}>
      {children}
      {asks.length > 0 && <TaskSheet ask={asks[0]} move={move} />}
    </MenuContext.Provider>
  );
}

// TaskActions lists what can be done with a task now, and why not.
export function TaskActions(props: {
  task: DeviceTask;
  busy?: boolean;
  // Whether what it did on the board can be ended, or that be taken back.
  ending?: 'end' | 'unend';
  onPick(act: TaskAction): void;
}) {
  const { task } = props;
  const store = useTaskStore();
  const online = store.deviceOnline(task.device);
  const unread = unreadOf(task, store.seen);
  return taskChoices(task, store.me, online, unread, props.ending).map(
    ({ act, label, off, note }) => (
      <SheetItem
        key={act}
        label={label}
        icon={icons[act]}
        note={
          act === 'delete' && !task.chat
            ? '删了不能恢复，项目里的文件不动'
            : note
        }
        why={online ? off : undefined}
        disabled={props.busy || off !== undefined}
        danger={act === 'delete'}
        onPress={() => props.onPick(act)}
      />
    ),
  );
}

// TaskOffline says that nothing can be done with a task while its device is away.
export function TaskOffline({ task }: { task: DeviceTask }) {
  const c = usePalette();
  if (useTaskStore().deviceOnline(task.device)) return null;
  return (
    <Text style={[styles.note, { color: c.textTertiary }]}>
      设备离线，现在不能操作
    </Text>
  );
}

function TaskSheet({ ask, move }: { ask: Ask; move: Dispatch<Move> }) {
  const c = usePalette();
  const quiet = { color: c.textTertiary };
  const store = useTaskStore();
  const send = useAsk();
  const settled = useSettled(`${ask.id} ${ask.at}`);
  const meant = (does: () => void) => () => {
    if (settled()) does();
  };

  const close = () => move({ type: 'close', id: ask.id });
  // As it is now: it may have started to run since the menu was opened.
  const task = store.state.tasks[ask.task.key] ?? ask.task;
  const { device, id } = task;
  const thing = taskPlaces(store.boards).get(id);
  const placeOf = usePlaceOf();

  const run = async (
    act: TaskAction,
    does: () => Promise<{ error?: string | null; next?: Partial<Ask> }>,
  ) => {
    move({ type: 'show', ask: { ...ask, busy: true, error: '' } });
    const { error, next } = await does();
    if (error) move({ type: 'failed', ask, what: verbs[act], error });
    else if (next) move({ type: 'show', ask: { ...ask, ...next } });
    else close();
  };
  const plain = (act: TaskAction, does: () => Promise<string | null>) =>
    void run(act, async () => ({ error: await does() }));
  const goes = !!ask.also && canDeleteWorktree(ask.worktree ?? null);
  const archive = () => plain('archive', () => store.archive(device, id, goes));
  const remove = (stopBackground: boolean) =>
    void run('delete', async () => {
      const got = await store.remove(task, {
        ...deleteOptions(!!ask.also, ask.worktree ?? null),
        stopBackground,
      });
      if (got.background) return { next: { at: 'running' } };
      if (got.left) return { next: { at: 'note', note: got.left } };
      return { error: got.error };
    });
  const pick = (act: TaskAction) => {
    if (asksFirst(task, act)) move({ type: 'show', ask: { ...ask, at: act } });
    else if (thing && (act === 'end' || act === 'unend'))
      plain(act, async () => {
        const req = changeFor(thing, act === 'end' ? 'done' : 'next');
        const r =
          req && (await send<Todo>(routes.changeTodo(device, thing.id, req)));
        if (r?.ok) store.putTodo(device, r.data, thing);
        return !r || r.ok ? null : r.error;
      });
    else plain(act, () => doNow(store, task, act));
  };

  const tasks = () => Object.values(store.state.tasks);
  switch (ask.at) {
    case 'where':
      return <PlaceSheet key="where" task={task} onClose={close} />;
    case 'menu': {
      const boss = byBoss(tasks()).get(task.key);
      // Project, device and folder, as the list goes; the sheet behind it has the device first.
      const [on, ...inside] = placeLine(placeOf(task, knownGit(task)));
      const says = bossy(task)
        ? `在 ${store.deviceName(device)} 上`
        : [
            boss && `${boss}派的`,
            task.status === 'running' && doingNow(store.boards, id),
          ]
            .filter(Boolean)
            .join('，');
      return (
        <Sheet label={`${nameOf(task)} 的操作`} onClose={close}>
          <View style={[styles.head, { borderBottomColor: c.separator }]}>
            <Text
              numberOfLines={2}
              accessibilityRole="header"
              style={[styles.name, { color: c.text }]}
            >
              {nameOf(task)}
            </Text>
            {says !== '' && (
              <Text numberOfLines={2} style={[styles.note, quiet]}>
                {says}
              </Text>
            )}
            <TaskOffline task={task} />
          </View>
          <SheetError>{ask.error ?? ''}</SheetError>
          {!bossy(task) && (
            <SheetItem
              label={placeTitle}
              icon="folder"
              note={[...inside.slice(0, -1), on, inside.at(-1)]
                .filter(Boolean)
                .join(' · ')}
              leads
              onPress={() =>
                move({ type: 'show', ask: { ...ask, at: 'where' } })
              }
            />
          )}
          <TaskActions
            task={task}
            busy={ask.busy}
            ending={endingOf(thing, store.ended)}
            onPick={pick}
          />
        </Sheet>
      );
    }
    case 'rename':
      return (
        <RenameTask
          device={device}
          id={id}
          title={task.title}
          onClose={close}
        />
      );
    case 'archive': {
      const users = task.chat ? chatFolderUsers(tasks(), task) : '';
      const loses = !!task.chat && !users;
      return (
        <Question
          ask={ask}
          title={`归档「${nameOf(task)}」？`}
          body={
            task.chat
              ? chatArchivePrompt(task.workdir, users)
              : '归档后可以在列表最下面的“已归档”里找回。'
          }
          worktree={
            task.chat ? undefined : (
              <Worktree task={task} ask={ask} move={move} />
            )
          }
          confirm={loses ? '归档并删除' : '归档'}
          danger={loses}
          onConfirm={meant(archive)}
          onClose={close}
        />
      );
    }
    case 'delete': {
      const p = deletePrompt(task, tasks(), store.me);
      return (
        <Question
          ask={ask}
          {...p}
          worktree={
            p.worktree && <Worktree task={task} ask={ask} move={move} />
          }
          confirm={ask.busy ? '正在删除…' : '删除'}
          danger
          onConfirm={meant(() => remove(false))}
          onClose={close}
        />
      );
    }
    case 'running': {
      const p = runningPrompt(task);
      return (
        <Question
          ask={ask}
          {...p}
          confirm={ask.busy ? '正在删除…' : p.confirm}
          danger
          onConfirm={meant(() => remove(true))}
          onClose={close}
        />
      );
    }
    case 'note':
      return (
        <Sheet label="提示" onClose={meant(close)}>
          <Text
            accessibilityRole="alert"
            style={[styles.body, styles.question, { color: c.text }]}
          >
            {ask.note}
          </Text>
          <Button label="知道了" onPress={meant(close)} />
        </Sheet>
      );
  }
}

// Worktree says what becomes of the folder of a task in a worktree, and lets the device's owner delete it too.
function Worktree(props: { task: DeviceTask; ask: Ask; move: Dispatch<Move> }) {
  const c = usePalette();
  const { worktreeStatus } = useTaskStore();
  const { device, id } = props.task;
  const [error, setError] = useState('');
  const latest = useRef(props);
  latest.current = props;
  useEffect(() => {
    let live = true;
    worktreeStatus(device, id).then(
      (worktree) => {
        const { ask, move } = latest.current;
        if (live) move({ type: 'show', ask: { ...ask, worktree } });
      },
      (e: unknown) =>
        live && setError(e instanceof Error ? e.message : String(e)),
    );
    return () => {
      live = false;
    };
  }, [worktreeStatus, device, id]);
  const { ask, move } = props;
  const st = ask.worktree ?? null;
  return (
    <>
      <Path>{props.task.workdir}</Path>
      {st?.exists !== false && (
        <SheetSwitch
          label="同时删除 worktree 目录"
          on={!!ask.also && canDeleteWorktree(st)}
          disabled={!canDeleteWorktree(st) || ask.busy}
          onChange={(also) => move({ type: 'show', ask: { ...ask, also } })}
        />
      )}
      <Text style={[styles.note, { color: c.textTertiary }]}>
        {worktreeArchiveNote(st, error)}
      </Text>
    </>
  );
}

function Path({ children }: { children: string }) {
  const c = usePalette();
  return (
    <Text
      style={[styles.path, { color: c.textSecondary, backgroundColor: c.code }]}
    >
      {children}
    </Text>
  );
}

// Question says what will be lost before it is.
function Question(props: {
  ask: Ask;
  title: string;
  body: string;
  warning?: string;
  path?: string;
  worktree?: ReactNode;
  notes?: string[];
  confirm: string;
  danger: boolean;
  onConfirm(): void;
  onClose(): void;
}) {
  const c = usePalette();
  const { ask } = props;
  return (
    <Sheet label={props.title} title={props.title} onClose={props.onClose}>
      <View style={styles.question}>
        <Text style={[styles.body, { color: c.textSecondary }]}>
          {props.body}
        </Text>
        {!!props.warning && (
          <Text style={[styles.body, styles.loud, { color: c.text }]}>
            {props.warning}
          </Text>
        )}
        {!!props.path && <Path>{props.path}</Path>}
        {props.worktree}
        {props.notes?.map((n) => (
          <Text key={n} style={[styles.note, { color: c.textTertiary }]}>
            {n}
          </Text>
        ))}
      </View>
      <SheetError>{ask.error ?? ''}</SheetError>
      <View style={styles.pair}>
        {/* What is under way goes on when the sheet is closed. */}
        <Button
          label={ask.busy ? '关闭' : '取消'}
          onPress={props.onClose}
          style={styles.half}
        />
        <Button
          label={props.confirm}
          primary={!props.danger}
          danger={props.danger}
          disabled={ask.busy}
          onPress={props.onConfirm}
          style={styles.half}
        />
      </View>
    </Sheet>
  );
}

const styles = StyleSheet.create({
  head: {
    paddingBottom: 10,
    marginBottom: space.xs,
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  name: { fontSize: 17, lineHeight: 24, fontWeight: '600' },
  question: { paddingTop: space.xs, paddingBottom: space.lg, gap: space.sm },
  pair: { flexDirection: 'row', gap: space.sm },
  half: { flex: 1 },
  body: { fontSize: 15, lineHeight: 21 },
  loud: { fontWeight: '600' },
  path: {
    fontFamily: 'monospace',
    fontSize: 13,
    lineHeight: 18,
    padding: space.sm,
    borderRadius: radius.micro,
  },
  note: { fontSize: 13, lineHeight: 18 },
});
