import type { DeviceCategories } from './bosses';
import type { OwnDevice } from './bosspage';
import { ago } from './devices';
import type {
  AutoClean,
  CleanItem,
  CleanList,
  CleanOutcome,
  CleanPick,
  CleanRecord,
  CleanState,
} from './types';

// The window in which the user cleans up what a boss's tasks are done with, and the setting that has Rift do it by itself
// (decision 0222). Each device looks after its own tasks; here they are one list.

export type CleanRow = { key: string; own: OwnDevice; item: CleanItem };
export type CleanedRow = { key: string; own: OwnDevice; record: CleanRecord };

// cleaners are the devices that can be asked, and what to say of those that cannot.
export function cleaners(
  own: OwnDevice[],
  categories: DeviceCategories,
  id: string,
): { ask: OwnDevice[]; away: string[] } {
  const ask: OwnDevice[] = [];
  const away: string[] = [];
  for (const o of own) {
    const list = categories[o.at];
    const c = list?.find((x) => x.id === id);
    if (!o.online) away.push(`${o.name} 离线，它上面的等它上线再清。`);
    else if (c?.clean) ask.push(o);
    // What it answers is not here yet.
    else if (list) away.push(`${o.name} 需要更新 Rift 才能清理。`);
  }
  return { ask, away };
}

export const cleanRows = (
  got: { own: OwnDevice; list: CleanList }[],
): CleanRow[] =>
  got
    .flatMap(({ own, list }) =>
      list.items.map((item) => ({
        key: `${own.at}/${item.task_id}`,
        own,
        item,
      })),
    )
    .sort((a, b) => (a.item.finished_at < b.item.finished_at ? 1 : -1));

export const cleanedRows = (
  got: { own: OwnDevice; list: CleanList }[],
): CleanedRow[] =>
  got
    .flatMap(({ own, list }) =>
      list.records.map((record) => ({
        key: `${own.at}/${record.id}`,
        own,
        record,
      })),
    )
    .sort((a, b) => (a.record.at < b.record.at ? 1 : -1));

export const cleanGroups: { state: CleanState; name: string; note: string }[] =
  [
    {
      state: 'ready',
      name: '可以放心清',
      note: '代码都合并了，没有落下的改动',
    },
    {
      state: 'open',
      name: '不会丢东西，但事情可能还没完',
      note: '要清就自己勾上',
    },
    {
      state: 'careful',
      name: '还有没合并或没提交的改动',
      note: '勾之前先看清楚会丢什么',
    },
    { state: 'busy', name: '现在不能清', note: '' },
  ];

// firstPicked are those picked before the user has said anything.
export const firstPicked = (rows: CleanRow[]): Set<string> =>
  new Set(rows.filter((r) => r.item.state === 'ready').map((r) => r.key));

export const pickOf = (r: CleanRow): CleanPick =>
  r.item.state === 'careful'
    ? { task_id: r.item.task_id, lose: true, seen: r.item.seen }
    : { task_id: r.item.task_id };

const project = (path?: string) => path?.split('/').filter(Boolean).pop();

export const rowMeta = (r: CleanRow, several: boolean, now: Date): string =>
  [
    project(r.item.project),
    several && r.own.name,
    r.item.finished_at && `${ago(r.item.finished_at, now)}做完`,
    r.item.folder ? spaceText(r.item.bytes ?? 0) : '只有会话',
  ]
    .filter(Boolean)
    .join(' · ');

// rowNotes are the lines below: what would be lost first, and in red.
export function rowNotes(i: CleanItem): { text: string; lost?: boolean }[] {
  const kept = i.unmerged.map((text) => ({ text }));
  return [
    ...i.loses.map((text) => ({
      text: `会找不回来：${text}`,
      lost: true,
    })),
    ...kept,
    ...(kept.length && i.branch
      ? [{ text: `分支 ${i.branch} 会留着，里面的提交不会丢` }]
      : []),
    ...i.why.map((text) => ({ text })),
  ];
}

export function spaceText(n: number): string {
  if (n >= 1 << 30) return `约 ${(n / (1 << 30)).toFixed(1)} GB`;
  if (n >= 1 << 20) return `约 ${Math.round(n / (1 << 20))} MB`;
  return n > 0 ? `约 ${Math.max(1, Math.round(n / 1024))} KB` : '大小不详';
}

export function pickedText(rows: CleanRow[]): string {
  if (rows.length === 0) return '还没有勾选';
  const bytes = rows.reduce((n, r) => n + (r.item.bytes ?? 0), 0);
  return `已选 ${rows.length} 个${bytes ? `，能腾出${spaceText(bytes)}` : ''}`;
}

export function doneText(list: CleanOutcome[]): string {
  const done = list.filter((o) => o.done);
  if (done.length === 0) return '一个也没清。';
  const bytes = done.reduce((n, o) => n + (o.bytes ?? 0), 0);
  return `清了 ${done.length} 个${bytes ? `，腾出${spaceText(bytes)}` : ''}。会话在“已归档”里，也能在“清理记录”里找回。`;
}

const cleanedBy: Record<CleanRecord['by'], string> = {
  rift: '自动清理',
  boss: '你让总管清的',
  user: '你清的',
};

export const recordMeta = (
  r: CleanedRow,
  several: boolean,
  now: Date,
): string =>
  [
    project(r.record.project),
    several && r.own.name,
    `${ago(r.record.at, now)}${cleanedBy[r.record.by]}`,
    r.record.folder ? spaceText(r.record.bytes ?? 0) : '只归档了会话',
    r.record.branch_kept && `分支 ${r.record.branch} 留着`,
  ]
    .filter(Boolean)
    .join(' · ');

export const autoCleanText = {
  label: '自动清理做完的任务',
  on: '改了代码的，合并好、你点过“没问题”就清；会丢东西的一律不清。',
  off: '现在都留着，要清得自己来。',
  wait: '没改代码的，做完多久后清',
  waitNote: '查资料、合并、检查这类。做完以后，你可能还想回来看。',
  now: '现在就清',
  nowNote: '看看哪些做完了、能腾出多少空间，自己勾。清过的也在里面找回。',
  tooOld: '这台设备的 Rift 版本旧了，更新后才能清理做完的任务。',
};

export const cleanWaits: [string, string][] = [
  ['24', '1 天'],
  ['72', '3 天'],
  ['168', '7 天'],
];

export const waitOf = (c: AutoClean): string => String(c.after_hours);

// cleanText is what the window says at its top.
export const cleanText = (name: string, turnOn: boolean): string =>
  turnOn
    ? `打开以后，${name}派出去的任务做完、合并好、你点过“没问题”，Rift 就自动清理。下面这些是以前做完的，不会自动清：勾上的现在一起清掉，不勾的留着；还没点“没问题”的，等你点了再按规则清。`
    : '清理后会话进“已归档”，随时能找回；它单独的文件夹和已经合并的分支会删掉。任务板上的记录不动。';
