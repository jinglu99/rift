import type {
  NewWorktree,
  RepoWorktreeStatus,
  WorktreeOptions,
  WorktreeStatus,
} from '../../shared/types';
import type { DeleteOptions } from './routes';

export type WorktreeChoice = {
  on: boolean;
  branch: string;
  // '' is the project's current HEAD.
  base: string;
  carry: boolean;
};

// Uncommitted changes are relative to the project's HEAD, so they only go onto the branch it is on.
export function canCarry(opts: WorktreeOptions, base: string): boolean {
  return base === '' || (!!opts.current && base === opts.current);
}

// The worktree part of a new task's request, or undefined for a task in the project itself.
export function worktreeRequest(
  opts: WorktreeOptions | null,
  c: WorktreeChoice,
): NewWorktree | undefined {
  if (!c.on || !opts?.ok) return undefined;
  const carry = c.carry && opts.has_changes && canCarry(opts, c.base);
  return {
    branch: c.branch.trim(),
    ...(c.base ? { base: c.base } : {}),
    ...(carry ? { carry_changes: true } : {}),
  };
}

// What the new-task page says while the worktree is off, or cannot be on.
export function worktreeNote(
  opts: WorktreeOptions | null,
  error: string,
): string {
  if (error) return `没能检查：${error}`;
  if (!opts) return '正在检查…';
  if (!opts.ok) return opts.reason ?? '不能新建 worktree';
  return '直接改原目录里的文件';
}

export const worktreeInfo = (opts: WorktreeOptions | null) =>
  `在新分支的独立目录里工作，不动原来的代码。放在 ${opts?.root ?? ''}`;

// What the dialogs that archive or delete a worktree's task say about its worktree; st is null until riftd has told, and
// for good when it will not (why): the worktree stays then.
export function worktreeArchiveNote(
  st: WorktreeStatus | null,
  why = '',
): string {
  if (!st) return why ? `目录会留着：${why}` : '正在检查这个目录…';
  if (st.blocker) return st.blocker;
  if (!st.exists) return 'worktree 目录已经不在了。';
  if (st.repos) return groupArchiveNote(st, st.repos);
  const parts: string[] = [];
  if (st.has_changes) parts.push('里面有未提交的改动，删除后找不回。');
  if (st.branch)
    parts.push(
      st.branch_merged
        ? `分支 ${st.branch} 已经合并，会一起删除。`
        : `分支 ${st.branch} 还没合并，会保留。`,
    );
  return parts.join('');
}

// The same for a project group's task, naming the repositories where something is lost or stays.
function groupArchiveNote(
  st: WorktreeStatus,
  repos: RepoWorktreeStatus[],
): string {
  const parts: string[] = [];
  const names = (list: RepoWorktreeStatus[]) =>
    list.map((r) => r.name).join('、');
  const changed = repos.filter((r) => r.has_changes);
  const kept = repos.filter((r) => !r.branch_merged);
  if (changed.length)
    parts.push(
      `${changed.length} 个仓库有未提交的改动，删除后找不回：${names(changed)}。`,
    );
  if (st.extra_files?.length)
    parts.push(`这些不属于任何仓库，也会删除：${st.extra_files.join('、')}。`);
  if (kept.length)
    parts.push(
      `${kept.length} 个仓库的分支 ${st.branch ?? ''} 还没合并，会保留：${names(kept)}。`,
    );
  const gone = repos.length - kept.length;
  if (gone)
    parts.push(
      `${kept.length ? '其余 ' : ''}${gone} 个仓库的分支没有新提交或已经合并，会一起删除。`,
    );
  return parts.join('');
}

export const canDeleteWorktree = (st: WorktreeStatus | null) =>
  !!st && !st.blocker;

// deleteOptions is what to ask riftd for when the user picked the worktree to go too, or did not. Changes made after
// the dialog was shown are not what the user agreed to lose.
export const deleteOptions = (
  picked: boolean,
  st: WorktreeStatus | null,
): DeleteOptions =>
  picked && st && canDeleteWorktree(st)
    ? { worktree: true, keepDirty: !st.has_changes }
    : {};
