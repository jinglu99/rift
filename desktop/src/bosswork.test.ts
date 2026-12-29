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
const work = (
  tasks: DeviceTask[],
  boards: Boards = {},
  fresh?: (t: DeviceTask) => boolean,
) => bossWork(theBoss([boss(), ...tasks]), boards, online, fresh);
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
      finished: 0,
      first: [],
      rest: [],
      older: 0,
      open: [],
      unchecked: [],
      done: [],
      more: '',
      less: '收起',
    });
  });

  it('lists what waits for the network to go on once', () => {
    const cut = t('c', {
      status: 'interrupted',
      cut_off: { id: 'c1', cause: 'sleep', at: '', break: 'n', going: true },
    });
    const w = work([cut]);
    expect(ids(w.first)).toEqual(['c']);
    expect(ids(w.open)).toEqual(['c']);
  });

  it('shows three that go on, and says how many more do', () => {
    expect(work(going(3)).more).toBe('');
    const w = work(going(4));
    expect([ids(w.first), ids(w.rest)]).toEqual([['g0', 'g1', 'g2'], ['g3']]);
    expect([w.running, w.more, w.less]).toEqual([
      4,
      '查看更多，还有 1 件',
      '收起',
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
    expect([w.waiting, w.running, w.more]).toEqual([
      5,
      2,
      '查看更多，还有 2 件',
    ]);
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
      { task: t('done'), yours: false },
    ]);
    expect([w.waiting, w.rest, w.more]).toEqual([1, [], '']);
    // It is at it again, or the user has looked.
    const again = work([t('old', { status: 'running' })], ready('old'));
    expect([again.waiting, again.running]).toEqual([0, 1]);
    const seen = work([old], ready('old', { column: 'done', wait: undefined }));
    expect([seen.waiting, seen.first, seen.rest]).toEqual([0, [], []]);
  });

  it('has what is done after all others, and only room that is left', () => {
    const w = work([...going(4), t('d1'), t('d2'), t('stale', { hours: 30 })]);
    expect(ids(w.first)).toEqual(['g0', 'g1', 'g2']);
    expect(ids(w.rest)).toEqual(['g3', 'd1', 'd2']);
    expect(w.more).toBe('查看更多，还有 3 件');
    const over = work([t('d1'), t('d2')]);
    expect([ids(over.first), over.more]).toEqual([['d1', 'd2'], '']);
  });

  it('has what the user has not looked at before what was stopped, the last one first', () => {
    const tasks = [
      t('asks', { status: 'waiting' }),
      ...going(1),
      t('off', { on: 'away', status: 'interrupted' }),
      t('stopped', { status: 'interrupted' }),
      t('checked', { hours: 1 }),
      t('d1', { hours: 5 }),
      t('d2', { hours: 3 }),
      t('d0', { hours: 0 }),
    ];
    const boards = ready('checked', { column: 'now', shows: 'finished' });
    const w = work(tasks, boards, (x) =>
      ['d1', 'd2', 'checked', 'g0', 'asks'].includes(x.id),
    );
    // What waits and what goes on stay where they are.
    expect(ids(w.first)).toEqual(['asks', 'g0', 'checked']);
    expect(ids(w.rest)).toEqual(['d2', 'd1', 'off', 'stopped', 'd0']);
    // Once they have looked at all, it is as before.
    const calm = work(tasks, boards);
    const all = ['asks', 'g0', 'off', 'stopped', 'checked', 'd0', 'd2', 'd1'];
    expect(ids([...calm.first, ...calm.rest])).toEqual(all);
    // Beside the conversation each kind has its own place.
    expect(ids(w.open)).toEqual(ids(calm.open));
    expect(ids(w.unchecked)).toEqual(ids(calm.unchecked));
    expect(ids(w.done)).toEqual(ids(calm.done));
  });

  it('has what was over before only as far as the board has it', () => {
    const tasks = [t('d'), t('stale', { hours: 30 })];
    expect(work(tasks).older).toBe(0);
    expect(work(tasks, ready('stale', { column: 'done' })).older).toBe(1);
    // It came with the newest alone.
    expect(work(tasks, { '': { todos: [], more_done: true } }).older).toBe(1);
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
      '查看更多，还有 2 件',
    ]);
  });

  it('goes by the board about what is on it, so that all numbers are the same', () => {
    const at = (
      place: string,
      over: Over = {},
      thing: Partial<Todo> = {},
    ): [DeviceTask[], Boards] => [
      [t('x', over)],
      ready('x', { column: 'now', shows: place, ...thing } as Partial<Todo>),
    ];
    const count = ([tasks, boards]: [DeviceTask[], Boards]) => {
      const w = work(tasks, boards);
      return [w.waiting, w.running, w.finished];
    };
    const halted = { status: 'interrupted', hours: 90 } as const;
    // Stopped by the user or put off after a sleep, long ago: the board still has it wait.
    expect(count(at('you', halted, { wait: 'stopped' }))).toEqual([1, 0, 0]);
    const off = { id: 'c', break: 'x', at: ago(90), later: true };
    expect(count(at('you', { ...halted, cut_off: off }))).toEqual([1, 0, 0]);
    // It goes on as soon as there is a network.
    const net = { ...off, later: false, going: true };
    expect(count(at('now', { ...halted, cut_off: net, hours: 1 }))).toEqual([
      0, 1, 0,
    ]);
    // Put aside, it waits for nobody, whatever its conversation is at.
    expect(count(at('later', { ...halted, hours: 1 }))).toEqual([0, 0, 0]);
    expect(count(at('later', { status: 'error' }))).toEqual([0, 0, 0]);
    expect(count(at('finished', { hours: 90 }))).toEqual([0, 0, 1]);
    // At it again before the board says so.
    expect(count(at('finished', { status: 'running' }))).toEqual([0, 1, 0]);
    expect(count(at('finished', { on: 'away' }))).toEqual([0, 0, 0]);
  });

  it('has what is finished behind the line, apart from what is over', () => {
    const boards = ready('f', { column: 'now', shows: 'finished' });
    const w = work([...going(4), t('f', { hours: 40 }), t('d')], boards);
    expect([ids(w.unchecked), ids(w.done)]).toEqual([['f'], ['d']]);
    expect(ids(w.rest)).toEqual(['g3', 'f', 'd']);
    expect(w.unchecked[0]).toMatchObject({
      yours: false,
      stage: 'finished',
      ask: '还不能用，检查完叫你',
    });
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
