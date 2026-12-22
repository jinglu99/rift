import { workBlocker } from './deletion';
import { type Place, placeKey, taskDir } from './sameproject';
import { isPinned } from './sessionlist';
import type { DeviceTask } from './state';

// Why a task cannot be archived right now, or undefined when it can (decision 0055).
export const archiveBlocker = (t: DeviceTask, me: string, online: boolean) =>
  workBlocker(t, me, online, '归档');

// archiveAll picks what archiving everything in a project takes: the finished tasks in these folders that are not
// pinned (decision 0130). left says what stays and why, or ''.
export function archiveAll<T extends DeviceTask>(
  tasks: T[],
  places: Place[],
  me: string,
  online: (device: string) => boolean,
): { tasks: T[]; left: string } {
  const here = new Set(places.map((p) => placeKey(p.device, p.path)));
  const take: T[] = [];
  const left = { running: 0, waiting: 0, pinned: 0, offline: 0 };
  for (const t of tasks) {
    if (t.chat || t.archived || !here.has(placeKey(t.device, taskDir(t))))
      continue;
    if (!online(t.device)) left.offline++;
    else if (t.status === 'running') left.running++;
    else if (t.status === 'waiting') left.waiting++;
    else if (isPinned(t, me)) left.pinned++;
    else take.push(t);
  }
  const say: [number, string][] = [
    [left.running, '运行中'],
    [left.waiting, '等待处理'],
    [left.pinned, '置顶'],
    [left.offline, '在离线设备上'],
  ];
  return {
    tasks: take,
    left: say
      .filter(([n]) => n > 0)
      .map(([n, what]) => `${n} 个${what}`)
      .join('、'),
  };
}
