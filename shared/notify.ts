import type { DeviceNotice } from './notice';
import type { CutNews } from './cutoff';
import type { StopNews } from './line';
import { type DeviceTask, taskKey } from './state';
import type { TaskStatus } from './types';
import { hiddenKey } from './hidden';

// Kept only on this desktop, like hidden projects: other clients decide their own alerts.
export const MUTED_KEY = 'rift.notify.muted';
export const ENABLED_KEY = 'rift.notify.enabled';

// What a conversation is at whose agent said all it had to: whether the thing it is about is over, the board tells.
export const roundDone = '这一轮做完了';

type Store = Pick<Storage, 'getItem' | 'setItem'>;

export type Note = {
  // The task it leads to.
  key: string;
  title: string;
  body: string;
  // Set when it is not to take the place of what was last told of that task.
  tag?: string;
};

export type Context = {
  enabled: boolean;
  muted: ReadonlySet<string>;
  // The task whose conversation is on screen, null on the new task or settings page.
  viewing: string | null;
  focused: boolean;
};

const bodies: Partial<Record<TaskStatus, (t: DeviceTask) => string>> = {
  waiting: () => '等你处理',
  idle: () => roundDone,
  error: (t) => {
    const why = t.last_error.trim().split('\n')[0];
    return why ? `出错了：${why}` : '出错了';
  },
};

// off is whether the user wants to hear nothing about t.
const off = (t: DeviceTask, ctx: Context): boolean =>
  !ctx.enabled ||
  ctx.muted.has(hiddenKey(t.device, t.worktree_of || t.workdir));

const looksAt = (t: DeviceTask, ctx: Context): boolean =>
  ctx.focused && ctx.viewing === t.key;

// noteFor is the notification for a task whose status went from prev to next, or null.
// prev undefined means the task was only just seen, so it is not news. missed is that a boss said something for the user
// while nobody listened, before a turn that had nothing for them.
export function noteFor(
  prev: TaskStatus | undefined,
  next: DeviceTask,
  ctx: Context,
  missed = false,
): Note | null {
  if (prev === undefined || prev === next.status || off(next, ctx)) return null;
  const body = bodies[next.status];
  if (!body || (next.hushed && !(next.passing && missed)) || looksAt(next, ctx))
    return null;
  return { key: next.key, title: next.title, body: body(next) };
}

// StatusWatcher remembers each task's last status, one notice at a time: renders batch notices, so
// comparing renders would miss a task that starts and asks for approval at once.
export class StatusWatcher {
  private last = new Map<
    string,
    { status: TaskStatus; seq: number; unread: number }
  >();

  // startedAt is when this window started: a task created after it was seen from its start, so its
  // first status is news; older ones arrive in snapshots that are not.
  constructor(private startedAt: number) {}

  // What was cut off is told of by cuts, whenever it is first seen: it may have happened while this client was away too.
  // The same goes for stops.
  see(
    n: DeviceNotice,
    ctx: Context,
    cuts?: CutNews,
    stops?: StopNews,
  ): Note | null {
    if (n.kind !== 'task') return null;
    const key = taskKey(n.device, n.task.id);
    const old = this.last.get(key);
    if (old && old.seq > n.task.last_seq) return null;
    const unread = n.task.unread ?? 0;
    // While it goes on nobody is told of what it said before.
    const known =
      old && n.task.status === 'running'
        ? Math.min(old.unread, unread)
        : unread;
    this.last.set(key, {
      status: n.task.status,
      seq: n.task.last_seq,
      unread: known,
    });
    const fresh = Date.parse(n.task.created_at) >= this.startedAt;
    // A fork, a boss and a talk with one start out idle without having done anything.
    const first =
      n.task.forked_from_task_id || n.task.role ? 'idle' : 'running';
    const prev = old?.status ?? (fresh ? first : undefined);
    const task = { ...n.task, device: n.device, key };
    const stop = stops && !off(task, ctx) && stops.see(task);
    if (stop) return looksAt(task, ctx) ? null : stop;
    if (cuts && task.cut_off) {
      const note = off(task, ctx) ? null : cuts.see(task);
      return looksAt(task, ctx) ? null : note;
    }
    return noteFor(prev, task, ctx, !!old && unread > old.unread);
  }
}

export function loadMuted(s: Store): Set<string> {
  try {
    const v: unknown = JSON.parse(s.getItem(MUTED_KEY) ?? '[]');
    if (!Array.isArray(v)) return new Set();
    return new Set(v.filter((k): k is string => typeof k === 'string'));
  } catch {
    return new Set();
  }
}

export function setMuted(
  s: Store,
  current: ReadonlySet<string>,
  key: string,
  muted: boolean,
): Set<string> {
  const next = new Set(current);
  if (muted) next.add(key);
  else next.delete(key);
  try {
    s.setItem(MUTED_KEY, JSON.stringify([...next]));
  } catch {
    // Muting still works for this session when storage is full or unavailable.
  }
  return next;
}

export function loadEnabled(s: Store): boolean {
  try {
    return s.getItem(ENABLED_KEY) !== 'false';
  } catch {
    return true;
  }
}

export function saveEnabled(s: Store, on: boolean): boolean {
  try {
    s.setItem(ENABLED_KEY, on ? 'true' : 'false');
  } catch {
    // The switch still applies for this session.
  }
  return on;
}
