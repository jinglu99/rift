import { remindsOf } from './cutoff';
import { type DeviceTask, onlyBackground } from './state';
import type { Avatar, Category, Task } from './types';

// A task that is a boss, or a conversation with one, belongs to no project (decision 0204).
export const bossy = (t: Task): boolean =>
  t.role === 'boss' || t.role === 'boss_chat';

// dutyOf is what a boss is in charge of, beside its name; '' when the user said nothing (decision 0214).
export const dutyOf = (c: Category): string =>
  c.name === c.ways.name ? '' : c.name;

export type DeviceCategories = Record<string, Category[] | undefined>;

export type Boss = {
  // The key of its conversation.
  key: string;
  device: string;
  name: string;
  // What it is in charge of, or ''.
  title: string;
  avatar?: Avatar;
  category?: Category;
  task: DeviceTask;
  // The work it gave away, also from a talk beside its own conversation, those that go on or wait first. A talk is here
  // only while it waits for the user.
  under: DeviceTask[];
  // The talks beside its own conversation, the last one first.
  talks: DeviceTask[];
  // All it gave away, also what has been over for long.
  work: DeviceTask[];
  // What of the talks and the work waits for the user to answer.
  asking: DeviceTask[];
  // How much of its work waits for the user, and how much goes on.
  waiting: number;
  running: number;
};

const atWork = (t: DeviceTask) => t.status === 'running' || onlyBackground(t);

// How long what is over stays below its boss; it is in its project as well.
export const STAYS = 24 * 60 * 60 * 1000;

// bossesOf lists the bosses there are, in the order of the categories; of one there are several only until the user has
// picked which to keep.
export function bossesOf(p: {
  tasks: DeviceTask[];
  categories: DeviceCategories;
  order: string[];
  online: (device: string) => boolean;
  now: Date;
}): Boss[] {
  // Another one may have taken over since work was given away, on this device or another, so work goes by the category,
  // not by the conversation (decision 0213).
  const gave = givers(p.tasks);
  const living = p.tasks.filter((t) => t.role === 'boss' && !t.archived);
  const chief = (from: DeviceTask) => {
    const of = living.filter((b) => b.category_id === from.category_id);
    return (
      of.find((b) => b.key === from.key) ??
      of.find((b) => b.device === from.device) ??
      of[0]
    );
  };
  const given = (t: DeviceTask, to: DeviceTask) => {
    const from = gave.get(t.parent_task_id ?? '');
    return !!from && chief(from) === to;
  };
  const rank = (d: string) => {
    const i = p.order.indexOf(d);
    return i < 0 ? p.order.length : i;
  };
  // The device a boss is on may be away; the categories are the same on all of them.
  const lists = (t: DeviceTask) => [
    p.categories[t.device] ?? [],
    ...Object.values(p.categories).map((l) => l ?? []),
  ];
  const place = (t: DeviceTask) =>
    lists(t)
      .map((l) => l.findIndex((c) => c.id === t.category_id))
      .find((i) => i >= 0) ?? -1;
  const at = (t: DeviceTask) => Date.parse(t.active_at || t.updated_at);
  return living
    .sort(
      (a, b) =>
        place(a) - place(b) ||
        rank(a.device) - rank(b.device) ||
        (a.key < b.key ? -1 : 1),
    )
    .map((task) => {
      const category = lists(task)
        .flat()
        .find((c) => c.id === task.category_id);
      const here = p.tasks.filter((t) => !t.archived);
      const talks = here
        .filter((t) => t.role === 'boss_chat' && chief(t) === task)
        .sort((a, b) => at(b) - at(a));
      const work = here.filter((t) => !bossy(t) && given(t, task));
      const waits = (t: DeviceTask) =>
        p.online(t.device) && (t.status === 'waiting' || remindsOf(t));
      const goes = (t: DeviceTask) => p.online(t.device) && atWork(t);
      return {
        key: task.key,
        device: task.device,
        name: task.title,
        title: category ? dutyOf(category) : '',
        avatar: category?.avatar,
        category,
        task,
        talks,
        work,
        asking: [...talks, ...work].filter(waits),
        under: [...talks.filter(waits), ...work]
          .filter((t) => waits(t) || goes(t) || p.now.getTime() - at(t) < STAYS)
          .sort(
            (a, b) =>
              Number(waits(b)) - Number(waits(a)) ||
              Number(goes(b)) - Number(goes(a)) ||
              at(b) - at(a),
          ),
        waiting: [task, ...talks, ...work].filter(waits).length,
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
  [...new Set([b.task, ...b.talks, ...b.under])].filter(
    (t) => t.status === 'running' || t.status === 'waiting',
  );

// givers are the conversations work can have been given away in: those of bosses and the talks beside them, also what is
// put away by now.
const givers = (tasks: DeviceTask[]): Map<string, DeviceTask> =>
  new Map(tasks.filter(bossy).map((t) => [t.id, t]));

// bossFor is the boss a conversation is of or with: the one on its device while there are several.
export const bossFor = (
  bosses: Boss[],
  t: { key?: string; device: string; category_id?: string } | undefined,
): Boss | undefined => {
  if (!t) return undefined;
  const of = bosses.filter((b) => b.task.category_id === t.category_id);
  return (
    of.find((b) => b.key === t.key) ??
    of.find((b) => b.device === t.device) ??
    of[0]
  );
};

// bossNote is the line below a boss's name.
export function bossNote(
  b: Boss & { finished?: number; stopped?: boolean; lined?: unknown[] },
): string {
  const parts = [
    b.waiting && `${b.waiting} 件等你`,
    b.stopped ? '排队停下了' : b.running && `${b.running} 件在做`,
  ].filter(Boolean);
  if (parts.length) return parts.join('，');
  if (b.lined?.length) return `${b.lined.length} 件在排队`;
  if (b.finished) return `${b.finished} 件已完成，等检查`;
  return b.task.status === 'running' ? '正在安排' : '没有在做的事';
}

// byBoss names the boss that gave each task away, by the task's key, for as long as there is one.
export function byBoss(tasks: DeviceTask[]): Map<string, string> {
  const gave = givers(tasks);
  // One that was taken over from goes by the name of the one there is now.
  const now = new Map(
    [...gave.values()]
      .filter((t) => t.role === 'boss' && !t.archived)
      .map((t) => [t.category_id, t.title]),
  );
  const out = new Map<string, string>();
  for (const t of tasks) {
    const from = gave.get(t.parent_task_id ?? '');
    const name = from && !bossy(t) && now.get(from.category_id);
    if (name) out.set(t.key, name);
  }
  return out;
}

// underBosses names the boss each task goes back to, by the task's key: one it gave away itself, or one that such a task
// gave away in turn; for as long as there is one (decision 0293).
export function underBosses(tasks: DeviceTask[]): Map<string, string> {
  const out = byBoss(tasks);
  const byId = new Map(tasks.map((t) => [t.id, t]));
  for (const t of tasks) {
    if (bossy(t)) continue;
    const way: DeviceTask[] = [];
    for (
      let at: DeviceTask | undefined = t;
      at && !bossy(at) && !way.includes(at);
      at = byId.get(at.parent_task_id ?? '')
    ) {
      way.push(at);
      const name = out.get(at.key);
      if (name === undefined) continue;
      for (const w of way) out.set(w.key, name);
      break;
    }
  }
  return out;
}

// onlyThose is a boss with only what keep has of what it gave away and of the talks with it; itself is whether what it asks
// by itself counts as well.
function onlyThose(
  b: Boss,
  keep: (t: DeviceTask) => boolean,
  online: (device: string) => boolean,
  itself = true,
): Boss {
  const asking = b.asking.filter(keep);
  const work = b.work.filter(keep);
  return {
    ...b,
    talks: b.talks.filter(keep),
    under: b.under.filter(keep),
    work,
    asking,
    // It may ask for something itself, which is no row below it.
    waiting: asking.length + (itself ? b.waiting - b.asking.length : 0),
    running: work.filter((t) => online(t.device) && atWork(t)).length,
  };
}

// onDevice is a boss with only what is done on that device: it is listed whichever one the user looks at (decision 0293).
export const onDevice = (
  b: Boss,
  device: string,
  online: (device: string) => boolean,
): Boss =>
  onlyThose(b, (t) => t.device === device, online, b.device === device);

// apart is a boss without what is done in works and the conversations of those, which are listed by themselves; within
// has nothing but what is done in one (decision 0296).
export const apart = (
  b: Boss,
  inWorks: (t: DeviceTask) => boolean,
  online: (device: string) => boolean,
): Boss => onlyThose(b, (t) => !inWorks(t), online);

export const within = (
  b: Boss,
  its: (t: DeviceTask) => boolean,
  online: (device: string) => boolean,
): Boss => ({
  ...onlyThose(b, (t) => !bossy(t) && its(t), online, false),
  talks: [],
});
