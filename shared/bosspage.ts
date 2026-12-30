import type { DeviceCategories } from './bosses';
import { ownMachines } from './devices';
import { betweenBosses, styles } from './hub';
import type { ListedProject } from './projects';
import { placeKey, type SameProject } from './sameproject';
import { type DeviceTask, taskOf } from './state';
import type {
  AutoStart,
  Category,
  Device,
  Event,
  ModelLimit,
  ReachMode,
  StartBossRequest,
} from './types';
import { belongs, byAddress } from './where';

// The page of the bosses: one for each kind of business, the same on all of the user's computers and servers (decision
// 0213). What each device has of its own, such as its projects, is put together here.

export type OwnDevice = {
  // How this client asks it: '' is the desktop app's own.
  at: string;
  // What the other devices call it; '' before anyone signed in.
  id: string;
  name: string;
  // The name as a list of them says it, which may point out the one the user is at.
  label: string;
  online: boolean;
  // It stays on: a server, not a computer that sleeps.
  server: boolean;
  d: Device;
};

export const ownDevices = (devices: Device[], here: string): OwnDevice[] =>
  ownMachines(devices).map((d) => ({
    at: d.local ? '' : d.info.device_id,
    id: d.info.device_id ?? '',
    name: d.info.name,
    label: d.local ? `${d.info.name}${here}` : d.info.name,
    online: d.online,
    server: d.kind === 'server',
    d,
  }));

// queueSwitch is the user's own switch for what waits for room (decision 0270).
export const queueSwitch = {
  label: '排着队的，有空位就开始',
  desc: '已经派了、因为满了没开始的。夜里也照常，只是不打扰你',
};

const knows = (list: Category[] | undefined): boolean =>
  !!list?.some((c) => c.bosses);

// readFrom is the device the page reads and writes what all share on: this one, else the first online that knows there
// is one boss for all.
export const readFrom = (
  own: OwnDevice[],
  categories: DeviceCategories,
): OwnDevice | undefined => {
  const on = own.filter((o) => o.online);
  return on.find((o) => knows(categories[o.at])) ?? on[0];
};

const of = (
  categories: DeviceCategories,
  at: string,
  id: string,
): Category | undefined => categories[at]?.find((c) => c.id === id);

export type Standing =
  // Not started yet.
  | { is: 'none' }
  // More than one until the user picks (decision 0213).
  | { is: 'several' }
  | { is: 'works' | 'offline'; home: OwnDevice; task: string }
  // The device it lived on is no longer the user's.
  | { is: 'lost' };

export function standing(
  c: Category,
  own: OwnDevice[],
  read: OwnDevice,
): Standing {
  if ((c.bosses?.length ?? 0) > 1) return { is: 'several' };
  if (!c.boss_task_id) return { is: 'none' };
  const id = c.home_device_id ?? read.id;
  const home = own.find((o) => o.id === id);
  if (!home) return { is: 'lost' };
  return {
    is: home.online ? 'works' : 'offline',
    home,
    task: c.boss_task_id,
  };
}

// standingText is the card's headline and the line below it.
export function standingText(
  c: Category,
  s: Standing,
  going: number,
): { title: string; text: string; warn: boolean } {
  const name = c.ways.name;
  switch (s.is) {
    case 'none':
      return {
        title: `${name}还没开始工作`,
        text: '你跟它说要做什么，它拆开派给几个 Agent，做完一起检查，再告诉你可以测了。启动一次就行，之后你在任何一台设备上都能找它。选一台一直开着的给它住。',
        warn: false,
      };
    case 'several':
      return {
        title: `有 ${c.bosses?.length ?? 2} 个${name}在工作，留哪一个？`,
        text: '以前每台设备各有一个总管，设置也各是各的。现在所有设备共用一个，选一个接着用，它的设置会用到所有设备。',
        warn: false,
      };
    case 'works':
      return {
        title: `${name}在工作`,
        text: `你在任何一台设备上都能找它，手机也行。它住在“${s.home.name}”，那台要开着。`,
        warn: false,
      };
    case 'offline':
      return {
        title: `${s.home.name} 离线，暂时找不到${name}`,
        text: `${going ? `派出去的 ${going} 件照常做，结果先存着，等它上线再告诉${name}。` : '等它上线就能接着说。'}着急的话，换一台接手。`,
        warn: true,
      };
    case 'lost':
      return {
        title: `${name}住的设备已经不在了`,
        text: '那台设备退出了你的账号。换一台接手，设置、你的要求和记忆都还在。',
        warn: true,
      };
  }
}

export type Home = {
  own: OwnDevice;
  // Why it cannot be picked, or ''.
  no: string;
  note: string;
};

const loggedIn = (o: OwnDevice) =>
  !!o.d.info.agents?.some(
    (a) => a.kind === 'claude-code' && a.installed && a.logged_in,
  );

// homes are the devices a boss can live on, and which of them to begin with: one that stays on, can do the work and has
// a Claude Code that is signed in; else this one.
export function homes(p: {
  c: Category;
  own: OwnDevice[];
  read: OwnDevice;
  categories: DeviceCategories;
  now?: OwnDevice;
}): { list: Home[]; pick: string } {
  const list = p.own.map((own): Home => {
    const no = !own.online
      ? '不在线'
      : !does(p.c, own.id)
        ? '没有打开“能干活”'
        : p.categories[own.at] && !knows(p.categories[own.at])
          ? '需要更新 Rift'
          : '';
    const note = no
      ? `不能选：${no}`
      : own === p.now
        ? '现在就在这台。选它就是只换一段新对话'
        : own.server
          ? '服务器，一直开着'
          : '在线。睡眠或关机时找不到它';
    return { own, no, note };
  });
  const can = list.filter((h) => !h.no).map((h) => h.own);
  const other = can.filter((o) => o !== p.now);
  const pick =
    other.find((o) => o.server && loggedIn(o)) ??
    (p.now ? other.find((o) => o.server) : undefined) ??
    can.find((o) => o === p.read) ??
    can[0];
  return { list, pick: pick?.at ?? '' };
}

export const sleepNote = (name: string) =>
  `这台电脑睡眠或关机时，就找不到${name}了。`;

// startRequest is what to start a boss with: the model the user picked, or, on another device, that of the one before,
// which that device does not know.
export function startRequest(
  pick: { provider_id: string; model: string } | undefined,
  old: DeviceTask | undefined,
  there: boolean,
): StartBossRequest {
  const model = pick ?? old;
  return {
    ...(there ? { fresh: true } : {}),
    ...(model?.provider_id ? { provider_id: model.provider_id } : {}),
    ...(model?.model ? { model: model.model } : {}),
    ...(!pick && old?.effort ? { effort: old.effort } : {}),
  };
}

export type Living = {
  task: string;
  own?: OwnDevice;
  at: string;
  note: string;
};

// living are the bosses to choose from while there are several.
export function living(
  c: Category,
  own: OwnDevice[],
  tasks: Record<string, DeviceTask>,
  ago: (iso: string) => string,
): Living[] {
  return (c.bosses ?? []).map((b) => {
    const o = own.find((x) => x.id === b.device_id);
    const t = o && taskOf(tasks, o.at, b.task_id);
    return {
      task: b.task_id,
      own: o,
      at: `${o?.name ?? '一台已经不在的设备'} 上的${b.ways.name}`,
      note: [
        t ? `${ago(t.active_at || t.updated_at)}聊过` : '',
        o && !o.online ? '离线' : '',
        styles[b.ways.style]?.name,
        b.ways.wishes.length ? `${b.ways.wishes.length} 条要求` : '没写要求',
      ]
        .filter(Boolean)
        .join(' · '),
    };
  });
}

// within is whether all that to may use, l allows as well (decision 0268).
const within = (to: ModelLimit | undefined, l: ModelLimit | undefined) =>
  !l?.on ||
  (!!to?.on &&
    to.sources.every((a) =>
      l.sources.some(
        (x) =>
          x.source === a.source && (!x.host || !a.host || x.host === a.host),
      ),
    ));

const alike = (a: string[] = [], b: string[] = []): boolean =>
  a.length === b.length && a.every((x) => b.includes(x));

// reaches is what happens now before the boss of c writes to that of to (decision 0214).
export function reaches(c: Category, to: Category): ReachMode {
  const said = c.reach?.[to.id];
  if (!said)
    return alike(c.devices, to.devices) && within(to.models, c.models)
      ? 'free'
      : 'ask';
  if (said.mode !== 'free') return said.mode;
  if (
    !within(to.models, c.models) &&
    !(said.models && within(to.models, said.models))
  )
    return 'ask';
  const now = to.devices ?? [];
  return said.devices.length === 0 ||
    (now.length > 0 && now.every((d) => said.devices.includes(d)))
    ? 'free'
    : 'ask';
}

// newPlaces says which devices what c's boss writes to that of to would get to for the first time; '' for none.
export function newPlaces(
  c: Category,
  to: Category,
  name: (device: string) => string,
): string {
  if (!c.devices?.length) return '';
  if (!to.devices?.length)
    return `${to.ways.name}不限设备，${c.ways.name}只在 ${c.devices.map(name).join('、')} 上做`;
  const more = to.devices.filter((d) => !c.devices?.includes(d));
  return more.length
    ? `${to.ways.name}能用 ${more.map(name).join('、')}，${c.ways.name}不能`
    : '';
}

export const reachModes: Record<ReachMode, string> = {
  ask: '每次问我',
  free: '不用问',
  never: '不许发',
};

// newModels says that what c's boss writes to that of to may get to models it may not use itself; '' for none.
export const newModels = (c: Category, to: Category): string =>
  within(to.models, c.models)
    ? ''
    : `${to.ways.name}能用的模型，有的不在${c.ways.name}的名单里`;

// reachNote is the line below one direction in settings.
export function reachNote(
  c: Category,
  to: Category,
  name: (device: string) => string,
): string {
  const more = newPlaces(c, to, name);
  const models = newModels(c, to);
  if (c.reach?.[to.id]?.mode === 'free' && reaches(c, to) === 'ask')
    return `${to.ways.name}能用的${models ? '模型' : '设备'}变多了，所以重新问你`;
  if (models) return `${models}。发过去，内容可能会到那里`;
  return more ? `${more}。发过去，内容就到了那里` : '两边能用的设备一样';
}

// The words one boss wants to send to another, as the user is asked about them.
export type Letter = {
  from: Category;
  to: Category;
  note: string;
  warn: boolean;
};

// letterOf is what the approval of such a call is about; undefined when that is not known here.
export function letterOf(
  ask: Event,
  boss: Category | undefined,
  all: Category[] | undefined,
  name: (device: string) => string,
): Letter | undefined {
  const called = ask.input?.to;
  const to = all?.find((c) => !c.off && c.ways.name === called);
  if (!betweenBosses(ask.tool) || !boss || !to) return undefined;
  const more = newPlaces(boss, to, name);
  const models = newModels(boss, to);
  return {
    from: boss,
    to,
    warn: !!more || !!models,
    note:
      [
        more && `${more}。同意后，这段话会到那里。`,
        models && `${models}。同意后，这段话可能会发给它们。`,
      ]
        .filter(Boolean)
        .join('') || `同意后，${to.ways.name}会看到这段话。`,
  };
}

export type HeldProject = {
  own: OwnDevice;
  path: string;
  // What it belongs to on its device, also a boss the user does without, whose limits still hold; undefined for none.
  category?: Category;
  // Whose bosses look after it as well.
  also: Category[];
};

export type ProjectRow = {
  key: string;
  name: string;
  places: HeldProject[];
  // Only the address of its repository puts it here, on every device it is on.
  auto: boolean;
  // The bosses that look after it besides the one it belongs to.
  with: string[];
  // A device it is on is offline, so where it belongs cannot be changed there.
  away: boolean;
};

// projectRows puts the projects of all devices together, one row for what is the same project; pick says which belong
// in the list.
export function projectRows(p: {
  own: OwnDevice[];
  categories: DeviceCategories;
  projects: Record<string, ListedProject[] | undefined>;
  same: Map<string, SameProject>;
  // The boss it belongs to, if any, and those that look after it as well.
  pick: (c: Category | undefined, also: Category[]) => boolean;
}): ProjectRow[] {
  const rows = new Map<string, ProjectRow>();
  for (const own of p.own) {
    const list = p.categories[own.at];
    // Where they belong is not known before that device was online once.
    if (!list) continue;
    for (const project of p.projects[own.at] ?? []) {
      const category = list.find((c) => belongs(c, project.path));
      const boss = category?.off ? undefined : category;
      const also = list.filter(
        (c) => !c.off && c !== category && c.also?.includes(project.path),
      );
      if (!p.pick(boss, also)) continue;
      const same = p.same.get(placeKey(own.at, project.path));
      const key = `${same?.key ?? placeKey(own.at, project.path)}\n${boss?.id ?? ''}`;
      const row = rows.get(key) ?? {
        key,
        name: same?.name ?? project.name,
        places: [],
        auto: true,
        with: [],
        away: false,
      };
      row.places.push({ own, path: project.path, category, also });
      row.with = [...new Set([...row.with, ...also.map((c) => c.ways.name)])];
      row.auto &&= !!boss && byAddress(boss, project.path);
      row.away ||= !own.online;
      rows.set(key, row);
    }
  }
  return [...rows.values()].sort(
    (a, b) => a.name.localeCompare(b.name) || (a.key < b.key ? -1 : 1),
  );
}

// held is whether the boss of c looks after a project, belonging to it or not.
export const held =
  (c: Category) =>
  (boss: Category | undefined, also: Category[]): boolean =>
    boss?.id === c.id || also.some((x) => x.id === c.id);

// joint is whether c only looks after a row of its own list as well.
export const joint = (r: ProjectRow, c: Category): boolean =>
  r.places[0]?.category?.id !== c.id;

// withText says who else looks after a project in the list of c.
export function withText(r: ProjectRow, c: Category): string {
  const main = r.places[0]?.category;
  const rest = r.with.filter((n) => n !== c.ways.name);
  if (!joint(r, c)) return rest.length ? `和${rest.join('、')}一起负责` : '';
  return [
    main && !main.off ? `主要归${main.ways.name}` : '没有主要负责的',
    rest.length ? `和${rest.join('、')}一起负责` : '一起负责',
  ].join('，');
}

// unseen names the devices whose projects are not known, for being offline.
export const unseen = (
  own: OwnDevice[],
  categories: DeviceCategories,
): string[] =>
  own.filter((o) => !o.online && !categories[o.at]).map((o) => o.name);

// does is whether the work of c may be done on a device.
export const does = (c: Category, id: string): boolean =>
  !c.devices?.length || c.devices.includes(id);

export type DeviceRow = {
  own: OwnDevice | undefined;
  id: string;
  name: string;
  note: string;
  on: boolean;
  // Why that cannot be changed, or ''.
  fixed: string;
  // Whether it begins work by itself; absent where it cannot.
  auto?: AutoStart;
};

// deviceRows are the devices with whether they do the work of c. rows are the projects of c.
export function deviceRows(p: {
  c: Category;
  own: OwnDevice[];
  categories: DeviceCategories;
  rows: ProjectRow[];
}): DeviceRow[] {
  const { c } = p;
  const lives = new Set(
    c.bosses?.length
      ? c.bosses.map((b) => b.device_id)
      : c.boss_task_id
        ? [c.home_device_id]
        : [],
  );
  const gone = (c.devices ?? []).filter(
    (id) => !p.own.some((o) => o.id === id),
  );
  const only = (id: string) => c.devices?.length === 1 && c.devices[0] === id;
  const row = (id: string, own?: OwnDevice): DeviceRow => {
    const on = does(c, id);
    const n = p.rows.filter((r) => r.places.some((x) => x.own === own)).length;
    const home = !!own && lives.has(id);
    const there = own && of(p.categories, own.at, c.id);
    return {
      own,
      id,
      name: own?.label ?? '一台已经不在的设备',
      on,
      note: [
        home && `${c.ways.name}住在这台`,
        !on && `不做${c.ways.name}的事`,
        !on &&
          c.models?.on &&
          own &&
          !own.d.info.model_limits &&
          'Rift 太旧，不认识模型名单，更新后才能打开',
        on && n > 0 && `${n} 个项目`,
        own && !own.online && '离线',
      ]
        .filter(Boolean)
        .join(' · '),
      fixed: !on
        ? ''
        : home
          ? `${c.ways.name}住在这台，先让它换到别的设备`
          : only(id)
            ? '至少要留一台'
            : '',
      ...(on && there?.auto ? { auto: there.auto } : {}),
    };
  };
  return [...p.own.map((o) => row(o.id, o)), ...gone.map((id) => row(id))];
}

// withDevice is the devices of c once one of them is switched on or off: with none named it is all there are.
export function withDevice(
  c: Category,
  own: OwnDevice[],
  id: string,
  on: boolean,
): string[] {
  const now = c.devices?.length ? c.devices : own.map((o) => o.id);
  return on ? [...new Set([...now, id])] : now.filter((x) => x !== id);
}

// stopText is what doing without a boss comes to; rows are its projects.
export function stopText(
  c: Category,
  own: OwnDevice[],
  rows: ProjectRow[],
): { title: string; body: string; keeps: { title: string; note: string }[] } {
  const name = c.ways.name;
  const only = (c.devices ?? []).map(
    (id) => own.find((o) => o.id === id)?.name ?? '一台已经不在的设备',
  );
  return {
    title: `不用${name}了？`,
    body: `${name}和单独聊过的都归档，不再出现在左侧和“新建”里，“空闲时自己找活干”也关掉。已经派出去的照常做完，结果直接告诉你。`,
    keeps: [
      ...(rows.length
        ? [
            {
              title: `${rows.length} 个项目变成没有总管`,
              note: '可以再归给别的总管',
            },
          ]
        : []),
      ...(only.length
        ? [
            {
              title: `“只能在 ${only.join('、')} 上做”仍然算数`,
              note: '这些项目不会因此能在别的设备上做',
            },
          ]
        : []),
      { title: '记忆、做法、你的要求都留着', note: '以后可以再请它回来' },
    ],
  };
}

export const pageText = {
  stop: '对话归档，它不再出现。项目、记忆和“只能在哪些设备上做”都留着，以后能再请回来',
  tooOld: '更新这台设备上的 Rift 后才能停用总管',
  joinTooOld: '更新这台设备上的 Rift 后，才能让几个总管一起负责',
  lead: '每个总管管一摊事，你的电脑和服务器共用。在哪台上改，其他的都跟着变。',
  devices: (c: Category) =>
    `不在这里面的设备，Agent 不做${c.ways.name}的事，模型请求和记忆也不经过它`,
  anyNew: '以后新加的设备',
  anyNewNote: '打开就是不限设备，上面的也会全部打开',
  auto: '空闲时自己找活干',
  autoNote:
    '“空闲时自己找活干”只做“接下来”里普通的事，重大的仍等你批准，权限最高是“自动”。每台单独定，因为花的是那台设备上的额度。',
  free: (n: number) => `还有 ${n} 个项目没有总管`,
  freeNote: '没有总管的项目，哪个总管都看不到',
  repos: (c: Category) =>
    `仓库地址这样开头的，在哪台设备上都自动归${c.ways.name}：`,
  move: '设置、你的要求和记忆都跟着走。它会开始一段新对话，原来的归档。已经派出去的照常做，新的查得到。',
  end: '不管怎么设置，它都不能替你批准，也看不到别的总管的任务和记忆。',
};
