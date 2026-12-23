import { describe, expect, it } from 'vitest';
import { placesOf, sameProjects } from '../../shared/sameproject';
import type { DeviceTask } from '../../shared/state';
import type { Project, Task } from '../../shared/types';
import {
  bulkDelete,
  bulkPlan,
  bulkResult,
  choose,
  isFiltered,
  noFilter,
  projectChoices,
  sortBy,
  tableRows,
  type TableFilter,
  type TableSort,
  undoOf,
  whereOffline,
  withWorktree,
} from '../../shared/sessiontable';
import { aTask } from './testtask';

const now = new Date('2026-12-22T12:00:00Z');
const daysAgo = (n: number) =>
  new Date(now.getTime() - n * 86_400_000).toISOString();

const t = (
  id: string,
  over: Partial<Task> & { device?: string } = {},
): DeviceTask => {
  const { device = '', ...rest } = over;
  return {
    ...aTask({ id, title: id, workdir: '/me/rift', ...rest }),
    device,
    key: device ? `${device}/${id}` : id,
  };
};
const project = (path: string, repo?: string): Project => ({
  path,
  name: path.split('/').pop()!,
  default_name: true,
  init_script: '',
  group: { mode: 'auto' },
  ...(repo ? { repo } : {}),
});
const projects = {
  '': [project('/me/rift', 'github.com/x/rift'), project('/me/dev')],
  d1: [project('/srv/rift', 'github.com/x/rift')],
};
const sameOf = (tasks: DeviceTask[]) =>
  sameProjects(placesOf(tasks, projects), ['', 'd1'], 'd0');

const newestFirst: TableSort = { by: 'activity', up: false };
function rows(
  tasks: DeviceTask[],
  filter: Partial<TableFilter> = {},
  sort = newestFirst,
) {
  return tableRows(
    tasks,
    { ...noFilter, ...filter },
    sort,
    sameOf(tasks),
    now,
  ).map((x) => x.key);
}

describe('tableRows', () => {
  const tasks = [
    t('b', {
      title: 'Bee',
      updated_at: daysAgo(1),
      created_at: daysAgo(40),
    }),
    t('a', {
      updated_at: daysAgo(31),
      created_at: daysAgo(32),
      archived: true,
    }),
    t('c', {
      device: 'd1',
      workdir: '/w/rift-1',
      worktree_of: '/srv/rift',
      updated_at: daysAgo(8),
      created_at: daysAgo(9),
    }),
    t('你好', {
      chat: true,
      workdir: '/me/chats/1',
      updated_at: daysAgo(100),
      created_at: daysAgo(100),
    }),
  ];

  it.each<[string, Partial<TableFilter>, string[]]>([
    ['everything, archived or not', {}, ['b', 'd1/c', 'a', '你好']],
    ['one device', { device: 'd1' }, ['d1/c']],
    ['this device', { device: '' }, ['b', 'a', '你好']],
    [
      'a project on every device, with its worktrees',
      { project: 'repo:github.com/x/rift#' },
      ['b', 'd1/c', 'a'],
    ],
    ['chats', { project: 'chats' }, ['你好']],
    ['not archived', { state: 'open' }, ['b', 'd1/c', '你好']],
    ['archived', { state: 'archived' }, ['a']],
    ['idle for a week', { idleDays: 7 }, ['d1/c', 'a', '你好']],
    ['idle for 90 days', { idleDays: 90 }, ['你好']],
    ['a part of the title, in any case', { title: ' bE ' }, ['b']],
    ['all of it together', { device: '', state: 'archived', title: 'b' }, []],
  ])('shows %s', (_what, filter, want) => {
    expect(rows(tasks, filter)).toEqual(want);
  });

  it.each<[string, TableSort, string[]]>([
    [
      'least recently used first',
      { by: 'activity', up: true },
      ['你好', 'a', 'd1/c', 'b'],
    ],
    ['newest first', { by: 'created', up: false }, ['d1/c', 'a', 'b', '你好']],
    ['by title', { by: 'title', up: true }, ['你好', 'a', 'b', 'd1/c']],
    [
      'by title, backwards',
      { by: 'title', up: false },
      ['d1/c', 'b', 'a', '你好'],
    ],
  ])('sorts %s', (_what, sort, want) => {
    expect(rows(tasks, {}, sort)).toEqual(want);
  });

  it('keeps equal ones in one order, however they come in', () => {
    const same = [t('y'), t('x'), t('z')].map((x) => ({ ...x, title: '你好' }));
    const by: TableSort = { by: 'title', up: true };
    expect(rows(same, {}, by)).toEqual(['x', 'y', 'z']);
    expect(rows(same.toReversed(), {}, by)).toEqual(['x', 'y', 'z']);
  });
});

describe('isFiltered', () => {
  it.each<[boolean, Partial<TableFilter>]>([
    [false, {}],
    [false, { device: undefined, project: undefined, title: ' ' }],
    [true, { device: '' }],
    [true, { project: 'chats' }],
    [true, { state: 'open' }],
    [true, { idleDays: 7 }],
    [true, { title: 'a' }],
  ])('is %s for %j', (want, f) => {
    expect(isFiltered({ ...noFilter, ...f })).toBe(want);
  });
});

describe('sortBy', () => {
  it('starts names from the top and times from the newest, and turns round on a second click', () => {
    expect(sortBy(newestFirst, 'title')).toEqual({ by: 'title', up: true });
    expect(sortBy({ by: 'title', up: true }, 'title')).toEqual({
      by: 'title',
      up: false,
    });
    expect(sortBy({ by: 'title', up: true }, 'created')).toEqual({
      by: 'created',
      up: false,
    });
    expect(sortBy(newestFirst, 'activity')).toEqual({
      by: 'activity',
      up: true,
    });
  });
});

describe('projectChoices', () => {
  it('lists chats and the projects that have tasks, each once', () => {
    const tasks = [
      t('1'),
      t('2', { device: 'd1', workdir: '/srv/rift' }),
      t('3', { workdir: '/me/other' }),
      t('4', { chat: true, workdir: '/me/chats/1' }),
      t('5', { workdir: '/me/阿里' }),
    ];
    expect(projectChoices(tasks, sameOf(tasks))).toEqual([
      { key: 'chats', name: '对话' },
      { key: 'name:阿里', name: '阿里' },
      { key: 'name:other', name: 'other' },
      { key: 'repo:github.com/x/rift#', name: 'rift' },
    ]);
    expect(projectChoices([tasks[0]], sameOf([tasks[0]]))).toEqual([
      { key: 'repo:github.com/x/rift#', name: 'rift' },
    ]);
  });
});

describe('whereOffline', () => {
  const name = (d: string) => ({ d1: 'Astra', d2: 'mini' })[d] ?? '本机';
  it.each<[string, DeviceTask[], string]>([
    ['nothing', [t('1')], ''],
    [
      'one device by name',
      [t('1'), t('2', { device: 'd1' }), t('3', { device: 'd1' })],
      '2 个在离线的 Astra 上',
    ],
    [
      'several devices by how many',
      [t('2', { device: 'd1' }), t('3', { device: 'd2' })],
      '2 个在 2 台离线的设备上',
    ],
  ])('says %s', (_what, tasks, want) => {
    expect(whereOffline(tasks, (d) => d === '', name)).toBe(want);
  });
});

describe('choose', () => {
  const table = [t('1'), t('2'), t('3', { device: 'd1' }), t('4')];
  const pick = (...keys: string[]) =>
    choose(table, new Set(keys), (d) => d === '');
  const keys = (list: DeviceTask[]) => list.map((x) => x.key);

  it('takes only what is in the table and can be reached', () => {
    const c = pick('1', 'd1/3', 'gone from the table');
    expect(keys(c.open)).toEqual(['1', '2', '4']);
    expect(keys(c.chosen)).toEqual(['1']);
    expect(c.all).toBe(false);
  });

  it('says when all that can be reached is picked', () => {
    expect(pick('1', '2', '4').all).toBe(true);
    expect(choose([], new Set(), () => true).all).toBe(false);
  });
});

describe('withWorktree', () => {
  const tree = t('1', { worktree_of: '/me/rift' });
  const theirs = t('2', { worktree_of: '/me/rift', device: 'd2' });
  const which = (asked: boolean) =>
    [t('3'), tree, theirs]
      .filter(withWorktree(asked, (d) => d !== 'd2'))
      .map((x) => x.id);
  it('takes worktrees only when asked to, and only on the user’s own devices', () => {
    expect(which(false)).toEqual([]);
    expect(which(true)).toEqual(['1']);
  });
});

describe('undoOf', () => {
  const now = [
    t('old', { archived: true }),
    t('done', { archived: true }),
    t('back since'),
  ];
  const undo = (verb: 'delete' | 'archive' | 'unarchive', done: string[]) => {
    const u = undoOf({ verb, done }, now);
    return u && [u.verb, ...u.plan.take.map((x) => x.key)];
  };
  it('takes back exactly what was done, not what else looks the same', () => {
    expect(undo('archive', ['done'])).toEqual(['unarchive', 'done']);
    expect(undo('unarchive', ['back since'])).toEqual([
      'archive',
      'back since',
    ]);
  });
  it('leaves alone what changed or went since', () => {
    expect(undo('archive', ['done', 'back since', 'gone'])).toEqual([
      'unarchive',
      'done',
    ]);
    expect(undo('archive', ['back since'])).toBeNull();
  });
  it('cannot bring back what was deleted', () => {
    expect(undo('delete', ['done', 'back since'])).toBeNull();
  });
});

describe('bulkPlan', () => {
  const tasks = [
    t('done'),
    t('run', { status: 'running' }),
    t('mine', { status: 'waiting' }),
    t('lins', {
      status: 'waiting',
      created_by: 'u_lin',
      created_by_name: '小林',
    }),
    t('chat', { chat: true }),
    t('old', { archived: true }),
    t('oldchat', { archived: true, chat: true }),
    t('away', { device: 'd1' }),
  ];
  const plan = (verb: 'delete' | 'archive' | 'unarchive') => {
    const p = bulkPlan(verb, tasks, 'u_me', (d) => d === '');
    return { take: p.take.map((x) => x.id), skipped: p.skipped };
  };

  it('deletes all but what is at work or out of reach', () => {
    expect(plan('delete')).toEqual({
      take: ['done', 'chat', 'old', 'oldchat'],
      skipped: ['正在运行', '在等你处理', '在等小林处理', '在离线设备上'],
    });
  });

  it('archives tasks only: a chat would lose its folder', () => {
    expect(plan('archive')).toEqual({
      take: ['done'],
      skipped: [
        '正在运行',
        '在等你处理',
        '在等小林处理',
        '是对话，要单独归档',
        '已经归档',
        '是对话，要单独归档',
        '在离线设备上',
      ],
    });
  });

  it('brings back archived tasks, never chats', () => {
    expect(plan('unarchive')).toEqual({
      take: ['old'],
      skipped: [
        '没有归档',
        '没有归档',
        '没有归档',
        '没有归档',
        '没有归档',
        '是对话，归档后不能恢复',
        '在离线设备上',
      ],
    });
  });
});

describe('bulkDelete', () => {
  const ask = (tasks: DeviceTask[], picked = tasks) =>
    bulkDelete(
      bulkPlan('delete', picked, 'u_me', () => true),
      tasks,
      'u_me',
      (d) => d !== 'd2',
    );

  it('says what goes with them, who made them and what stays', () => {
    const tasks = [
      t('1'),
      t('2', { chat: true, workdir: '/me/chats/1' }),
      t('3', { chat: true, workdir: '/me/chats/2' }),
      // Archiving it has deleted its folder.
      t('4', { chat: true, workdir: '/me/chats/3', archived: true }),
      t('5', { created_by: 'u_lin', created_by_name: '小林' }),
      t('6', { status: 'running' }),
    ];
    expect(ask(tasks)).toEqual({
      title: '删除 5 个任务和对话？',
      list: [
        '2 个对话的文件夹和里面的文件会一起删掉',
        '1 个是小林建的',
        '另外选中的 1 个正在运行，不会删',
      ],
      worktrees: 0,
      claude: true,
      confirm: '删除 5 个',
    });
  });

  it('counts a chat’s folder only when nothing left behind uses it', () => {
    const tasks = [
      t('1', { chat: true, workdir: '/me/chats/1' }),
      t('2', { chat: true, workdir: '/me/chats/1' }),
    ];
    expect(ask(tasks, [tasks[0]]).list).toEqual([
      '1 个对话的文件夹还有别的任务或对话在用，会保留',
    ]);
    expect(ask(tasks).list).toEqual(['2 个对话的文件夹和里面的文件会一起删掉']);
  });

  it('points out what the user has pinned', () => {
    const pin = { pinned_at: '2026-12-01T00:00:00Z' };
    const tasks = [
      t('1', pin),
      t('2', pin),
      t('3'),
      // Somebody else's pin is theirs.
      t('4', { ...pin, created_by: 'u_lin', created_by_name: '小林' }),
    ];
    expect(ask(tasks).list).toEqual(['2 个是你置顶的', '1 个是小林建的']);
  });

  it('names only what there is', () => {
    expect(ask([t('1')]).title).toBe('删除 1 个任务？');
    const chat = t('1', { chat: true, agent: 'agy' });
    expect(ask([chat])).toMatchObject({
      title: '删除 1 个对话？',
      claude: false,
    });
  });

  it('puts several makers and several reasons together', () => {
    const tasks = [
      t('1', { created_by: 'u_lin', created_by_name: '小林' }),
      t('2', { created_by: 'u_chen', created_by_name: '小陈' }),
      t('3', { created_by: 'u_lin', created_by_name: '小林' }),
      t('4', { status: 'running' }),
      t('5', { status: 'waiting' }),
      t('6', { status: 'running' }),
    ];
    expect(ask(tasks).list).toEqual([
      '3 个是别人建的：小林、小陈',
      '另外选中的 3 个不会删：2 个正在运行，1 个在等你处理',
    ]);
  });

  it('offers the worktrees of the user’s own devices, each folder once', () => {
    const tree = { worktree_of: '/me/rift' };
    const tasks = [
      t('1', { ...tree, workdir: '/w/1' }),
      t('2', { ...tree, workdir: '/w/1' }),
      t('3', { ...tree, workdir: '/w/3', device: 'd1' }),
      t('4', { ...tree, workdir: '/w/4', device: 'd2' }),
      t('5', { ...tree, workdir: '/w/5', status: 'running' }),
    ];
    expect(ask(tasks).worktrees).toBe(2);
  });
});

describe('bulkResult', () => {
  it.each<[Parameters<typeof bulkResult>, string]>([
    [['delete', 3, [], []], '删掉了 3 个。'],
    [
      ['delete', 2, ['后台还有命令在运行'], []],
      '删掉了 2 个，1 个没删掉：后台还有命令在运行。',
    ],
    [
      ['delete', 0, ['断开了', '没有权限', '断开了'], []],
      '3 个没删掉：断开了（2 个），没有权限（1 个）。',
    ],
    [
      [
        'archive',
        5,
        [],
        ['是对话，要单独归档', '正在运行', '是对话，要单独归档'],
      ],
      '归档了 5 个。跳过 3 个：2 个是对话，要单独归档；1 个正在运行。',
    ],
    [
      ['unarchive', 1, ['断开了'], ['没有归档']],
      '取消归档了 1 个，1 个没做成：断开了。跳过 1 个：没有归档。',
    ],
  ])('%j', (args, want) => {
    expect(bulkResult(...args)).toBe(want);
  });
});
