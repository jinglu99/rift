import { describe, expect, it } from 'vitest';
import type { WorktreeOptions } from '../../shared/types';
import {
  addresses,
  baseSummary,
  canCarryRepo,
  chosenRepos,
  commonBase,
  freshChoice,
  GROUP_KEY,
  groupLabel,
  groupRequest,
  readChoice,
  readSort,
  rememberChoice,
  reposLabel,
  reposSummary,
  SORT_KEY,
  withBase,
} from '../../shared/groupworktree';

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

describe('where the branches start', () => {
  const c = { ...freshChoice, off: ['raw'] };
  it('names the common branch and how many others there are', () => {
    expect(baseSummary(chosenRepos(opts, c), c)).toBe(
      'origin/main 等 2 个分支',
    );
    const same = { ...c, base: { web: 'origin/main' } };
    expect(baseSummary(chosenRepos(opts, same), same)).toBe('origin/main');
    expect(commonBase([], c)).toBe('');
  });

  it('changes every repository that has the branch, and leaves the others at their default', () => {
    const picked = withBase(
      opts,
      { ...c, base: { web: 'old', api: 'old' } },
      { name: 'release', repos: ['api', 'raw', 'gone'] },
    );
    expect(picked.base).toEqual({ api: 'release', raw: 'release' });
    expect(picked.off).toEqual(['raw']);
    expect(groupRequest(opts, 'x', picked)?.repos).toEqual([
      { name: 'api', base: 'release' },
      { name: 'web', base: 'origin/dev' },
    ]);
  });

  it('counts the repositories', () => {
    expect(reposSummary(opts, freshChoice)).toBe('3 / 4 个仓库');
    expect(
      reposSummary({ ...opts, repos: opts.repos!.slice(0, 3) }, freshChoice),
    ).toBe('3 个仓库');
    expect(
      reposSummary(opts, { ...freshChoice, off: ['api', 'web', 'raw'] }),
    ).toBe('没选仓库');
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

describe('the order of branches', () => {
  it('is kept, and falls back where it makes no sense', () => {
    expect(readSort(store(), true)).toBe('shared');
    expect(readSort(store(), false)).toBe('recent');
    for (const group of [true, false])
      expect(readSort(store({ [SORT_KEY]: 'name' }), group)).toBe('name');
    expect(readSort(store({ [SORT_KEY]: 'shared' }), false)).toBe('recent');
    expect(readSort(store({ [SORT_KEY]: 'size' }), true)).toBe('shared');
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
  });

  it('read one address per line', () => {
    expect(addresses(' a \n\n b\n')).toEqual(['a', 'b']);
  });
});
