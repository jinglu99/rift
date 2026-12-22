import { chatArchivePrompt, chatFolderUsers } from '@shared/chat';
import { deletePrompt, runningPrompt } from '@shared/deletion';
import type { DeviceTask } from '@shared/state';
import { type TaskAction, taskChoices } from '@shared/taskmenu';
import { type ReactNode, useReducer, useRef } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { RenameTask } from '@/components/rename-task';
import { Sheet, SheetError, SheetItem } from '@/components/sheet';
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

// useTaskMenu is what a long press on a task offers, asking first where something is lost. The sheet it returns has to
// be shown.
export function useTaskMenu(): {
  open(task: DeviceTask): void;
  sheet: ReactNode;
} {
  const c = usePalette();
  const quiet = { color: c.textTertiary };
  const store = useTaskStore();
  const [asks, move] = useReducer(line, []);
  const last = useRef(0);
  const ask = asks[0];
  const open = (task: DeviceTask) =>
    move({ type: 'show', ask: { id: ++last.current, task, at: 'menu' } });
  if (!ask) return { open, sheet: null };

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
  const sheet = () => {
    switch (ask.at) {
      case 'menu': {
        const online = store.deviceOnline(device);
        return (
          <Sheet label={`${nameOf(task)} 的操作`} onClose={close}>
            <Text numberOfLines={1} style={[styles.head, quiet]}>
              {nameOf(task)}
            </Text>
            {!online && (
              <Text style={[styles.head, styles.under, quiet]}>
                设备离线，现在不能操作
              </Text>
            )}
            <SheetError>{ask.error ?? ''}</SheetError>
            {taskChoices(task, store.me, online).map(({ act, label, off }) => (
              <SheetItem
                key={act}
                label={label}
                why={online ? off : undefined}
                disabled={ask.busy || off !== undefined}
                danger={act === 'delete'}
                onPress={() => pick(act)}
              />
            ))}
            <SheetItem label="取消" quiet onPress={close} />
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
            stays={task.chat ? undefined : { path: task.workdir, verb: '归档' }}
            confirm={loses ? '归档并删除' : '归档'}
            danger={loses}
            onConfirm={archive}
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
            stays={
              p.worktree ? { path: task.workdir, verb: '删除' } : undefined
            }
            confirm={ask.busy ? '正在删除…' : '删除'}
            danger
            onConfirm={() => remove(false)}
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
            onConfirm={() => remove(true)}
            onClose={close}
          />
        );
      }
      case 'note':
        return (
          <Sheet label="提示" onClose={close}>
            <Text
              accessibilityRole="alert"
              style={[styles.body, styles.question, { color: c.text }]}
            >
              {ask.note}
            </Text>
            <SheetItem label="知道了" onPress={close} />
          </Sheet>
        );
    }
  };
  return { open, sheet: sheet() };
}

// Question says what will be lost before it is.
function Question(props: {
  ask: Ask;
  title: string;
  body: string;
  warning?: string;
  path?: string;
  notes?: string[];
  // A worktree folder that is left: only a computer offers to delete it too.
  stays?: { path: string; verb: string };
  confirm: string;
  danger: boolean;
  onConfirm(): void;
  onClose(): void;
}) {
  const c = usePalette();
  const { ask, stays } = props;
  const text = [styles.body, { color: c.textSecondary }];
  const path = [
    styles.path,
    { color: c.textSecondary, backgroundColor: c.code },
  ];
  return (
    <Sheet label={props.title} onClose={props.onClose}>
      <View style={styles.question}>
        <Text
          accessibilityRole="header"
          style={[styles.title, { color: c.text }]}
        >
          {props.title}
        </Text>
        <Text style={text}>{props.body}</Text>
        {!!props.warning && (
          <Text style={[styles.body, styles.loud, { color: c.text }]}>
            {props.warning}
          </Text>
        )}
        {!!props.path && <Text style={path}>{props.path}</Text>}
        {stays && (
          <>
            <Text style={text}>
              它的 worktree 目录会留着，要一起删的话，请到电脑上{stays.verb}
              这个任务。
            </Text>
            <Text style={path}>{stays.path}</Text>
          </>
        )}
        {props.notes?.map((n) => (
          <Text key={n} style={[styles.note, { color: c.textTertiary }]}>
            {n}
          </Text>
        ))}
      </View>
      <SheetError>{ask.error ?? ''}</SheetError>
      <SheetItem
        label={props.confirm}
        danger={props.danger}
        disabled={ask.busy}
        onPress={props.onConfirm}
      />
      {/* What is under way goes on when the sheet is closed. */}
      <SheetItem
        label={ask.busy ? '关闭' : '取消'}
        quiet
        onPress={props.onClose}
      />
    </Sheet>
  );
}

const styles = StyleSheet.create({
  head: {
    fontSize: 13,
    lineHeight: 18,
    padding: space.md,
    textAlign: 'center',
  },
  under: { paddingTop: 0 },
  question: { padding: space.lg, gap: space.sm },
  title: { fontSize: 17, lineHeight: 23, fontWeight: '600' },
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
