import type {
  NewWorktree,
  NewWorktreeRepo,
  Project,
  RepoGit,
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

export function groupHint(opts: WorktreeOptions | null, error: string): string {
  if (error) return `没能检查：${error}`;
  if (!opts) return '正在检查…';
  if (!opts.ok) return opts.reason ?? '不能新建 worktree';
  return `每个仓库各建一个，放在 ${opts.root ?? ''}；根目录下的其他文件是软链，改了原文件也会变`;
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
