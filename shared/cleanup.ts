import type { DeviceCategories } from './bosses';
import type { OwnDevice } from './bosspage';
import { ago } from './devices';
import type {
  AutoClean,
  CleanItem,
  CleanList,
  CleanMore,
  CleanPick,
  CleanRecord,
  CleanState,
} from './types';

// The window in which the user cleans up what a boss's tasks are done with, and the setting that has Rift do it by itself
// (decision 0222). Each device looks after its own tasks; here they are one list.

// drops means that its device can delete a branch that is not merged and hold on to what was on it (decision 0241).
export type CleanRow = {
  key: string;
  own: OwnDevice;
  item: CleanItem;
  drops?: boolean;
};
export type CleanedRow = { key: string; own: OwnDevice; record: CleanRecord };

// cleaners are the devices that can be asked, and what to say of those that cannot.
export function cleaners(
  own: OwnDevice[],
  categories: DeviceCategories,
  id: string,
): { ask: OwnDevice[]; more: OwnDevice[]; away: string[] } {
  const ask: OwnDevice[] = [];
  // Those that know the rules of decision 0241 too.
  const more: OwnDevice[] = [];
  const away: string[] = [];
  for (const o of own) {
    const list = categories[o.at];
    const c = list?.find((x) => x.id === id);
    if (!o.online) away.push(`${o.name} 离线，它上面的等它上线再清。`);
    else if (c?.clean) {
      ask.push(o);
      if (c.clean_more) more.push(o);
    }
    // What it answers is not here yet.
    else if (list) away.push(`${o.name} 需要更新 Rift 才能清理。`);
  }
  return { ask, more, away };
}

export const cleanRows = (
  got: { own: OwnDevice; list: CleanList; drops?: boolean }[],
): CleanRow[] =>
  got
    .flatMap(({ own, list, drops }) =>
      list.items.map((item) => ({
        key: `${own.at}/${item.task_id}`,
        own,
        item,
        ...(drops ? { drops } : {}),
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
    { state: 'checking', name: '还在核对', note: '看完才能勾' },
    { state: 'busy', name: '现在不能清', note: '' },
  ];

// checked are those of which it is known what would be lost.
export const checked = (rows: CleanRow[]): CleanRow[] =>
  rows.filter((r) => r.item.state !== 'checking');

export const checkingText = (left: number, done: number): string =>
  done
    ? `，已经看完 ${done} 个。看完的可以先清，关掉窗口也会接着查。`
    : `${left > 1 ? '。看完一个就列出一个' : ''}。关掉窗口也会接着查。`;

export const waitingText = (o: OwnDevice): string =>
  `${o.name} 还没回应，它上面的等它答了再列出来。`;

// decided are the rows as the window shows them that the user opened to clean up: work that something else took the place of
// is as safe as what they said yes to, once it left nothing (decision 0289). Where they turn on a rule, it waits as before.
export const decided = (rows: CleanRow[]): CleanRow[] =>
  rows.map((r) =>
    r.item.state === 'open' && r.item.left_nothing
      ? { ...r, item: { ...r.item, state: 'ready' } }
      : r,
  );

// firstPicked are those picked before the user has said anything.
export const firstPicked = (rows: CleanRow[]): Set<string> =>
  new Set(rows.filter((r) => r.item.state === 'ready').map((r) => r.key));

// stillPicked are those picked once the list was read anew. What the user said of a task stands for as long as it is what
// they said it of; known are the tasks as they last saw them, and first those that would be picked by themselves.
export function stillPicked(
  known: ReadonlyMap<string, CleanRow>,
  picked: ReadonlySet<string>,
  rows: CleanRow[],
  first: ReadonlySet<string>,
): Set<string> {
  const said = ({ item: i }: CleanRow) =>
    JSON.stringify([i.state, i.seen, i.why]);
  // One whose device is away for a moment is not on the list, and as it was once that is back.
  const next = new Set(picked);
  for (const r of checked(rows)) {
    const was = known.get(r.key);
    const on = was
      ? picked.has(r.key) && (said(was) === said(r) || first.has(r.key))
      : first.has(r.key);
    if (on) next.add(r.key);
    else next.delete(r.key);
  }
  return next;
}

// pickedAfter are those picked once some were cleaned: what is safe, but not what the user took out of it before.
export const pickedAfter = (
  known: ReadonlyMap<string, CleanRow>,
  picked: ReadonlySet<string>,
  first: ReadonlySet<string>,
): Set<string> =>
  new Set([...first].filter((k) => picked.has(k) || !known.has(k)));

// dropping is whether the branch goes with it when the user has those that are not merged deleted.
export const dropping = (r: CleanRow, drop: boolean): boolean =>
  drop && !!r.drops && !!r.item.branch_unmerged;

export const pickOf = (r: CleanRow, drop = false): CleanPick =>
  r.item.state === 'careful'
    ? {
        task_id: r.item.task_id,
        lose: true,
        seen: r.item.seen,
        ...(dropping(r, drop) ? { drop_branch: true } : {}),
      }
    : {
        task_id: r.item.task_id,
        ...(r.item.seen ? { seen: r.item.seen } : {}),
      };

export const projectName = (path?: string) =>
  path?.split('/').filter(Boolean).pop();

const sizeText = (i: CleanItem): string => {
  if (!i.folder) return i.state === 'checking' ? '' : '只有会话';
  if (i.state === 'checking') return '';
  return i.sizing ? '大小还在算' : spaceText(i.bytes ?? 0);
};

export const rowMeta = (r: CleanRow, several: boolean, now: Date): string =>
  [
    projectName(r.item.project),
    several && r.own.name,
    r.item.finished_at && `${ago(r.item.finished_at, now)}结束`,
    sizeText(r.item),
  ]
    .filter(Boolean)
    .join(' · ');

const dayText = (iso: string): string => {
  const d = new Date(iso);
  return `${d.getMonth() + 1} 月 ${d.getDate()} 日`;
};

// How long the commits of a branch stay that was deleted without being merged, as in internal/tasks/cleankeep.go.
const KEEP_DAYS = 30;
export const keptText = (now: Date): string =>
  dayText(new Date(now.getTime() + KEEP_DAYS * 86_400_000).toISOString());

// rowNotes are the lines below: what would be lost first, and in red. drop means that the branch goes as well.
export function rowNotes(
  i: CleanItem,
  now: Date,
  drop = false,
): { text: string; lost?: boolean }[] {
  const kept = i.unmerged.map((text) => ({ text }));
  const auto = i.auto_at
    ? new Date(i.auto_at) > now
      ? `，${dayText(i.auto_at)}会自动清。想留着就把它置顶`
      : '，很快会自动清。想留着就把它置顶'
    : '';
  return [
    ...i.loses.map((text) => ({
      text: `会找不回来：${text}`,
      lost: true,
    })),
    ...kept,
    ...(kept.length && i.branch
      ? [
          {
            text: drop
              ? `分支 ${i.branch} 也会删，留底到 ${keptText(now)}`
              : `分支 ${i.branch} 会留着，里面的提交不会丢`,
          },
        ]
      : []),
    ...(i.matched ?? []).map((text) => ({
      text: `比对内容认出来的：${text}。分支会留底 ${KEEP_DAYS} 天`,
    })),
    ...i.why.map((text, n) => ({ text: n === 0 ? text + auto : text })),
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
  const sizing = rows.filter((r) => r.item.sizing).length;
  return `已选 ${rows.length} 个${bytes ? `，能腾出${spaceText(bytes)}` : ''}${sizing ? `，还有 ${sizing} 个的大小在算` : ''}`;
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
    projectName(r.record.project),
    several && r.own.name,
    `${ago(r.record.at, now)}${cleanedBy[r.record.by]}`,
    r.record.folder ? spaceText(r.record.bytes ?? 0) : '只归档了会话',
    r.record.branch_kept && `分支 ${r.record.branch} 留着`,
  ]
    .filter(Boolean)
    .join(' · ');

// recordNotes are the lines below a record: which rule let it go, and until when all of it can be brought back.
export function recordNotes(r: CleanRecord, now: Date): string[] {
  const out: string[] = [];
  if (r.idle) out.push('合并了，你一直没点“没问题”');
  if (r.lost?.length) out.push(`没留下：${r.lost.join('；')}`);
  if (r.kept_until && !r.restored_at) {
    const what = r.matched ? '比对内容认出来的' : '没合并的分支也删了';
    out.push(
      keptOver(r, now)
        ? `${what}，留底已过期，那个分支找不回来了`
        : `${what}，留底到 ${dayText(r.kept_until)}`,
    );
  }
  return out;
}

export const keptOver = (r: CleanRecord, now: Date): boolean =>
  !!r.kept_until && new Date(r.kept_until) <= now;

export const autoCleanText = {
  label: '自动清理已结束的任务',
  on: '改了代码的，合并好、你点过“没问题”就清；会丢东西的一律不清。',
  off: '现在都留着，要清得自己来。',
  wait: '查资料、合并、检查这类，结束多久后清',
  waitNote: '不用你点“没问题”的。代码没合并的不清。',
  now: '现在就清',
  nowNote: '看看哪些已结束、能腾出多少空间，自己勾。清过的也在里面找回。',
  tooOld: '这台设备的 Rift 版本旧了，更新后才能清理已结束的任务。',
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
    ? `打开以后，${name}派出去的任务合并好、你点过“没问题”，Rift 就自动清理。下面这些是以前结束的，不会自动清：勾上的现在一起清掉，不勾的留着；还没点“没问题”的，等你点了再按规则清。`
    : '清理后会话进“已归档”，随时能找回；它单独的文件夹和已经合并的分支会删掉。任务板上的记录不动。';

// The rules seldom changed: with none of them, all that is not certain waits for the user (decision 0241).
export const moreText = {
  label: '更多规则',
  idle: '合并了，但你没点“没问题”的',
  idleNote: '可能忘了点，也可能还没试。清了能找回，任务板上照样等你看。',
  match: '认不出合没合并的',
  matchNote: '有的项目合并时会重新整理提交，Rift 就对不上号。',
  back: '都改回默认',
  backNote: '改回默认立刻生效，不用再确认。',
};

export const idleWaits: [string, string][] = [
  ['0', '等我点'],
  ['168', '7 天后清'],
  ['720', '30 天后清'],
];
export const matchWays: [string, string][] = [
  ['', '等我清'],
  ['1', '比对内容'],
];

const daysText = (hours: number) => `${Math.round(hours / 24)} 天`;

// moreDesc says how those rules are while they are folded. Without cleaning by itself only one of them counts.
export function moreDesc(m: CleanMore, on: boolean): string {
  const idle = on && m.idle_hours > 0;
  const changed = [
    idle && `没点“没问题”的，${daysText(m.idle_hours)}后也清`,
    m.match && '认不出的，比对内容',
  ].filter(Boolean);
  if (changed.length) return `改过 ${changed.length} 项：${changed.join('；')}`;
  return on
    ? '没点“没问题”的、认不出合没合并的，都留着等你'
    : '认不出合没合并的，留着等你清';
}

export const usualMore = (m: CleanMore): boolean => !m.idle_hours && !m.match;

// moreClean is whether a change has more be cleaned, which the user first sees the effect of.
export const moreClean = (m: CleanMore, idle: number): boolean =>
  idle > 0 && (!m.idle_hours || idle < m.idle_hours);

// olderText names the devices that do not go by those rules yet.
export function olderText(
  own: OwnDevice[],
  categories: DeviceCategories,
  id: string,
): string {
  const old = own.filter((o) => {
    const c = categories[o.at]?.find((x) => x.id === id);
    return o.online && c && !c.clean_more;
  });
  return old.length
    ? `${old.map((o) => o.name).join('、')} 的 Rift 还没更新：“${moreText.label}”在它上面不生效，还按默认的来。更新后自动跟上。`
    : '';
}

// Ask is a rule the user is about to have, and what it would let go: they are shown that first.
export type CleanAsk = { idle: number } | { match: true };

export const askText = (
  a: CleanAsk,
): {
  title: string;
  text: string;
  warn?: string;
  group: string;
  note: string;
  none: string;
  ok: string;
} =>
  'match' in a
    ? {
        title: '比对内容，认出合没合并',
        text: 'Rift 会拿任务改过的内容，和主线里的每次提交对。一字不差才算合并了；合并时又改过的，还是认不出来，照样留着等你。',
        warn: `有很小的可能认错，比如别人正好做了一模一样的改动。所以这样清掉的，分支会留底 ${KEEP_DAYS} 天，这期间能完整找回。`,
        group: '现在就对上了的',
        note: '看看认得对不对。勾上的现在清，不勾的以后也不自动清',
        none: '现在没有能这样对上的任务。',
        ok: '改成比对内容',
      }
    : {
        title: `没点“没问题”的，${daysText(a.idle)}后也清`,
        text: `以后合并好、结束满 ${daysText(a.idle)}，你还没点“没问题”的，Rift 就先清掉。代码已经在主线里，不会丢；会话、文件夹和分支都能找回，任务板上照样等你看。`,
        group: '现在合并了、还没点的',
        note: '勾上的现在清，不勾的留着等你点，不会自动清',
        none: '现在没有这样的任务。',
        ok: `改成 ${daysText(a.idle)}后清`,
      };

export const askRows = (a: CleanAsk, rows: CleanRow[]): CleanRow[] =>
  rows.filter((r) =>
    'match' in a
      ? // What would be lost keeps the rule from letting it go.
        r.item.state !== 'busy' &&
        r.item.state !== 'careful' &&
        !!r.item.matched?.length
      : !!r.item.idle,
  );
