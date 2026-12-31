import { type EnvDevice, envVarRows } from './envvars';
import { clockTime } from './format';
import type {
  Device,
  LegacyProject,
  Memory,
  MemoryChange,
  MemoryDevice,
  MemoryPlan,
  MemoryPlanDevice,
  MemoryPlanProject,
  MemoryScopeView,
  MemoryWhy,
} from './types';

export const memoryLead =
  'Agent 会记住你的习惯和项目背景，之后的任务都能用。它在对话里记下、改动或删除什么，都会显示出来，可以撤销。';

export const userScope = 'user';

// Limits of internal/memory.
export const maxTitle = 60;
export const maxSummary = 150;
export const maxBody = 8000;

// MemoryAt is the page of the memory settings: the list, one scope, one memory of it ('new' writes one), or what Claude
// Code remembered before. on is the device looked at, '' for this one.
export type MemoryAt = {
  on: string;
  scope?: string;
  memory?: string;
  legacy?: boolean;
  // Where the memories of projects go once they are shared.
  plan?: boolean;
};

// scopeName is what a scope is called: the project's name, or the repository's when this device does not have it.
export function scopeName(v: { scope: string; name?: string }): string {
  if (v.scope === userScope) return '我的偏好';
  if (v.name) return v.name;
  const [repo, dir] = v.scope.replace(/^(repo|dir):/, '').split('#');
  const last = repo.split('/').pop() || repo;
  return dir ? `${last}/${dir}` : last;
}

// projectScopes are the scopes of projects worth a row: those that hold something or are shared, by name.
export const projectScopes = (views: MemoryScopeView[]) =>
  views
    .filter(
      (v) =>
        v.scope !== userScope &&
        !ofCategory(v) &&
        (v.count > 0 || v.devices.length > 1),
    )
    .sort(byName);

// bossScopes are what bosses remember of what they are in charge of, likewise.
export const bossScopes = (views: MemoryScopeView[]) =>
  views.filter((v) => ofCategory(v) && v.count > 0).sort(byName);

const byName = (a: MemoryScopeView, b: MemoryScopeView) =>
  scopeName(a).localeCompare(scopeName(b), 'zh');

// Which devices have them, under the names of the groups.
export const groupNote = {
  user: '存到你选的设备',
  boss: '在这位总管能用的设备上自动共用',
  project: '在有这个项目的设备上自动共用，归总管管的还要总管能用',
};

// memoryRows are the devices memories may go to: the account's own computers and servers, this one first.
export const memoryRows = (devices: Device[]): EnvDevice[] =>
  envVarRows(devices);

// memoryDeviceText is what to say beside a device's name; '' when it has everything.
export function memoryDeviceText(d: MemoryDevice, online: boolean): string {
  switch (d.state) {
    case 'waiting':
      return online ? '正在同步' : '上线后送达';
    case 'removing':
      return online ? '正在移除' : '上线后移除';
    case 'unmerged':
      return d.count
        ? `那台已有 ${d.count} 条，等你决定是否合并`
        : '等你决定是否合并';
    case 'outdated':
      return '需要更新 Rift';
    case 'absent':
      return '现在不在账号里';
    case 'outside':
      return '这台不干总管的活，已停止传送';
    default:
      return '';
  }
}

export const memoryDeviceDot = (d: MemoryDevice): '' | 'wait' | 'warn' =>
  d.state === 'unmerged' || d.state === 'outdated' || d.state === 'outside'
    ? 'warn'
    : d.state === 'waiting' || d.state === 'removing' || d.state === 'absent'
      ? 'wait'
      : '';

// shareRows are the devices to tick for a scope: the account's, and those that share it but are not in the account now.
export const shareRows = (
  rows: EnvDevice[],
  v: MemoryScopeView,
): EnvDevice[] => [
  ...rows,
  ...v.devices
    .filter((d) => d.state === 'absent')
    .map((d) => ({ id: d.device_id, name: '另一台设备', online: false })),
];

// pickedDevices are those that share a scope, or are to: not the ones on their way out.
export const pickedDevices = (v: MemoryScopeView) =>
  v.devices.filter((d) => d.state !== 'removing').map((d) => d.device_id);

const listed = (names: string[]) => names.join('、');

// mergeText says what mixing the memories of these devices with the scope's would do.
export function mergeText(
  v: MemoryScopeView,
  unmerged: MemoryDevice[],
  known: (id: string) => string,
): { title: string; body: string[] } {
  const nameOf = (id: string) => known(id) || '另一台设备';
  const names = unmerged.map((d) => nameOf(d.device_id));
  const total = unmerged.reduce((n, d) => n + (d.count ?? 0), v.count);
  const theirs = unmerged
    .filter((d) => d.count)
    .map((d) => `${nameOf(d.device_id)} 有 ${d.count} 条`);
  const others = [...new Set(unmerged.flatMap((d) => d.others ?? []))].map(
    nameOf,
  );
  const body = [
    theirs.length
      ? `${scopeName(v)} 在两边各记过一些内容：这里有 ${v.count} 条，${listed(theirs)}。`
      : `${listed(names)} 已经和别的设备共享 ${scopeName(v)} 的记忆。`,
    `合并后每台都有全部 ${total} 条${others.length ? `，还会送到已经和它共享的 ${listed(others)}` : ''}。合并后不能自动拆开。`,
  ];
  return { title: `和 ${listed(names)} 上的记忆合并？`, body };
}

// agreedTo are the devices the user has seen in mergeText: agreeing covers these and no other.
export const agreedTo = (unmerged: MemoryDevice[]) => [
  ...new Set(unmerged.flatMap((d) => [d.device_id, ...(d.others ?? [])])),
];

// memoryBy is when and where a memory was last written.
export function memoryBy(
  m: Pick<Memory, 'updated_at' | 'by' | 'task_title'>,
  nameOf: (id: string) => string,
  now: Date,
): string {
  return [
    clockTime(m.updated_at, now),
    nameOf(m.by),
    m.task_title ? `任务“${m.task_title}”` : '',
  ]
    .filter(Boolean)
    .join(' · ');
}

export function searchMemories(list: Memory[], query: string): Memory[] {
  const words = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  return list.filter((m) => {
    const text = `${m.title}\n${m.summary}\n${m.body}`.toLowerCase();
    return words.every((w) => text.includes(w));
  });
}

// difference splits two texts at what they have in common at both ends: [before, only here, after] for each.
export function difference(
  a: string,
  b: string,
): [[string, string, string], [string, string, string]] {
  const x = [...a];
  const y = [...b];
  let start = 0;
  while (start < x.length && start < y.length && x[start] === y[start]) start++;
  let end = 0;
  while (
    end < x.length - start &&
    end < y.length - start &&
    x[x.length - 1 - end] === y[y.length - 1 - end]
  )
    end++;
  const cut = (s: string[]): [string, string, string] => [
    s.slice(0, start).join(''),
    s.slice(start, s.length - end).join(''),
    s.slice(s.length - end).join(''),
  ];
  return [cut(x), cut(y)];
}

// memoryProblem is why what was typed cannot be saved; '' when it can.
export function memoryProblem(m: {
  title: string;
  summary: string;
  body: string;
}): string {
  const n = (s: string) => [...s.trim()].length;
  if (!n(m.title)) return '请填写标题';
  if (n(m.title) > maxTitle) return `标题最长 ${maxTitle} 字`;
  if (n(m.summary) > maxSummary) return `摘要最长 ${maxSummary} 字`;
  if (n(m.body) > maxBody) return `正文最长 ${maxBody} 字，请拆成几条`;
  return '';
}

export const memoryChangeText: Record<
  Exclude<MemoryChange, 'undone'>,
  string
> = {
  created: '记住了',
  updated: '更新了记忆',
  deleted: '删除了记忆',
};

const memoryTools: Record<string, string> = {
  mcp__rift__save_memory: '保存记忆',
  mcp__rift__read_memory: '查看记忆',
  mcp__rift__search_memory: '搜索记忆',
  mcp__rift__delete_memory: '删除记忆',
};

export const memoryToolLabel = (tool: string): string | undefined =>
  memoryTools[tool];

// legacyLeft are the projects whose old memories the user has not decided about.
export const legacyLeft = (list: LegacyProject[] | null) =>
  (list ?? []).filter((p) => !p.done && p.memories.length > 0);

// legacyPicked is what is ticked to begin with: everything that can be imported.
export const legacyPicked = (p: LegacyProject) =>
  p.memories.filter((m) => !m.problem).map((m) => m.file);

// ofCategory is whether v holds what is known of a category: the devices that may do its business share it by themselves
// (decision 0213).
export const ofCategory = (v: Pick<MemoryScopeView, 'scope'>) =>
  v.scope.startsWith('cat:');

const quoted = (names: string[]) => names.map((n) => `「${n}」`).join('、');

// whoseText says whose a project is, as far as that bears on where its memories are.
export function whoseText(
  v: Pick<MemoryScopeView, 'bosses' | 'limited'>,
): string {
  if (!v.bosses?.length) return '没有归总管';
  return `归${quoted(v.bosses)}管，${v.limited ? '只放在它能用的设备上' : '它不限设备'}`;
}

// PlaceRow is one device of those a project's memories are on, or are not and why. act is what the user can do about
// it: take them off it, put them on it, or drop what is left there.
export type PlaceRow = {
  id: string;
  name: string;
  dot: '' | 'wait' | 'warn' | 'none';
  why: string;
  state: string;
  act?: 'off' | 'on' | 'drop';
};

// placeRows are all of the user's computers and servers, for a project whose devices follow from where it is: those that
// have its memories first. seen is the device that was asked.
export function placeRows(v: MemoryScopeView, rows: EnvDevice[]): PlaceRow[] {
  const boss = v.bosses?.length ? quoted(v.bosses) : '总管';
  const has = '有这个项目';
  const row = (
    d: MemoryDevice,
    say: (online: boolean) => Omit<PlaceRow, 'id' | 'name'>,
  ): PlaceRow => {
    const r = rows.find((x) => x.id === d.device_id);
    return {
      id: d.device_id,
      name: r?.name ?? '另一台设备',
      ...say(!!r?.online),
    };
  };
  const left = '不再更新，以前的还在';
  const apart = '归哪位总管，两边还没对上，先不传';
  const here = (d: MemoryDevice): Omit<PlaceRow, 'id' | 'name'> => {
    const state = `${v.count} 条`;
    switch (d.why) {
      case 'no_project':
        return { dot: 'wait', why: '没有这个项目，只有在这台上记的', state };
      case 'not_allowed':
        return {
          dot: 'warn',
          why: `${boss}不能用这台，不和别的设备共用`,
          state,
        };
      case 'off':
        return { dot: 'none', why: '你移除过，新记的只留在这台', state };
      case 'apart':
        return { dot: 'warn', why: '还不认识这个项目的总管，先不传', state };
    }
    return { dot: '', why: has, state, act: 'off' };
  };
  const held = (
    d: MemoryDevice,
    on: boolean,
  ): Omit<PlaceRow, 'id' | 'name'> => {
    switch (d.state) {
      case 'synced':
        return { dot: '', why: has, state: '已同步', act: 'off' };
      case 'removing':
        return {
          dot: 'wait',
          why: '交出只有它有的，再删掉',
          state: on ? '正在移除' : '上线后移除',
        };
      case 'outdated':
        return {
          dot: 'warn',
          why: '以前选过它',
          state: '需要更新 Rift',
          act: 'off',
        };
      case 'unmerged':
        return {
          dot: 'warn',
          why: '旧版 Rift，更新后自动合到一起',
          state: '',
          act: 'off',
        };
      case 'absent':
        return { dot: 'wait', why: '现在不在账号里', state: '', act: 'off' };
      case 'outside':
        if (d.why === 'ask' || d.why === 'ask_there') return waits(d.why);
        return {
          dot: 'warn',
          why:
            d.why === 'no_project'
              ? `没有这个项目，${left}`
              : `${boss}不能用这台，${left}`,
          state: '',
          act: 'drop',
        };
    }
    if (d.why === 'apart')
      return { dot: 'warn', why: apart, state: '', act: 'off' };
    return {
      dot: 'wait',
      why: has,
      state: on ? '正在同步' : '离线，上线后送达',
      act: 'off',
    };
  };
  const waits = (why: MemoryWhy): Omit<PlaceRow, 'id' | 'name'> =>
    why === 'ask'
      ? {
          dot: 'warn',
          why: `${has}，换总管后才能放`,
          state: '等你同意',
          act: 'on',
        }
      : {
          dot: 'warn',
          why: '换过总管，请在以前就能放的设备上同意',
          state: '',
        };
  const other = (
    d: MemoryDevice,
    on: boolean,
  ): Omit<PlaceRow, 'id' | 'name'> => {
    const none = (why: string): Omit<PlaceRow, 'id' | 'name'> => ({
      dot: 'none',
      why,
      state: '',
    });
    switch (d.why) {
      case 'no_project':
        return none('没有这个项目，不传');
      case 'not_allowed':
        return none(`${boss}不能用这台，不传`);
      case 'off':
        return { ...none('你移除过，不传'), act: 'on' };
      case 'old':
        return { ...none('需要更新 Rift，更新前不传'), dot: 'warn' };
      case 'apart':
        return none(apart);
      case 'ask':
      case 'ask_there':
        return waits(d.why);
      case 'paused':
        return { ...none(`${has}，开始共用后会放`), act: 'off' };
      case 'soon':
        return {
          dot: 'wait',
          why: has,
          state: on ? '正在同步' : '离线，上线后送达',
        };
    }
    return none(
      on ? '还没问到那台有没有这个项目' : '离线，还不知道那台有没有这个项目',
    );
  };
  return [
    ...v.devices.map((d) =>
      row(d, (on) => (d.state === 'self' ? here(d) : held(d, on))),
    ),
    ...(v.elsewhere ?? []).map((d) => row(d, (on) => other(d, on))),
  ];
}

// placeBrief is what the list says of a project: the devices that have its memories or wait for something, and why it is
// only one where that is so.
export function placeBrief(
  v: MemoryScopeView,
  rows: EnvDevice[],
): { rows: PlaceRow[]; only: string } {
  const all = placeRows(v, rows);
  const held = v.devices.length;
  const shown = all.filter(
    (r, i) =>
      i < held || r.state !== '' || (r.act === 'on' && r.dot === 'warn'),
  );
  const others = v.elsewhere ?? [];
  const only =
    shown.length === 1 && others.length > 0
      ? others.every((d) => d.why === 'no_project')
        ? '其他设备上没有这个项目'
        : '只在这台'
      : '';
  return { rows: shown, only };
}

// askText is what is said while devices wait since the project went to another boss; null when none does.
export function askText(
  v: MemoryScopeView,
  rows: EnvDevice[],
): { ids: string[]; text: string; button: string } | null {
  const asks = placeRows(v, rows).filter((r) => r.state === '等你同意');
  if (!asks.length) return null;
  const names = asks.map((r) => r.name).join('、');
  const from = v.were_bosses?.length
    ? quoted(v.were_bosses)
    : '限定了设备的总管';
  const to = v.bosses?.length ? `改归${quoted(v.bosses)}` : '改成不归总管';
  return {
    ids: asks.map((r) => r.id),
    text: `这个项目从${from}${to}，${names} 也能放了。以前记的 ${v.count} 条还没有送过去，新记的也先不送。`,
    button: `送到 ${names}`,
  };
}

// sameTitles are the ids of the memories whose title another has too.
export function sameTitles(list: Memory[]): Set<string> {
  const key = (m: Memory) => m.title.trim().toLowerCase();
  const n = new Map<string, number>();
  for (const m of list) n.set(key(m), (n.get(key(m)) ?? 0) + 1);
  return new Set(list.filter((m) => (n.get(key(m)) ?? 0) > 1).map((m) => m.id));
}

// PlanCard is one project of the plan: what each device has now, and gets or not.
export type PlanCard = {
  scope: string;
  name: string;
  whose: string;
  rows: PlaceRow[];
  together: string;
};

const goes = (p: MemoryPlanProject) => p.devices.filter((d) => !d.why);

// planCards are the projects something changes for once their memories are shared, and the names of the others.
export function planCards(
  plan: MemoryPlan,
  rows: EnvDevice[],
): { cards: PlanCard[]; same: string[] } {
  const changes = (p: MemoryPlanProject) =>
    goes(p).length > 1 ||
    p.devices.some(
      (d) => d.count > 0 && (d.why === 'no_project' || d.why === 'not_allowed'),
    );
  return {
    cards: plan.projects.filter(changes).map((p) => {
      const on = goes(p);
      const most = p.devices.reduce((n, d) => n + d.count, 0);
      return {
        scope: p.scope,
        name: p.name,
        whose: whoseText(p),
        rows: p.devices.map((d) => planRow(p, d, rows)),
        // Devices that share by hand have the same ones already, which cannot be told from numbers.
        together: on.length > 1 ? `合到一起最多 ${most} 条` : '',
      };
    }),
    same: plan.projects.filter((p) => !changes(p)).map((p) => p.name),
  };
}

function planRow(
  p: MemoryPlanProject,
  d: MemoryPlanDevice,
  rows: EnvDevice[],
): PlaceRow {
  const r = rows.find((x) => x.id === d.device_id);
  const now = `现在 ${d.count} 条`;
  const base = { id: d.device_id, name: r?.name ?? '另一台设备' };
  if (!d.why)
    return {
      ...base,
      dot: '',
      why: d.picked ? '会放，以前选过，现在也在同步' : '会放',
      state: now,
      act: d.picked ? undefined : 'off',
    };
  const stays = d.count ? `，已有的留着、不再更新` : '';
  const boss = p.bosses?.length ? quoted(p.bosses) : '总管';
  const why: Partial<Record<MemoryWhy, string>> = {
    no_project: `没有这个项目，不放${stays}`,
    not_allowed: `${boss}不能用这台，不放${stays}`,
    off: '你移除过，不放',
    old: '需要更新 Rift，更新后再看',
    apart: '归哪位总管，两边还没对上，先不放',
    ask: '换总管后才能放，到时再问你',
    ask_there: '换总管后才能放，到时再问你',
    unseen: r?.online
      ? '还没问到，不知道有没有这个项目'
      : '离线，不知道有没有这个项目',
  };
  return {
    ...base,
    dot: stays || d.why === 'old' ? 'warn' : 'none',
    why: why[d.why] ?? '先不放',
    state: d.count ? now : '',
    act: d.why === 'off' ? 'on' : undefined,
  };
}

// planWaits is whether there is something to begin that the user has not seen.
export const planWaits = (plan: MemoryPlan | null) =>
  !!plan && !plan.begun && plan.projects.some((p) => goes(p).length > 1);

export const planText = {
  banner:
    '项目的记忆可以在有这个项目的设备之间自动共用了，现在还没开始。先看看每个项目会放到哪几台。',
  lead: '点“开始共用”以后，才会按下面这样传；在那之前，只有你以前手动选过的在同步。总管自己的记忆和你的偏好不受影响。',
  // here is whether it can be begun where this is read.
  after: (here: boolean) =>
    `开始以后，新加的项目和设备也按同样的规则放：有这个项目，归总管管的还要总管能用。${here ? '在这台' : '在一台电脑上'}点一次就行，其他设备都算数，没连上的等上线后生效。送过去的内容收不回来，只能再从那台删掉。`,
};
