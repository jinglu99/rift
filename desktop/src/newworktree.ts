import type {
  NewWorktree,
  WorktreeOptions,
  WorktreeStatus,
} from '../../shared/types';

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

export function worktreeHint(
  opts: WorktreeOptions | null,
  error: string,
): string {
  if (error) return `没能检查：${error}`;
  if (!opts) return '正在检查…';
  if (!opts.ok) return opts.reason ?? '不能新建 worktree';
  return `在新分支的独立目录里工作，放在 ${opts.root ?? ''}`;
}

// What the archive dialog says about deleting a worktree task's worktree.
export function worktreeArchiveNote(st: WorktreeStatus): string {
  if (st.blocker) return st.blocker;
  if (!st.exists) return 'worktree 目录已经不在了。';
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
