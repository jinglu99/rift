import { type DeviceTask, onlyBackground } from './state';
import type { Category, Task } from './types';

// A task that is a boss, or a conversation with one, belongs to no project (decision 0204).
export const bossy = (t: Task): boolean =>
  t.role === 'boss' || t.role === 'boss_chat';

// bossTitle is what a boss is, beside its name: 工作总管.
export const bossTitle = (c: Pick<Category, 'name'>) => `${c.name}总管`;

export type DeviceCategories = Record<string, Category[] | undefined>;

export type Boss = {
  // The key of its conversation.
  key: string;
  device: string;
  name: string;
  // 工作总管; '' while the device has not said what the category is called.
  title: string;
  category?: Category;
  task: DeviceTask;
  // The conversations with it and the work it gave away, those that go on or wait first.
  under: DeviceTask[];
  // How much of its work waits for the user, and how much goes on.
  waiting: number;
  running: number;
};

const atWork = (t: DeviceTask) => t.status === 'running' || onlyBackground(t);

// How long what is over stays below its boss; it is in its project as well.
const STAYS = 24 * 60 * 60 * 1000;

// bossesOf lists the bosses there are, in the order of the devices and then of the categories.
export function bossesOf(p: {
  tasks: DeviceTask[];
  categories: DeviceCategories;
  order: string[];
  online: (device: string) => boolean;
  now: Date;
}): Boss[] {
  // Another one may have taken over since work was given away, so work goes by the category, not by the conversation. It
  // may be on another device than its boss.
  const bosses = new Map(
    p.tasks.filter((t) => t.role === 'boss').map((t) => [t.id, t]),
  );
  const given = (t: DeviceTask, to: DeviceTask) => {
    const b = bosses.get(t.parent_task_id ?? '');
    return b?.device === to.device && b.category_id === to.category_id;
  };
  const rank = (d: string) => {
    const i = p.order.indexOf(d);
    return i < 0 ? p.order.length : i;
  };
  const place = (t: DeviceTask) =>
    (p.categories[t.device] ?? []).findIndex((c) => c.id === t.category_id);
  return p.tasks
    .filter((t) => t.role === 'boss' && !t.archived)
    .sort(
      (a, b) =>
        rank(a.device) - rank(b.device) ||
        place(a) - place(b) ||
        (a.key < b.key ? -1 : 1),
    )
    .map((task) => {
      const category = p.categories[task.device]?.find(
        (c) => c.id === task.category_id,
      );
      const work = p.tasks.filter(
        (t) =>
          !t.archived &&
          (t.role === 'boss_chat'
            ? t.device === task.device && t.category_id === task.category_id
            : given(t, task)),
      );
      const waits = (t: DeviceTask) =>
        p.online(t.device) && t.status === 'waiting';
      const goes = (t: DeviceTask) => p.online(t.device) && atWork(t);
      const at = (t: DeviceTask) => Date.parse(t.active_at || t.updated_at);
      return {
        key: task.key,
        device: task.device,
        name: task.title,
        title: category ? bossTitle(category) : '',
        category,
        task,
        under: work
          .filter((t) => waits(t) || goes(t) || p.now.getTime() - at(t) < STAYS)
          .sort(
            (a, b) =>
              Number(waits(b)) - Number(waits(a)) ||
              Number(goes(b)) - Number(goes(a)) ||
              at(b) - at(a),
          ),
        waiting: [task, ...work].filter(waits).length,
        running: work.filter(goes).length,
      };
    });
}

// askWhen gives for each device something that is different once its categories have to be asked for again: a boss came,
// went or is called something else.
export function askWhen(
  devices: string[],
  tasks: DeviceTask[],
): Record<string, string> {
  const out = Object.fromEntries(devices.map((d) => [d, '']));
  for (const t of tasks)
    if (t.role === 'boss' && t.device in out)
      out[t.device] += `${t.id} ${t.archived ? '-' : t.title}\n`;
  return out;
}

// atItOf are the boss and the work it gave away that go on or wait for a yes, the boss first: it is not to hear of the
// others one by one while they are stopped.
export const atItOf = (b: Boss): DeviceTask[] =>
  [b.task, ...b.under].filter(
    (t) => t.status === 'running' || t.status === 'waiting',
  );

// bossNote is the line below a boss's name.
export function bossNote(b: Boss): string {
  const parts = [
    b.waiting && `${b.waiting} 件等你`,
    b.running && `${b.running} 件在做`,
  ].filter(Boolean);
  if (parts.length) return parts.join('，');
  return b.task.status === 'running' ? '正在安排' : '没有在做的事';
}

// byBoss names the boss that gave each task away, by the task's key, for as long as there is one.
export function byBoss(tasks: DeviceTask[]): Map<string, string> {
  const names = new Map(
    tasks.filter((t) => t.role === 'boss').map((t) => [t.id, t]),
  );
  // One that was taken over from goes by the name of the one there is now.
  const now = new Map(
    [...names.values()]
      .filter((t) => !t.archived)
      .map((t) => [`${t.device} ${t.category_id}`, t.title]),
  );
  const out = new Map<string, string>();
  for (const t of tasks) {
    if (!t.parent_task_id) continue;
    const b = names.get(t.parent_task_id);
    const name = b && now.get(`${b.device} ${b.category_id}`);
    if (name) out.set(t.key, name);
  }
  return out;
}
