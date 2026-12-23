import { describe, expect, it } from 'vitest';
import type { WorktreeOptions } from '../../shared/types';
import {
  addresses,
  canCarryRepo,
  freshChoice,
  GROUP_KEY,
  groupHint,
  groupLabel,
  groupRequest,
  readChoice,
  rememberChoice,
  reposLabel,
} from './groupworktree';

const opts: WorktreeOptions = {
  ok: true,
  has_changes: false,
  root: '/me/Rift/worktrees',
  repos: [
    { name: 'api', current: 'main', base: 'origin/main', has_changes: true },
    { name: 'web', current: 'dev', base: 'origin/dev', has_changes: false },
    { name: 'raw', has_changes: true },
    { name: 'new', reason: '正在下载', has_changes: false },
  ],
};

const store = (init: Record<string, string> = {}) => {
  const m = new Map(Object.entries(init));
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
  };
};

describe('groupRequest', () => {
  it('takes every repository that can, each from its default branch', () => {
    expect(groupRequest(opts, ' rift/x ', freshChoice)).toEqual({
      branch: 'rift/x',
      repos: [
        { name: 'api', base: 'origin/main' },
        { name: 'web', base: 'origin/dev' },
        { name: 'raw' },
      ],
    });
  });

  it('leaves out what was taken off and sends the branch picked for one', () => {
    expect(
      groupRequest(opts, 'x', {
        ...freshChoice,
        off: ['web', 'raw'],
        base: { api: ' main ' },
        carry: { api: true },
      }),
    ).toEqual({
      branch: 'x',
      repos: [{ name: 'api', base: 'main', carry_changes: true }],
    });
  });

  it('never carries changes onto another branch', () => {
    const c = { ...freshChoice, off: ['web', 'raw'], carry: { api: true } };
    expect(groupRequest(opts, 'x', c)?.repos).toEqual([
      { name: 'api', base: 'origin/main' },
    ]);
    expect(canCarryRepo(opts.repos![2], freshChoice)).toBe(true);
    expect(canCarryRepo(opts.repos![1], freshChoice)).toBe(false);
  });

  it('asks for nothing when off, unknown or refused', () => {
    expect(
      groupRequest(opts, 'x', { ...freshChoice, on: false }),
    ).toBeUndefined();
    expect(groupRequest(null, 'x', freshChoice)).toBeUndefined();
    expect(
      groupRequest({ ...opts, ok: false }, 'x', freshChoice),
    ).toBeUndefined();
  });

  it('keeps an empty selection apart from no choice, which would mean all', () => {
    const off = ['api', 'web', 'raw'];
    expect(groupRequest(opts, 'x', { ...freshChoice, off })?.repos).toEqual([]);
  });
});

describe('the remembered choice', () => {
  it('is per device and group, and forgets branches', () => {
    const s = store();
    expect(readChoice(s, '', '/dev')).toEqual(freshChoice);
    rememberChoice(s, '', '/dev', {
      on: false,
      off: ['web'],
      base: { api: 'main' },
      carry: { api: true },
    });
    expect(readChoice(s, '', '/dev')).toEqual({
      ...freshChoice,
      on: false,
      off: ['web'],
    });
    expect(readChoice(s, 'd_B', '/dev')).toEqual(freshChoice);
  });

  it('starts fresh when what is stored cannot be read', () => {
    for (const bad of ['{', '[]', 'null', '{"\\n/dev":{"off":3}}'])
      expect(readChoice(store({ [GROUP_KEY]: bad }), '', '/dev')).toEqual(
        freshChoice,
      );
  });
});

describe('labels', () => {
  it('name the number of repositories and the branch they share', () => {
    expect(groupLabel({ multi_repo: true, repos: [] })).toBe(
      '项目组 · 0 个仓库',
    );
    expect(groupLabel({})).toBe('');
    expect(
      reposLabel([
        { name: 'a', branch: 'x' },
        { name: 'b', branch: 'x' },
      ]),
    ).toBe('2 个仓库 · x');
    expect(
      reposLabel([
        { name: 'a', branch: 'x' },
        { name: 'b', commit: 'abc1234' },
      ]),
    ).toBe('2 个仓库 · 分支不同');
    expect(groupHint({ ...opts, ok: false, reason: '没有仓库' }, '')).toBe(
      '没有仓库',
    );
  });

  it('read one address per line', () => {
    expect(addresses(' a \n\n b\n')).toEqual(['a', 'b']);
  });
});
