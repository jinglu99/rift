import { type EnvDevice, envVarRows } from './envvars';
import { clockTime } from './format';
import type {
  Device,
  LegacyProject,
  Memory,
  MemoryChange,
  MemoryDevice,
  MemoryScopeView,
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
      (v) => v.scope !== userScope && (v.count > 0 || v.devices.length > 1),
    )
    .sort((a, b) => scopeName(a).localeCompare(scopeName(b), 'zh'));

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
      return '不在这类事能用的设备里，已停止传送';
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
