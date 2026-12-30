import { placeOf, type Thing } from './board';
import type { DeviceTask, RunState } from './state';
import type { TaskWait } from './types';

// What a task does nothing but wait for, and when what is said to it meanwhile gets there (decision 0282). A device from
// before says nothing of it, and then all shows as it always did.

type Online = (device: string) => boolean;

// waitNow is what t waits for now. Of one that waits for the user, failed, was stopped or is on a device that is away
// something else is to be said, also where the task still has what it waited for.
export const waitNow = (
  t: DeviceTask | undefined,
  online: Online,
): TaskWait | undefined =>
  t?.waits &&
  t.status === (t.waits.background ? 'idle' : 'running') &&
  online(t.device)
    ? t.waits
    : undefined;

// waitOn is that for a thing on the board that task does.
export const waitOn = (
  t: Thing,
  task: DeviceTask | undefined,
  online: Online,
): TaskWait | undefined =>
  !t.off && placeOf(t) === 'now' ? waitNow(task, online) : undefined;

const MINUTE = 60_000;

const minutes = (w: TaskWait, now: number): number =>
  // It is only told after one, and the clock of its device may be ahead.
  Math.max(1, Math.floor((now - Date.parse(w.since)) / MINUTE));

const what: Record<string, string> = {
  checks: '在等检查',
  tests: '在等测试跑完',
  build: '在等打包',
};

export const howLong = (w: TaskWait, now: number): string =>
  `已 ${minutes(w, now)} 分钟`;

export const whatFor = (w: TaskWait): string => what[w.kind] ?? '在等一条命令';

export const waited = (w: TaskWait, now: number): string =>
  `${whatFor(w)}，${howLong(w, now)}`;

// tillNext is after how many milliseconds that says something else.
export const tillNext = (w: TaskWait, now: number): number =>
  Date.parse(w.since) + (minutes(w, now) + 1) * MINUTE - now;

// whenSent says when what is queued gets to the agent.
export function whenSent(w: TaskWait | undefined, now: number): string {
  if (!w || w.background) return '这一轮结束后依次发出';
  if (!w.lets_in) return '手上这一步不能放到后台，这一轮结束后送到';
  const left = Math.ceil((Date.parse(w.lets_in) - now) / 1000);
  return left > 0
    ? `再过 ${Math.min(left, 60)} 秒还没跑完就先送到`
    : '马上先送到';
}

// isWaited is whether a step in that state is what the task waits for.
export const isWaited = (state: RunState, w: TaskWait | undefined): boolean =>
  !!w && state === (w.background ? 'background' : 'running');
