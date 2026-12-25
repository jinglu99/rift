import { bossy } from './bosses';
import { chatFolderUsers } from './chat';
import { placeKey, type SameProject, taskDir } from './sameproject';
import { BOSSES, byName, CHATS, isPinned } from './sessionlist';
import { activeAt, dirName, type DeviceTask } from './state';

// The settings page that lists every task to clean them up: which rows it shows, and what a button does to the picked
// ones and says about it.

export type TableFilter = {
  // undefined is every device, '' this one.
  device?: string;
  // A key of projectChoices.
  project?: string;
  state: 'all' | 'open' | 'archived';
  // Only those not touched for at least this long; 0 is any.
  idleDays: number;
  title: string;
};
export const noFilter: TableFilter = { state: 'all', idleDays: 0, title: '' };

export const isFiltered = (f: TableFilter) =>
  f.device !== undefined ||
  f.project !== undefined ||
  f.state !== 'all' ||
  f.idleDays > 0 ||
  f.title.trim() !== '';

export type SortKey = 'title' | 'created' | 'activity';
export type TableSort = { by: SortKey; up: boolean };

type Same = Map<string, SameProject>;
export type ProjectChoice = { key: string; name: string };

const day = 86_400_000;

// projectOf is where a task belongs, as in the task list; chats belong together.
export function projectOf(t: DeviceTask, same: Same): ProjectChoice {
  if (bossy(t)) return { key: 'bosses', name: BOSSES };
  if (t.chat) return { key: 'chats', name: CHATS };
  const dir = taskDir(t);
  const key = placeKey(t.device, dir);
  const p = same.get(key);
  return p ? { key: p.key, name: p.name } : { key, name: dirName(dir) };
}

export function projectChoices(tasks: DeviceTask[], same: Same) {
  const out = new Map<string, ProjectChoice>();
  for (const t of tasks) {
    const p = projectOf(t, same);
    out.set(p.key, p);
  }
  return [...out.values()].sort(
    (a, b) =>
      Number(b.key === 'chats') - Number(a.key === 'chats') ||
      byName(a.name, b.name),
  );
}

export function tableRows(
  tasks: DeviceTask[],
  f: TableFilter,
  sort: TableSort,
  same: Same,
  now: Date,
): DeviceTask[] {
  const title = f.title.trim().toLowerCase();
  const before = now.getTime() - f.idleDays * day;
  const order = (a: DeviceTask, b: DeviceTask) =>
    sort.by === 'title'
      ? byName(a.title, b.title)
      : sort.by === 'created'
        ? Date.parse(a.created_at) - Date.parse(b.created_at)
        : Date.parse(activeAt(a)) - Date.parse(activeAt(b));
  return tasks
    .filter(
      (t) =>
        (f.device === undefined || t.device === f.device) &&
        (f.project === undefined || projectOf(t, same).key === f.project) &&
        (f.state === 'all' || !!t.archived === (f.state === 'archived')) &&
        (!f.idleDays || Date.parse(activeAt(t)) <= before) &&
        t.title.toLowerCase().includes(title),
    )
    .sort(
      (a, b) =>
        (sort.up ? order(a, b) : order(b, a)) || (a.key < b.key ? -1 : 1),
    );
}

// sortBy is what a click on a column's head does: that column, or the other way round when it is sorted by it already.
export const sortBy = (now: TableSort, by: SortKey): TableSort =>
  now.by === by ? { by, up: !now.up } : { by, up: by === 'title' };

// whereOffline says how many tasks are out of reach and where, or ''.
export function whereOffline(
  tasks: DeviceTask[],
  online: (device: string) => boolean,
  deviceName: (device: string) => string,
): string {
  const away = tasks.filter((t) => !online(t.device));
  if (away.length === 0) return '';
  const devices = [...new Set(away.map((t) => t.device))];
  return `${away.length} 个在${
    devices.length === 1
      ? `离线的 ${deviceName(devices[0])} `
      : ` ${devices.length} 台离线的设备`
  }上`;
}

// choose says which rows of the table can be picked, and which are: nothing out of sight or out of reach. It is asked
// anew whenever the table changes, so a task that has left it is not deleted with the others.
export function choose(
  rows: DeviceTask[],
  picked: ReadonlySet<string>,
  online: (device: string) => boolean,
) {
  const open = rows.filter((t) => online(t.device));
  const chosen = open.filter((t) => picked.has(t.key));
  return {
    open,
    chosen,
    all: open.length > 0 && chosen.length === open.length,
  };
}

export type BulkVerb = 'delete' | 'archive' | 'unarchive';
export type BulkPlan = { take: DeviceTask[]; skipped: string[] };

// withWorktree says whose worktree folder is deleted as well, if that was asked for: only a device's owner may.
export const withWorktree =
  (asked: boolean, owns: (device: string) => boolean) => (t: DeviceTask) =>
    asked && !!t.worktree_of && owns(t.device);

// undoOf is what takes a run back: only what it did, as far as that is still so. Nothing brings back what was deleted.
export function undoOf(
  last: { verb: BulkVerb; done: string[] },
  tasks: DeviceTask[],
): { verb: BulkVerb; plan: BulkPlan } | null {
  if (last.verb === 'delete') return null;
  const archived = last.verb === 'archive';
  const take = tasks.filter(
    (t) => last.done.includes(t.key) && !!t.archived === archived,
  );
  return take.length
    ? { verb: archived ? 'unarchive' : 'archive', plan: { take, skipped: [] } }
    : null;
}

// bulkPlan sorts the picked tasks into those a button acts on and why the others are left alone.
export function bulkPlan(
  verb: BulkVerb,
  picked: DeviceTask[],
  me: string,
  online: (device: string) => boolean,
): BulkPlan {
  const why = (t: DeviceTask) => {
    if (!online(t.device)) return '在离线设备上';
    if (verb === 'unarchive')
      return !t.archived
        ? '没有归档'
        : t.chat
          ? '是对话，归档后不能恢复'
          : undefined;
    if (t.status === 'running') return '正在运行';
    if (t.status === 'waiting')
      return !t.created_by || t.created_by === me
        ? '在等你处理'
        : `在等${t.created_by_name || '对方'}处理`;
    if (verb === 'delete') return undefined;
    // Archiving a chat deletes its folder, which is asked about one by one.
    if (t.chat) return '是对话，要单独归档';
    return t.archived ? '已经归档' : undefined;
  };
  const out: BulkPlan = { take: [], skipped: [] };
  for (const t of picked) {
    const w = why(t);
    if (w) out.skipped.push(w);
    else out.take.push(t);
  }
  return out;
}

// tally counts equal reasons, the most common first.
function tally(reasons: string[]): [string, number][] {
  const n = new Map<string, number>();
  for (const r of reasons) n.set(r, (n.get(r) ?? 0) + 1);
  return [...n].sort(([, a], [, b]) => b - a);
}
const counted = (reasons: string[], sep: string) =>
  tally(reasons)
    .map(([why, n]) => `${n} 个${why}`)
    .join(sep);

export type BulkDelete = {
  title: string;
  list: string[];
  // How many worktree folders could go as well.
  worktrees: number;
  // Whether to say that Claude Code keeps its own records.
  claude: boolean;
  confirm: string;
};

// bulkDelete is what is asked before the planned tasks are deleted. owns says whether a device is the user's own: only
// its owner may have a worktree deleted there.
export function bulkDelete(
  plan: BulkPlan,
  tasks: DeviceTask[],
  me: string,
  owns: (device: string) => boolean,
): BulkDelete {
  const { take } = plan;
  const chats = take.filter((t) => t.chat);
  const going = new Set(take.map((t) => t.key));
  const staying = tasks.filter((t) => !going.has(t.key));
  // Archiving a chat has deleted its folder already.
  const folders = chats.filter((t) => !t.archived);
  const shared = folders.filter((t) => chatFolderUsers(staying, t));
  const pinned = take.filter((t) => isPinned(t, me));
  const others = take.filter((t) => t.created_by && t.created_by !== me);
  const makers = [...new Set(others.map((t) => t.created_by_name || '别人'))];
  const list: string[] = [];
  if (folders.length > shared.length)
    list.push(
      `${folders.length - shared.length} 个对话的文件夹和里面的文件会一起删掉`,
    );
  if (shared.length)
    list.push(`${shared.length} 个对话的文件夹还有别的任务或对话在用，会保留`);
  if (pinned.length) list.push(`${pinned.length} 个是你置顶的`);
  if (others.length)
    list.push(
      makers.length === 1
        ? `${others.length} 个是${makers[0]}建的`
        : `${others.length} 个是别人建的：${makers.join('、')}`,
    );
  if (plan.skipped.length)
    list.push(
      tally(plan.skipped).length === 1
        ? `另外选中的 ${counted(plan.skipped, '')}，不会删`
        : `另外选中的 ${plan.skipped.length} 个不会删：${counted(plan.skipped, '，')}`,
    );
  const what =
    chats.length === 0
      ? '任务'
      : chats.length === take.length
        ? '对话'
        : '任务和对话';
  return {
    title: `删除 ${take.length} 个${what}？`,
    list,
    worktrees: new Set(
      take
        .filter((t) => t.worktree_of && owns(t.device))
        .map((t) => placeKey(t.device, t.workdir)),
    ).size,
    claude: take.some((t) => t.agent === 'claude-code'),
    confirm: `删除 ${take.length} 个`,
  };
}

const did = {
  delete: ['删掉了', '没删掉'],
  archive: ['归档了', '没归档'],
  unarchive: ['取消归档了', '没做成'],
} as const;

// bulkResult is what is said when it is over: how many were done, and why the others were not.
export function bulkResult(
  verb: BulkVerb,
  done: number,
  failed: string[],
  skipped: string[],
): string {
  const [ok, not] = did[verb];
  const say: string[] = [];
  if (done > 0 || failed.length === 0) say.push(`${ok} ${done} 个`);
  if (failed.length) {
    const why = tally(failed);
    say.push(
      `${failed.length} 个${not}：${
        why.length === 1
          ? why[0][0]
          : why.map(([w, n]) => `${w}（${n} 个）`).join('，')
      }`,
    );
  }
  const left = !skipped.length
    ? ''
    : `跳过 ${skipped.length} 个：${
        tally(skipped).length === 1 ? skipped[0] : counted(skipped, '；')
      }。`;
  return `${say.join('，')}。${left}`;
}
