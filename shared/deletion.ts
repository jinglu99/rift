import { chatFolderUsers } from './chat';
import type { DeviceTask } from './state';
import type { DeleteTaskResponse, ErrorResponse, FolderOutcome } from './types';

// Deleting a task (decision 0129): when it can be, what to say first, and what came of it.

const mine = (t: DeviceTask, me: string) =>
  !t.created_by || t.created_by === me;

// workBlocker is why a task has to be left alone now: verb is what the user wanted to do with it.
export function workBlocker(
  t: DeviceTask,
  me: string,
  online: boolean,
  verb: string,
): string | undefined {
  if (!online) return '设备离线';
  if (t.status === 'running') return `正在运行，不能${verb}`;
  if (t.status === 'waiting')
    return `在等${mine(t, me) ? '你' : t.created_by_name || '对方'}处理，不能${verb}`;
  return undefined;
}

export const deleteBlocker = (t: DeviceTask, me: string, online: boolean) =>
  workBlocker(t, me, online, '删除');

export type DeletePrompt = {
  title: string;
  body: string;
  // Files that go with it, said louder.
  warning?: string;
  path?: string;
  notes: string[];
  // Whether to offer deleting the worktree as well.
  worktree: boolean;
};

// deletePrompt is what the dialog says; tasks are all there are, to tell whether other chats use a chat's folder.
export function deletePrompt(
  t: DeviceTask,
  tasks: DeviceTask[],
  me: string,
): DeletePrompt {
  const record = '聊天记录和附件会从 Rift 里删掉，不能恢复。';
  const notes: string[] = [];
  if (!mine(t, me))
    notes.push(`这是${t.created_by_name || '别人'}在这台设备上建的。`);
  if (t.agent === 'claude-code')
    notes.push('Claude Code 自己留的会话记录不会删。');
  const base = {
    title: `删除「${t.title}」？`,
    body: record,
    notes,
    worktree: false,
  };
  if (!t.chat)
    return t.worktree_of
      ? { ...base, worktree: true }
      : { ...base, body: `${record}项目里的文件不受影响。` };
  // Archiving a chat has deleted its folder already.
  if (t.archived) return base;
  const users = chatFolderUsers(tasks, t);
  if (users)
    return {
      ...base,
      body: `${record}还有 ${users}在用它的文件夹，文件夹会保留。`,
      path: t.workdir,
    };
  return {
    ...base,
    warning: '这个对话的文件夹，和 Agent 在里面做出来的文件，也会一起删掉。',
    path: t.workdir,
  };
}

// runningPrompt asks once more when the turn is over but something it started still runs.
export const runningPrompt = (t: DeviceTask) => ({
  title: '后台还有命令在运行',
  body: `「${t.title}」这一轮已经结束，但后台还有命令或子 Agent 在跑。`,
  warning: '删除会停掉它们。',
  confirm: '停掉并删除',
});

export const tooOld = '这台设备的 Rift 版本太旧，更新后才能用';

type Reply =
  | { ok: true; status: number; data: DeleteTaskResponse }
  | { ok: false; status: number; error: string; data?: unknown };

// done: it is gone. background: ask once more before ending what runs there.
export type Deleted = { done?: true; background?: true; error?: string };

export function deleteReply(r: Reply): Deleted {
  // Another client was first.
  if (r.ok || r.status === 404) return { done: true };
  if ((r.data as ErrorResponse | undefined)?.code === 'background_running')
    return { background: true };
  return { error: r.status === 405 ? tooOld : r.error };
}

// leftBehind names the folder that is still there after a deletion that should have taken it, or ''.
export function leftBehind(t: DeviceTask, r: DeleteTaskResponse): string {
  const say = (what: string, o?: FolderOutcome) => {
    if (!o || o.state === 'deleted') return '';
    const stays = o.state === 'kept' ? '留着' : '没删掉';
    return `「${t.title}」删掉了，${o.state === 'kept' ? '' : '但'}${what} ${t.workdir} ${stays}：${o.reason ?? ''}`;
  };
  return say('它的文件夹', r.chat_folder) || say('worktree 目录', r.worktree);
}
