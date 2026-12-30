import { describe, expect, it } from 'vitest';
import type { Boards } from '../../shared/board';
import { bossesOf } from '../../shared/bosses';
import { panelRow } from '../../shared/bosspanel';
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
      finished: 0,
      first: [],
      rest: [],
      older: 0,
      past: [],
      open: [],
      unchecked: [],
      done: [],
      lined: [],
      stopped: false,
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

  it('goes by when something last happened, whatever it is at', () => {
    const w = work(
      [
        t('asks', { status: 'waiting', hours: 6 }),
        t('going', { status: 'running', hours: 5 }),
        t('off', { on: 'away', status: 'interrupted', hours: 4 }),
        t('stopped', { status: 'interrupted', hours: 1 }),
        t('checked', { hours: 40 }),
        t('done', { hours: 2 }),
        t('failed', { status: 'error', hours: 3 }),
      ],
      ready('checked', { column: 'now', shows: 'finished' }),
    );
    expect(ids(w.first)).toEqual(['stopped', 'done', 'failed']);
    expect(ids(w.rest)).toEqual(['off', 'going', 'asks', 'checked']);
    // Those behind the line that wait for the user are known, for the line to say so.
    expect(w.rest.filter((r) => r.yours).map((r) => r.task.id)).toEqual([
      'asks',
    ]);
    expect([w.waiting, w.running, w.more]).toEqual([
      2,
      1,
      '查看更多，还有 4 件',
    ]);
    // Beside the conversation each kind has its own place.
    expect(ids(w.open)).toEqual(['asks', 'failed', 'going', 'off', 'stopped']);
    expect([ids(w.unchecked), ids(w.done)]).toEqual([['checked'], ['done']]);
  });

  // Decision 0279: what its board said last is still known, and is in no count.
  describe('with a device away whose board was seen', () => {
    const off = { at: ago(1) };
    const there = (id: string, over: Partial<Todo>, off_ = off): Boards => ({
      away: {
        off: off_,
        todos: [{ id: `x${id}`, title: `事 ${id}`, task_id: id, ...over }],
      } as Boards[string],
    });
    const say = (r: ReturnType<typeof work>['open'][0]) =>
      panelRow(r, {
        boss: theBoss([boss()]),
        online,
        deviceName: () => '书房电脑',
        doing: () => '',
        now,
      });

    it('has what waited then among what is open, not among what is over', () => {
      const w = work(
        [t('look', { on: 'away', hours: 90 })],
        there('look', { column: 'you', wait: 'test' }),
      );
      expect([w.waiting, ids(w.open), ids(w.done)]).toEqual([0, ['look'], []]);
      expect(w.open[0].yours).toBe(false);
      expect(say(w.open[0])).toMatchObject({
        look: 'away',
        text: '书房电脑离线，离线前：做好了，等你看',
      });
      expect(say(w.open[0]).act).toBeUndefined();
    });

    it('does not count what was finished then', () => {
      const w = work(
        [t('f', { on: 'away' })],
        there('f', { column: 'now', shows: 'finished' }),
      );
      expect([w.finished, ids(w.unchecked)]).toEqual([0, ['f']]);
      expect(say(w.unchecked[0])).toMatchObject({ look: 'finished' });
      expect(say(w.unchecked[0]).act).toBeUndefined();
    });

    it('asks nothing while the device is back and has not told how things are', () => {
      const back = { at: ago(1), back: true };
      const at = (over: Partial<Todo>) => {
        const boards: Boards = {
          '': {
            off: back,
            todos: [{ id: 'x', title: 'x', task_id: 'k', ...over }],
          } as Boards[string],
        };
        return work([t('k')], boards);
      };
      const look = at({ column: 'you', wait: 'test' });
      expect([look.waiting, ids(look.open)]).toEqual([0, ['k']]);
      expect(say(look.open[0]).act).toBeUndefined();
      const done = at({ column: 'now', shows: 'finished' });
      expect(say(done.unchecked[0]).act).toBeUndefined();
    });

    it('leaves out what was not there for a week', () => {
      const w = work(
        [t('look', { on: 'away', hours: 300 })],
        there('look', { column: 'you', wait: 'test' }, {
          at: ago(290),
          long: true,
        } as typeof off),
      );
      expect(w.open).toEqual([]);
    });
  });

  it('does not move what goes on with every step', () => {
    const tasks = [
      t('g', { status: 'running', hours: 2, updated_at: ago(0) }),
      t('done', { hours: 1 }),
    ];
    expect(ids(work(tasks).first)).toEqual(['done', 'g']);
    // A device from before says no more than that.
    const old = t('old', { active_at: undefined, updated_at: ago(0) });
    expect(ids(work([...tasks, old]).first)).toEqual(['old', 'done', 'g']);
  });

  it('counts what failed as waiting for the user', () => {
    const w = work([
      ...going(1),
      t('failed', { status: 'error', hours: 0 }),
      t('asks', { status: 'waiting', hours: 5 }),
    ]);
    expect(ids(w.open)).toEqual(['asks', 'failed', 'g0']);
    expect(w.open.map((r) => r.yours)).toEqual([true, true, false]);
    expect([w.waiting, w.running]).toEqual([2, 1]);
  });

  it('counts what is there to be looked at, however long ago it was done', () => {
    const old = t('old', { hours: 50 });
    const w = work([old, t('done')], ready('old'));
    expect(w.first).toEqual([
      { task: t('done'), name: 'done', yours: false },
      {
        task: old,
        name: 'x',
        about: expect.objectContaining({ id: 'x' }),
        yours: true,
        ask: '做好了，你看一下',
        thing: expect.objectContaining({ id: 'x', device: '' }),
      },
    ]);
    expect([w.waiting, w.rest, w.more]).toEqual([1, [], '']);
    // It is at it again, or the user has looked.
    const again = work([t('old', { status: 'running' })], ready('old'));
    expect([again.waiting, again.running]).toEqual([0, 1]);
    const seen = work([old], ready('old', { column: 'done', wait: undefined }));
    expect([seen.waiting, seen.first, seen.rest]).toEqual([0, [], []]);
  });

  it('leaves out what was over long ago', () => {
    const w = work([t('d1'), t('d2', { hours: 2 }), t('stale', { hours: 30 })]);
    expect([ids(w.first), w.more]).toEqual([['d1', 'd2'], '']);
    // It can still be found by its name.
    expect(ids(w.past)).toEqual(['stale']);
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
    expect(ids(w.open)).toEqual(['g0', 'g1', 'off', 'off too', 'stopped']);
    expect([w.waiting, w.running, w.done]).toEqual([0, 2, []]);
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
    // Its device went away: it is in no count then (decision 0279), and not over for that.
    const gone = at('finished', { on: 'away' });
    expect(count(gone)).toEqual([0, 0, 0]);
    expect(ids(work(...gone).unchecked)).toEqual(['x']);
    expect(count(at('finished', { on: 'away', status: 'running' }))).toEqual([
      0, 0, 0,
    ]);
  });

  it('does not take what is finished on a device that is away for over', () => {
    const boards = ready('f', { column: 'now', shows: 'finished' });
    const w = work([t('f', { on: 'away' }), t('d')], boards);
    expect([ids(w.unchecked), ids(w.done)]).toEqual([['f'], ['d']]);
    expect(w.unchecked[0].stage).toBe('finished');
  });

  it('goes by what was last seen of it where its board is not here', () => {
    const last = { ...t('f', { on: 'away' }), unchecked: true };
    expect(ids(work([last]).unchecked)).toEqual(['f']);
    expect(work([last]).unchecked[0].stage).toBe('finished');
    expect(work([last]).finished).toBe(0);
    // A device that is there says so itself.
    const here = { ...t('f', { on: 'd1' }), unchecked: true };
    expect(ids(work([here]).unchecked)).toEqual([]);
  });

  it('keeps below the boss what the user has just ended, however old, to be taken back', () => {
    const done_at = ago(0);
    const thing = { id: 'x', task_id: 'f', state: 'done', done_at } as Todo;
    const boards = ready('f', { ...thing, column: 'done', shows: 'done' });
    const was = { ...thing, device: '', key: 'x' };
    const tasks = [t('f', { hours: 40 }), t('d')];
    const w = bossWork(theBoss([boss(), ...tasks]), boards, online, {
      x: { was, at: done_at },
    });
    expect([ids(w.unchecked), ids(w.done), ids(w.past)]).toEqual([
      [],
      ['d', 'f'],
      [],
    ]);
    expect(w.done.map((r) => !!r.ended)).toEqual([false, true]);
    // The app began anew since.
    expect(ids(work(tasks, boards).done)).toEqual(['d']);
  });

  it('has what is finished apart from what is over', () => {
    const boards = ready('f', { column: 'now', shows: 'finished' });
    const w = work([...going(4), t('f', { hours: 40 }), t('d')], boards);
    expect([ids(w.unchecked), ids(w.done)]).toEqual([['f'], ['d']]);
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
