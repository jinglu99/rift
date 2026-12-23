import { chatArchivePrompt, chatFolderUsers } from '@shared/chat';
import { deletePrompt, runningPrompt } from '@shared/deletion';
import { taskDir } from '@shared/sameproject';
import { type DeviceTask, dirName } from '@shared/state';
import { type TaskAction, taskChoices } from '@shared/taskmenu';
import type { WorktreeStatus } from '@shared/types';
import {
  createContext,
  type Dispatch,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useReducer,
  useRef,
  useState,
} from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import type { IconName } from '@/components/icon';
import { RenameTask } from '@/components/rename-task';
import { Sheet, SheetError, SheetItem } from '@/components/sheet';
import { useSettled } from '@/components/use-settled';
import { useTaskStore } from '@/rift/tasks';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// One thing on screen about a task: its menu, a question before something is lost, or what came of it.
type Ask = {
  id: number;
  task: DeviceTask;
  at: 'menu' | 'rename' | 'archive' | 'delete' | 'running' | 'note';
  busy?: boolean;
  // Why what was asked for did not work.
  error?: string;
  note?: string;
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

const nameOf = (t: DeviceTask) => t.title || '未命名任务';

const verbs: Record<TaskAction, string> = {
  pin: '置顶',
  unpin: '取消置顶',
  rename: '重命名',
  archive: '归档',
  unarchive: '取消归档',
  delete: '删除',
};

const icons: Record<TaskAction, IconName> = {
  pin: 'pin',
  unpin: 'pin-off',
  rename: 'pen',
  archive: 'archive',
  unarchive: 'archive',
  delete: 'trash',
};

const MenuContext = createContext<(task: DeviceTask) => void>(() => {});

// useTaskMenu opens what a long press on a task offers, which asks first where something is lost.
export const useTaskMenu = () => useContext(MenuContext);

// TaskMenuProvider shows one at a time for the whole app: what comes of a task of the page below must not cover a
// question asked on this one.
export function TaskMenuProvider({ children }: { children: ReactNode }) {
  const [asks, move] = useReducer(line, []);
  const last = useRef(0);
  const open = useCallback(
    (task: DeviceTask) =>
      move({ type: 'show', ask: { id: ++last.current, task, at: 'menu' } }),
    [],
  );
  return (
    <MenuContext.Provider value={open}>
      {children}
      {asks.length > 0 && <TaskSheet ask={asks[0]} move={move} />}
    </MenuContext.Provider>
  );
}

function TaskSheet({ ask, move }: { ask: Ask; move: Dispatch<Move> }) {
  const c = usePalette();
  const quiet = { color: c.textTertiary };
  const store = useTaskStore();
  const settled = useSettled(`${ask.id} ${ask.at}`);
  const meant = (does: () => void) => () => {
    if (settled()) does();
  };

  const close = () => move({ type: 'close', id: ask.id });
  // As it is now: it may have started to run since the menu was opened.
  const task = store.state.tasks[ask.task.key] ?? ask.task;
  const { device, id } = task;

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
  const archive = () => plain('archive', () => store.archive(device, id));
  const remove = (stopBackground: boolean) =>
    void run('delete', async () => {
      const got = await store.remove(task, { stopBackground });
      if (got.background) return { next: { at: 'running' } };
      if (got.left) return { next: { at: 'note', note: got.left } };
      return { error: got.error };
    });
  const pick = (act: TaskAction) => {
    if (act === 'pin' || act === 'unpin')
      plain(act, () => store.setPinned(device, id, act === 'pin'));
    else if (act === 'unarchive') plain(act, () => store.unarchive(device, id));
    else if (act === 'archive' && !task.chat && !task.worktree_of) archive();
    else move({ type: 'show', ask: { ...ask, at: act } });
  };

  const tasks = () => Object.values(store.state.tasks);
  switch (ask.at) {
    case 'menu': {
      const online = store.deviceOnline(device);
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
            <Text numberOfLines={1} style={[styles.note, quiet]}>
              {task.chat ? '对话' : dirName(taskDir(task))}，在{' '}
              {store.deviceName(device)} 上
            </Text>
            {!online && (
              <Text style={[styles.note, quiet]}>设备离线，现在不能操作</Text>
            )}
          </View>
          <SheetError>{ask.error ?? ''}</SheetError>
          {taskChoices(task, store.me, online).map(({ act, label, off }) => (
            <SheetItem
              key={act}
              label={label}
              icon={icons[act]}
              note={
                act === 'delete' && !task.chat
                  ? '删了不能恢复，项目里的文件不动'
                  : undefined
              }
              why={online ? off : undefined}
              disabled={ask.busy || off !== undefined}
              danger={act === 'delete'}
              onPress={() => pick(act)}
            />
          ))}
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
            task.chat ? undefined : <Worktree task={task} verb="归档" />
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
          worktree={p.worktree && <Worktree task={task} verb="删除" />}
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

// Worktree says what becomes of the folder of a task in a worktree. The phone leaves it; its device's owner can delete
// it too, on a computer.
function Worktree({ task, verb }: { task: DeviceTask; verb: string }) {
  const c = usePalette();
  const { worktreeStatus } = useTaskStore();
  const { device, id } = task;
  const [st, setSt] = useState<WorktreeStatus | null>(null);
  useEffect(() => {
    let live = true;
    void worktreeStatus(device, id).then((s) => {
      if (live) setSt(s);
    });
    return () => {
      live = false;
    };
  }, [worktreeStatus, device, id]);
  const says =
    !st || (st.exists && st.blocker)
      ? '会留着。'
      : st.exists
        ? `会留着，要一起删的话，请到电脑上${verb}这个任务。`
        : '已经不在了。';
  return (
    <>
      <Text style={[styles.body, { color: c.textSecondary }]}>
        它的 worktree 目录{says}
      </Text>
      <Path>{task.workdir}</Path>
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
