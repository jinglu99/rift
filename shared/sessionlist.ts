import { byBoss, bossy, underBosses } from './bosses';
import { isCut, notDone, remindsOf } from './cutoff';
import {
  type Place,
  placeKey,
  projectOf as projectName,
  type SameProject,
  taskDir,
} from './sameproject';
import { agentShort } from './format';
import { isUnseen, lastOpened, type Seen } from './seen';
import { activeAt, type DeviceTask, onlyBackground } from './state';

export type Grouping = 'project' | 'device' | 'none';
export type Sorting = 'activity' | 'created' | 'name';
export type ListView = { group: Grouping; sort: Sorting };
export const defaultView: ListView = { group: 'project', sort: 'activity' };

export const groupings: Record<Grouping, string> = {
  project: '按项目',
  device: '按设备',
  none: '不分组',
};
export const sortings: Record<Sorting, string> = {
  activity: '最近活动',
  created: '创建时间',
  name: '名称',
};
export const viewLabel = (v: ListView) =>
  `${groupings[v.group]} · ${sortings[v.sort]}`;

// asView takes a stored view, or the default for whatever in it is not known.
export function asView(stored: unknown): ListView {
  const v = (stored ?? {}) as Partial<ListView>;
  return {
    group: v.group && v.group in groupings ? v.group : defaultView.group,
    sort: v.sort && v.sort in sortings ? v.sort : defaultView.sort,
  };
}

export const CHATS = '对话';
export const BOSSES = '总管';

// How many hours a task can stay among the recent ones after the user last had it open (decision 0190).
export const recentChoices: readonly (readonly [number, string])[] = [
  [0.5, '30 分钟'],
  [2, '2 小时'],
  [8, '8 小时'],
  [24, '1 天'],
  [72, '3 天'],
  [168, '7 天'],
];

// asRecentHours takes the stored choice, or the default for anything else.
export const asRecentHours = (stored: unknown): number =>
  recentChoices.find(([hours]) => hours === stored)?.[0] ?? 2;

export const recentLabel = '“最近”保留多久';
export const recentDesc =
  '看过的任务超过这个时间没再打开，就从“最近”里移走，在它的项目里还能找到。置顶的和没看过的一直留着。';

// A task in the list. project and device ('' is this one) are given only where the list around it does not say so.
export type Row<T extends DeviceTask = DeviceTask> = {
  task: T;
  project?: string;
  device?: string;
  offline: boolean;
  // The boss that gave it away.
  boss?: string;
  // What is around it says more: its branch, the agent and the boss go without saying.
  brief?: boolean;
  // When it was last active, or created if the list goes by that.
  time: string;
};

export type Section<T extends DeviceTask = DeviceTask> = {
  key: string;
  kind: 'chats' | 'bosses' | 'project' | 'device' | 'day';
  // Empty for the one section of a list that has none.
  name: string;
  // The folders of a project that show here.
  places?: Place[];
  // Its device, for kind device.
  device?: string;
  // The devices its rows are on, for a head to name; empty when there is nothing to tell apart.
  devices: string[];
  rows: Row<T>[];
  // How many rows are left out of rows, and how many there are with them.
  more: number;
  total: number;
  // Whether any of them ended and was not looked at yet, and whether one of those left out did.
  unseen?: boolean;
  moreUnseen?: boolean;
  // What bosses gave away in it, which is behind a line of its own and in none of the numbers above (decision 0293).
  given?: Given<T>;
};

export type Given<T extends DeviceTask = DeviceTask> = {
  // All of them, also those that wait for the user and are on top.
  tasks: T[];
  // Those that show once it is open, and how many that leaves out.
  rows: Row<T>[];
  more: number;
  unseen: boolean;
};

// givenKey is what a group's line for those is expanded by.
export const givenKey = (section: string) => `given:${section}`;

// allRows are the rows of a group together with those behind that line.
export const allRows = <T extends DeviceTask>(s: Section<T>): Row<T>[] => [
  ...s.rows,
  ...(s.given?.rows ?? []),
];

export type SessionList<T extends DeviceTask = DeviceTask> = {
  waiting: Row<T>[];
  // What was cut off at its work and is to be brought up, the last one first. They are in their groups as well.
  cut: Row<T>[];
  pinned: Row<T>[];
  // What agents are at now, what came to an end and was not looked at yet, and what was open a short while ago; the last
  // active first (decision 0150).
  recent: Row<T>[];
  sections: Section<T>[];
};

export type ListInput<T extends DeviceTask> = {
  tasks: T[];
  archived: boolean;
  view: ListView;
  // Show only this device.
  device?: string;
  // The user's own id.
  me: string;
  online: (device: string) => boolean;
  // From sameProjects, by placeKey.
  same: Map<string, SameProject>;
  // Projects not to show, by placeKey.
  hidden: ReadonlySet<string>;
  // The account's devices that can run tasks, in the order to show them.
  order: string[];
  deviceName: (device: string) => string;
  // Sections that show all their rows, by key.
  expanded: ReadonlySet<string>;
  // The task on screen, by key.
  open?: string | null;
  // How many rows a section shows at first.
  limit: number;
  // From recentChoices.
  recentHours: number;
  // What the user has looked at; without it nothing is unseen.
  seen?: Seen;
  // Groups also hold what waits for the user, for a client that shows a group by itself (decision 0148).
  whole?: boolean;
  now: Date;
};

const mine = (t: DeviceTask, me: string) =>
  !t.created_by || t.created_by === me;

// needsYou: somebody else's task waits for them, and one on a device that is offline cannot be answered now.
export function needsYou(
  t: DeviceTask,
  me: string,
  online: (device: string) => boolean,
): boolean {
  return t.status === 'waiting' && mine(t, me) && online(t.device);
}

// asksToGoOn: it was cut off, and its device is there to have it go on.
export const asksToGoOn = (
  t: DeviceTask,
  me: string,
  online: (device: string) => boolean,
): boolean => remindsOf(t) && mine(t, me) && online(t.device);

export const isPinned = (t: DeviceTask, me: string) =>
  !!t.pinned_at && mine(t, me);

// rowNote is what a row says about its task's state, or ''.
export function rowNote(t: DeviceTask, me: string, offline: boolean): string {
  switch (t.status) {
    // What it was doing when last seen is not news any more.
    case 'waiting':
      return offline
        ? ''
        : `等${mine(t, me) ? '你' : t.created_by_name || '对方'}批准`;
    case 'running':
      return offline ? '' : agentShort[t.agent];
    case 'error':
      return t.last_error;
    case 'interrupted':
      return isCut(t) ? notDone : '已中断';
    default:
      return onlyBackground(t) && !offline ? '后台运行中' : '';
  }
}

// Chinese goes by pinyin where the platform can, else by character: a phone's engine may come without Intl.
const collator =
  typeof globalThis.Intl?.Collator === 'function'
    ? new Intl.Collator('zh-Hans-CN', { numeric: true })
    : undefined;
export const byName = (a: string, b: string) =>
  collator ? collator.compare(a, b) : a < b ? -1 : a > b ? 1 : 0;

const newest = (a: string, b: string) => Date.parse(b) - Date.parse(a);

// sessionList lays the tasks out as every client shows them (decisions 0130, 0161): what needs you, and the others in
// groups; what you pinned and what is recent only leads to tasks that are in their groups as well.
export function sessionList<T extends DeviceTask>(
  p: ListInput<T>,
): SessionList<T> {
  const { view, me, online } = p;
  const time = (t: T) => (view.sort === 'created' ? t.created_at : activeAt(t));
  const sorted = p.tasks
    .filter(
      (t) =>
        !!t.archived === p.archived &&
        (p.device === undefined || t.device === p.device),
    )
    .sort(
      (a, b) =>
        (view.sort === 'name' ? byName(a.title, b.title) : 0) ||
        newest(time(a), time(b)) ||
        newest(a.created_at, b.created_at) ||
        (a.key < b.key ? -1 : 1),
    );
  const rank = (d: string) => {
    const i = p.order.indexOf(d);
    return i < 0 ? p.order.length : i;
  };
  const same = (t: T) => p.same.get(placeKey(t.device, taskDir(t)));
  const projectOf = (t: T) =>
    bossy(t) ? BOSSES : t.chat ? CHATS : projectName(t, p.same);
  const boss = byBoss(p.tasks);
  // The archive, and a list by time alone, show all that was done as it was.
  const gives: ReadonlyMap<string, string> =
    p.archived || view.group === 'none' ? new Map() : underBosses(p.tasks);
  const manyDevices = p.device === undefined && p.order.length > 1;
  const row = (
    t: T,
    show: { project?: boolean; device?: boolean },
  ): Row<T> => ({
    task: t,
    ...(show.project ? { project: projectOf(t) } : {}),
    ...(show.device && manyDevices ? { device: t.device } : {}),
    offline: !online(t.device),
    ...(boss.has(t.key) ? { boss: boss.get(t.key) } : {}),
    time: time(t),
  });
  const both = { project: true, device: true };

  const waiting = p.archived
    ? []
    : sorted.filter((t) => needsYou(t, me, online));
  const cut = p.archived ? [] : sorted.filter((t) => asksToGoOn(t, me, online));
  const pinned = p.archived
    ? []
    : sorted.filter((t) => isPinned(t, me) && !waiting.includes(t));
  const top = new Set(p.whole ? [] : waiting);
  const kept = sorted.filter(
    (t) =>
      // Bosses and the talks with them have a place of their own, until they are archived.
      (p.archived || !bossy(t)) &&
      (t.chat || bossy(t) || !p.hidden.has(placeKey(t.device, taskDir(t)))),
  );
  const rest = kept.filter((t) => !top.has(t));

  const stays = (t: T) =>
    t.key === p.open || (t.status === 'running' && online(t.device));
  // all are the tasks that belong in it, tasks those of them that are not on top.
  const section = (
    s: Pick<Section<T>, 'key' | 'kind' | 'name' | 'places' | 'device'>,
    { tasks: below, all }: { tasks: T[]; all: T[] },
    show: { project?: boolean; device?: boolean },
    limit = p.limit,
  ): Section<T> => {
    const tasks = below.filter((t) => !gives.has(t.key));
    const gave = all.filter((t) => gives.has(t.key));
    const first = p.expanded.has(givenKey(s.key))
      ? gave
      : gave.filter((t, i) => i < limit || t.key === p.open);
    const given: Given<T> | undefined = gave.length
      ? {
          tasks: gave,
          rows: first.map((t) => ({ ...row(t, show), brief: true })),
          more: gave.length - first.length,
          unseen: gave.some((t) => isUnseen(t, me, p.seen)),
        }
      : undefined;
    const shown = p.expanded.has(s.key)
      ? tasks
      : tasks.filter((t, i) => i < limit || stays(t));
    const fresh = tasks.filter((t) => isUnseen(t, me, p.seen));
    return {
      ...s,
      ...(fresh.length || given?.unseen ? { unseen: true } : {}),
      ...(fresh.some((t) => !shown.includes(t)) ? { moreUnseen: true } : {}),
      devices: manyDevices
        ? [...new Set((below.length ? below : all).map((t) => t.device))].sort(
            (a, b) => rank(a) - rank(b),
          )
        : [],
      rows: shown.map((t) => row(t, show)),
      more: tasks.length - shown.length,
      total: tasks.length,
      ...(given ? { given } : {}),
    };
  };

  // by puts the tasks into groups, those with the first task first. A group whose tasks are all on top still has its
  // head: that is where a project's menu is.
  const by = <K>(key: (t: T) => K) => {
    const out = new Map<K, { tasks: T[]; all: T[] }>();
    for (const t of kept) {
      const g = out.get(key(t)) ?? { tasks: [], all: [] };
      g.all.push(t);
      if (!top.has(t)) g.tasks.push(t);
      out.set(key(t), g);
    }
    const first = (g: { tasks: T[]; all: T[] }) =>
      kept.indexOf(g.tasks[0] ?? g.all[0]);
    return [...out].sort(([, a], [, b]) => first(a) - first(b));
  };
  const onMany = (tasks: T[]) => new Set(tasks.map((t) => t.device)).size > 1;

  const sections = (): Section<T>[] => {
    if (view.group === 'none') {
      if (view.sort === 'name')
        return rest.length
          ? [
              section(
                { key: 'all', kind: 'day', name: '' },
                { tasks: rest, all: rest },
                both,
                Infinity,
              ),
            ]
          : [];
      return by((t) => day(time(t), p.now))
        .filter(([, g]) => g.tasks.length)
        .map(([d, g]) =>
          section(
            { key: `day:${d}`, kind: 'day', name: days[d] },
            g,
            both,
            Infinity,
          ),
        );
    }
    if (view.group === 'device') {
      return by((t) => t.device)
        .sort(([a], [b]) => rank(a) - rank(b) || byName(a, b))
        .map(([device, g]) =>
          section(
            {
              key: `dev:${device}`,
              kind: 'device',
              name: p.deviceName(device),
              device,
            },
            g,
            { project: true },
          ),
        );
    }
    const groups = by((t) =>
      bossy(t) ? 'bosses' : t.chat ? '' : (same(t)?.key ?? taskDir(t)),
    );
    const chats = groups.find(([key]) => key === '')?.[1];
    const bosses = groups.find(([key]) => key === 'bosses')?.[1];
    const projects = groups
      .filter(([key]) => key !== '' && key !== 'bosses')
      .map(([key, g]) => ({ key, ...g, name: projectOf(g.all[0]) }));
    if (view.sort === 'name') projects.sort((a, b) => byName(a.name, b.name));
    return [
      ...(bosses?.tasks.length
        ? [
            section({ key: 'bosses', kind: 'bosses', name: BOSSES }, bosses, {
              device: onMany(bosses.tasks),
            }),
          ]
        : []),
      ...(chats?.tasks.length
        ? [
            section({ key: 'chats', kind: 'chats', name: CHATS }, chats, {
              device: onMany(chats.tasks),
            }),
          ]
        : []),
      ...projects.map(({ key, name, tasks, all }) =>
        section(
          {
            key,
            kind: 'project',
            name,
            places: same(all[0])?.places.filter(
              (x) =>
                !p.hidden.has(placeKey(x.device, x.path)) &&
                (p.device === undefined || x.device === p.device),
            ),
          },
          { tasks, all },
          { device: onMany(tasks) },
        ),
      ),
    ];
  };

  return {
    waiting: waiting
      .sort((a, b) => newest(a.updated_at, b.updated_at))
      .map((t) => row(t, both)),
    cut: cut
      .sort((a, b) => newest(a.cut_off?.at ?? '', b.cut_off?.at ?? ''))
      .map((t) => row(t, both)),
    pinned: pinned
      .sort((a, b) => newest(a.pinned_at ?? '', b.pinned_at ?? ''))
      .map((t) => row(t, both)),
    recent: sorted
      .filter((t) =>
        // These are under their boss already.
        bossy(t) || boss.has(t.key)
          ? false
          : t.status === 'running'
            ? online(t.device)
            : t.status !== 'waiting' &&
              (isUnseen(t, me, p.seen) ||
                p.now.getTime() - lastOpened(t, me, p.seen) <
                  p.recentHours * 60 * 60 * 1000),
      )
      .sort((a, b) => newest(activeAt(a), activeAt(b)))
      .map((t) => row(t, both)),
    sections: sections(),
  };
}

const days = ['今天', '昨天', '更早'];

// day is 0 for today, 1 for yesterday, 2 for longer ago, by the calendar here.
function day(iso: string, now: Date): number {
  const t = Date.parse(iso);
  const start = (back: number) =>
    new Date(now.getFullYear(), now.getMonth(), now.getDate() - back).getTime();
  return t >= start(0) ? 0 : t >= start(1) ? 1 : 2;
}
