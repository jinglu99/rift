import { describe, expect, it } from 'vitest';
import type { Boards } from '../../shared/board';
import { bossesOf } from '../../shared/bosses';
import { bossFold, bossWork } from '../../shared/bosswork';
import type { DeviceTask } from '../../shared/state';
import type { Task, Todo } from '../../shared/types';
import { aTask } from './testtask';

const now = new Date('2026-12-28T12:00:00Z');
const ago = (hours: number) =>
  new Date(now.getTime() - hours * 3_600_000).toISOString();

type Over = Partial<Task> & { on?: string; hours?: number };
const t = (id: string, { on = '', hours = 1, ...over }: Over = {}) =>
  ({
    ...aTask({
      id,
      title: id,
      parent_task_id: 'b',
      active_at: ago(hours),
      updated_at: ago(hours),
      ...over,
    }),
    device: on,
    key: on ? `${on}/${id}` : id,
  }) satisfies DeviceTask;
const boss = (over: Over = {}) =>
  t('b', {
    role: 'boss',
    category_id: 'work',
    parent_task_id: undefined,
    ...over,
  });
const online = (d: string) => d !== 'away';
const theBoss = (tasks: DeviceTask[]) =>
  bossesOf({ tasks, categories: {}, order: [''], online, now })[0];
const work = (tasks: DeviceTask[], boards: Boards = {}) =>
  bossWork(theBoss([boss(), ...tasks]), boards, online);
const ids = (rows: { task: DeviceTask }[]) => rows.map((r) => r.task.id);
// The board says of the task that it is done and there to be looked at.
const ready = (task_id: string, over: Partial<Todo> = {}): Boards => ({
  '': {
    todos: [
      { id: 'x', title: 'x', task_id, column: 'you', wait: 'test', ...over },
    ] as Todo[],
  },
});
const going = (n: number) =>
  Array.from({ length: n }, (_, i) =>
    t(`g${i}`, { status: 'running', hours: i }),
  );

describe('bossWork', () => {
  it('has nothing for a boss that gave nothing away', () => {
    expect(work([])).toEqual({
      waiting: 0,
      running: 0,
      first: [],
      rest: [],
      open: [],
      done: [],
      more: '',
      less: '收起刚做完的',
    });
  });

  it('shows three that go on, and says how many more do', () => {
    expect(work(going(3)).more).toBe('');
    const w = work(going(4));
    expect([ids(w.first), ids(w.rest)]).toEqual([['g0', 'g1', 'g2'], ['g3']]);
    expect([w.running, w.more, w.less]).toEqual([
      4,
      '还有 1 件在做',
      '收起多出的 1 件',
    ]);
  });

  it('never puts what waits for the user behind the line', () => {
    const w = work([
      ...going(2),
      ...[1, 2, 3, 4, 5].map((i) =>
        t(`w${i}`, { status: 'waiting', hours: i }),
      ),
    ]);
    expect(ids(w.first)).toEqual(['w1', 'w2', 'w3', 'w4', 'w5']);
    expect(w.first.every((r) => r.yours)).toBe(true);
    expect([w.waiting, w.running, w.more]).toEqual([5, 2, '还有 2 件在做']);
  });

  it('counts what failed as waiting for the user, after what asks', () => {
    const w = work([
      ...going(1),
      t('failed', { status: 'error', hours: 0 }),
      t('asks', { status: 'waiting', hours: 5 }),
    ]);
    expect(ids(w.first)).toEqual(['asks', 'failed', 'g0']);
    expect(w.first.map((r) => r.yours)).toEqual([true, true, false]);
    expect([w.waiting, w.running]).toEqual([2, 1]);
  });

  it('counts what is there to be looked at, however long ago it was done', () => {
    const old = t('old', { hours: 50 });
    const w = work([old, t('done')], ready('old'));
    expect(w.first).toEqual([
      {
        task: old,
        yours: true,
        ask: '做好了，你看一下',
        thing: expect.objectContaining({ id: 'x', device: '' }),
      },
    ]);
    expect([w.waiting, ids(w.rest), w.more]).toEqual([
      1,
      ['done'],
      '刚做完 1 件',
    ]);
    // It is at it again, or the user has looked.
    const again = work([t('old', { status: 'running' })], ready('old'));
    expect([again.waiting, again.running]).toEqual([0, 1]);
    const seen = work([old], ready('old', { column: 'done', wait: undefined }));
    expect([seen.waiting, seen.first, seen.rest]).toEqual([0, [], []]);
  });

  it('has what is done in one line that takes no room from the others', () => {
    const w = work([...going(4), t('d1'), t('d2'), t('stale', { hours: 30 })]);
    expect(ids(w.first)).toEqual(['g0', 'g1', 'g2']);
    expect(ids(w.rest)).toEqual(['g3', 'd1', 'd2']);
    expect(w.more).toBe('还有 1 件在做，刚做完 2 件');
    const over = work([t('d1'), t('d2')]);
    expect([over.first, over.more, over.less]).toEqual([
      [],
      '刚做完 2 件',
      '收起刚做完的',
    ]);
  });

  it('does not take what is away or was stopped for done or going on', () => {
    const w = work([
      t('stopped', { status: 'interrupted' }),
      t('off', { on: 'away', status: 'running' }),
      t('off too', { on: 'away', status: 'error', hours: 2 }),
      ...going(2),
    ]);
    expect(ids(w.first)).toEqual(['g0', 'g1', 'off']);
    expect(ids(w.rest)).toEqual(['off too', 'stopped']);
    expect([w.waiting, w.running, w.more]).toEqual([
      0,
      2,
      '还有 1 件离线，1 件停下了',
    ]);
  });

  it('counts a question of the boss itself, which is no row', () => {
    const b = theBoss([
      boss({ status: 'waiting' }),
      t('x', { status: 'error' }),
    ]);
    const w = bossWork(b, {}, online);
    expect([w.waiting, ids(w.first)]).toEqual([2, ['x']]);
  });
});

describe('bossFold', () => {
  it('stays the same when the boss moves to another device', () => {
    const here = bossFold(theBoss([boss()]));
    expect(bossFold(theBoss([boss({ on: 'd1' })]))).toBe(here);
    expect(bossFold(theBoss([boss({ category_id: 'home' })]))).not.toBe(here);
  });
});
