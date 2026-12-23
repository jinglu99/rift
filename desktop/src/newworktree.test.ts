import { describe, expect, it } from 'vitest';
import {
  canCarry,
  deleteOptions,
  worktreeArchiveNote,
  worktreeInfo,
  worktreeNote,
  worktreeRequest,
} from '../../shared/newworktree';
import type { WorktreeOptions, WorktreeStatus } from '../../shared/types';

const opts = (o: Partial<WorktreeOptions> = {}): WorktreeOptions => ({
  ok: true,
  default_branch: 'rift/a1b2c3',
  current: 'main',
  branches: ['main', 'feature', 'origin/dev'],
  has_changes: true,
  root: '/home/me/Rift/worktrees',
  ...o,
});

describe('worktreeRequest', () => {
  it('asks for nothing while the switch is off', () => {
    expect(
      worktreeRequest(opts(), {
        on: false,
        branch: 'x',
        base: '',
        carry: true,
      }),
    ).toBeUndefined();
  });
  it('asks for nothing when the project cannot have worktrees', () => {
    expect(
      worktreeRequest(opts({ ok: false }), {
        on: true,
        branch: 'x',
        base: '',
        carry: false,
      }),
    ).toBeUndefined();
  });
  it('sends the trimmed branch and the base the user picked', () => {
    expect(
      worktreeRequest(opts(), {
        on: true,
        branch: ' rift/x ',
        base: 'origin/dev',
        carry: false,
      }),
    ).toEqual({ branch: 'rift/x', base: 'origin/dev' });
  });
  it('carries changes only onto the current branch, and only when there are some', () => {
    const on = { on: true, branch: 'b', carry: true };
    expect(worktreeRequest(opts(), { ...on, base: 'main' })).toEqual({
      branch: 'b',
      base: 'main',
      carry_changes: true,
    });
    expect(worktreeRequest(opts(), { ...on, base: 'feature' })).toEqual({
      branch: 'b',
      base: 'feature',
    });
    expect(
      worktreeRequest(opts({ has_changes: false }), { ...on, base: 'main' }),
    ).toEqual({ branch: 'b', base: 'main' });
  });
  it('treats the empty base as the current HEAD', () => {
    expect(canCarry(opts({ current: '' }), '')).toBe(true);
    expect(canCarry(opts({ current: '' }), 'main')).toBe(false);
  });
});

describe('worktreeNote', () => {
  it('says why the switch cannot be on, or what off means', () => {
    expect(worktreeNote(null, '')).toBe('正在检查…');
    expect(worktreeNote(null, 'boom')).toBe('没能检查：boom');
    expect(
      worktreeNote(opts({ ok: false, reason: '任务目录不是 git 仓库' }), ''),
    ).toBe('任务目录不是 git 仓库');
    expect(worktreeNote(opts(), '')).toBe('直接改原目录里的文件');
    expect(worktreeInfo(opts())).toContain('/home/me/Rift/worktrees');
  });
});

describe('worktreeArchiveNote', () => {
  it('names what deleting loses', () => {
    expect(
      worktreeArchiveNote({
        exists: true,
        has_changes: true,
        branch: 'rift/x',
        branch_merged: false,
      }),
    ).toBe('里面有未提交的改动，删除后找不回。分支 rift/x 还没合并，会保留。');
    expect(
      worktreeArchiveNote({
        exists: true,
        has_changes: false,
        branch: 'rift/x',
        branch_merged: true,
      }),
    ).toBe('分支 rift/x 已经合并，会一起删除。');
    expect(
      worktreeArchiveNote({
        exists: false,
        has_changes: false,
        branch_merged: false,
      }),
    ).toBe('worktree 目录已经不在了。');
    expect(
      worktreeArchiveNote({
        exists: true,
        has_changes: false,
        branch: 'rift/x',
        branch_merged: false,
        blocker: '还有 1 个任务在用这个 worktree，不能删除',
      }),
    ).toBe('还有 1 个任务在用这个 worktree，不能删除');
  });
});

describe('a worktree nothing is known of yet', () => {
  it('stays, and the dialog says so', () => {
    expect(worktreeArchiveNote(null, '')).toBe('正在检查这个目录…');
    expect(worktreeArchiveNote(null, '只有设备主人能删除 worktree')).toBe(
      '目录会留着：只有设备主人能删除 worktree',
    );
  });
});

describe('deleteOptions', () => {
  const st = (o: Partial<WorktreeStatus> = {}): WorktreeStatus => ({
    exists: true,
    has_changes: false,
    branch_merged: false,
    ...o,
  });

  it('leaves the worktree alone unless it was picked and can go', () => {
    expect(deleteOptions(false, st())).toEqual({});
    expect(deleteOptions(true, null)).toEqual({});
    expect(deleteOptions(true, st({ blocker: '还有任务在用' }))).toEqual({});
  });
  it('keeps changes that were not there when the user agreed', () => {
    expect(deleteOptions(true, st())).toEqual({
      worktree: true,
      keepDirty: true,
    });
    expect(deleteOptions(true, st({ has_changes: true }))).toEqual({
      worktree: true,
      keepDirty: false,
    });
  });
});

describe("a project group's note", () => {
  const group = (o: Partial<WorktreeStatus>): WorktreeStatus => ({
    exists: true,
    has_changes: false,
    branch: 'rift/x',
    branch_merged: true,
    repos: [
      { name: 'api', has_changes: false, branch_merged: true },
      { name: 'web', has_changes: false, branch_merged: true },
    ],
    ...o,
  });
  it('says every branch goes when nothing is lost', () => {
    expect(worktreeArchiveNote(group({}))).toBe(
      '2 个仓库的分支没有新提交或已经合并，会一起删除。',
    );
  });
  it('names what is lost and what stays', () => {
    const note = worktreeArchiveNote(
      group({
        has_changes: true,
        branch_merged: false,
        repos: [
          { name: 'api', has_changes: true, branch_merged: true },
          { name: 'web', has_changes: false, branch_merged: false },
        ],
        extra_files: ['notes.txt'],
      }),
    );
    expect(note).toContain('1 个仓库有未提交的改动，删除后找不回：api。');
    expect(note).toContain('notes.txt');
    expect(note).toContain('1 个仓库的分支 rift/x 还没合并，会保留：web。');
    expect(note).toContain('其余 1 个仓库');
  });
  it('gives the reason first when it cannot be deleted', () => {
    expect(worktreeArchiveNote(group({ blocker: '还有任务在用' }))).toBe(
      '还有任务在用',
    );
  });
});
