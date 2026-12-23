import type {
  BranchSort,
  NewWorktree,
  NewWorktreeRepo,
  Project,
  RepoGit,
  WorktreeBranch,
  WorktreeOptions,
  WorktreeRepoOption,
} from '../../shared/types';

// What the new-task page picks for a project group's worktrees (decision 0138). off names the repositories left out, so
// one that joins the group later is taken along; base and carry hold only what was changed.
export type GroupChoice = {
  on: boolean;
  off: string[];
  base: Record<string, string>;
  carry: Record<string, boolean>;
};

export const freshChoice: GroupChoice = {
  on: true,
  off: [],
  base: {},
  carry: {},
};

export const GROUP_KEY = 'rift.newTask.groups';
type Store = Pick<Storage, 'getItem' | 'setItem'>;
type Kept = Record<string, { on: boolean; off: string[] }>;
const keptKey = (device: string, path: string) => `${device}\n${path}`;

function readKept(s: Store): Kept {
  try {
    const v: unknown = JSON.parse(s.getItem(GROUP_KEY) ?? '{}');
    return v && typeof v === 'object' && !Array.isArray(v) ? (v as Kept) : {};
  } catch {
    return {};
  }
}

// Whether the last new task in the group had worktrees, and of which repositories; branches are chosen anew each time.
export function readChoice(
  s: Store,
  device: string,
  path: string,
): GroupChoice {
  const k = readKept(s)[keptKey(device, path)];
  if (!k) return freshChoice;
  return {
    ...freshChoice,
    on: k.on !== false,
    off: Array.isArray(k.off) ? k.off.map(String) : [],
  };
}

export function rememberChoice(
  s: Store,
  device: string,
  path: string,
  c: GroupChoice,
) {
  const all = readKept(s);
  all[keptKey(device, path)] = { on: c.on, off: c.off };
  s.setItem(GROUP_KEY, JSON.stringify(all));
}

export const sortNames: Record<BranchSort, string> = {
  shared: '最多仓库有',
  recent: '最近提交',
  name: '名称',
};
export const SORT_KEY = 'rift.newTask.branchSort';

// How branches were last sorted here; one repository alone has nothing to share a branch with.
export function readSort(s: Store, group: boolean): BranchSort {
  const v = s.getItem(SORT_KEY);
  if (v === 'name' || v === 'recent' || (v === 'shared' && group)) return v;
  return group ? 'shared' : 'recent';
}

export const usable = (o: WorktreeRepoOption) => !o.reason;

export const chosenRepos = (opts: WorktreeOptions, c: GroupChoice) =>
  (opts.repos ?? []).filter((o) => usable(o) && !c.off.includes(o.name));

export const baseOf = (o: WorktreeRepoOption, c: GroupChoice) =>
  c.base[o.name] ?? o.base ?? '';

// Uncommitted changes only go onto the branch they were made on.
export const canCarryRepo = (o: WorktreeRepoOption, c: GroupChoice) => {
  const base = baseOf(o, c).trim();
  return o.has_changes && (base === '' || base === o.current);
};

// The worktree part of a new task's request, or undefined for a task in the group's own folder.
export function groupRequest(
  opts: WorktreeOptions | null,
  branch: string,
  c: GroupChoice,
): NewWorktree | undefined {
  if (!c.on || !opts?.ok) return undefined;
  return {
    branch: branch.trim(),
    repos: chosenRepos(opts, c).map((o): NewWorktreeRepo => {
      const base = baseOf(o, c).trim();
      return {
        name: o.name,
        ...(base ? { base } : {}),
        ...(c.carry[o.name] && canCarryRepo(o, c)
          ? { carry_changes: true }
          : {}),
      };
    }),
  };
}

// The branch most of the chosen repositories start from; the others are the exceptions worth pointing out.
export function commonBase(
  chosen: WorktreeRepoOption[],
  c: GroupChoice,
): string {
  const count = new Map<string, number>();
  for (const o of chosen) {
    const b = baseOf(o, c);
    count.set(b, (count.get(b) ?? 0) + 1);
  }
  return [...count].sort((a, b) => b[1] - a[1])[0]?.[0] ?? '';
}

export function baseSummary(
  chosen: WorktreeRepoOption[],
  c: GroupChoice,
): string {
  const n = new Set(chosen.map((o) => baseOf(o, c))).size;
  const common = commonBase(chosen, c);
  return n > 1 ? `${common || '当前提交'} 等 ${n} 个分支` : common;
}

export function reposSummary(opts: WorktreeOptions, c: GroupChoice): string {
  const [n, all] = [chosenRepos(opts, c).length, opts.repos?.length ?? 0];
  if (!n) return '没选仓库';
  return n === all ? `${n} 个仓库` : `${n} / ${all} 个仓库`;
}

// Starts every repository that has the branch from it; one that lacks it goes back to its own default.
export function withBase(
  opts: WorktreeOptions,
  c: GroupChoice,
  b: WorktreeBranch,
): GroupChoice {
  const base: Record<string, string> = {};
  for (const o of opts.repos ?? [])
    if (b.repos?.includes(o.name)) base[o.name] = b.name;
  return { ...c, base };
}

export const groupLabel = (p: Pick<Project, 'multi_repo' | 'repos'>) =>
  p.multi_repo ? `项目组 · ${p.repos?.length ?? 0} 个仓库` : '';

export const downloading = (p?: Pick<Project, 'repos'>) =>
  !!p?.repos?.some((r) => r.state === 'cloning');

// Which repositories are there, so that what was read of the group is read again when that changes.
export const readyRepos = (p?: Pick<Project, 'repos'>) =>
  (p?.repos ?? [])
    .filter((r) => r.state === 'ready')
    .map((r) => r.name)
    .join('\n');

// One git address per line.
export const addresses = (text: string) =>
  text
    .split('\n')
    .map((l) => l.trim())
    .filter((l) => l !== '');

export const repoBranch = (r: RepoGit) =>
  r.branch || (r.commit ? `不在分支上（${r.commit}）` : '读不到');

// How many repositories a task has, and their branch while they are all on one.
export function reposLabel(repos: RepoGit[]): string {
  const branches = new Set(repos.map(repoBranch));
  const shared = branches.size === 1 ? repoBranch(repos[0]) : '分支不同';
  return `${repos.length} 个仓库 · ${shared}`;
}
