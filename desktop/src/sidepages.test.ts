import { describe, expect, it } from 'vitest';
import type { Boards } from '../../shared/board';
import { bossesOf, onDevice, underBosses } from '../../shared/bosses';
import { bossWork } from '../../shared/bosswork';
import { freshSeen } from '../../shared/seen';
import {
  aboutRows,
  allTold,
  asSidePage,
  givenLine,
  givenNote,
  pageMarks,
  pageOf,
  turnTo,
} from '../../shared/sidepages';
import type { DeviceTask } from '../../shared/state';
import type { Task, Todo } from '../../shared/types';
import { aTask } from './testtask';

const now = new Date('2026-12-31T12:00:00Z');
const ago = (hours: number) =>
  new Date(now.getTime() - hours * 3_600_000).toISOString();

type Over = Partial<Task> & { on?: string; hours?: number };
const t = (id: string, { on = '', hours = 1, ...over }: Over = {}) =>
  ({
    ...aTask({
      id,
      title: id,
      workdir: '/app',
      active_at: ago(hours),
      updated_at: ago(hours),
      ...over,
    }),
    device: on,
    key: on ? `${on}/${id}` : id,
  }) satisfies DeviceTask;
const boss = (over: Over = {}) =>
  t('b', { title: '小北', role: 'boss', category_id: 'work', ...over });
const given = (id: string, over: Over = {}) =>
  t(id, { parent_task_id: 'b', ...over });

const online = (d: string) => d !== 'away';
const listed = (tasks: DeviceTask[], boards: Boards = {}, only?: string) =>
  bossesOf({ tasks, categories: {}, order: ['', 'box'], online, now }).map(
    (all) => {
      const b = only === undefined ? all : onDevice(all, only, online);
      const shown = bossWork(b, boards, online, {}, now);
      return { ...b, waiting: shown.waiting, running: shown.running, shown };
    },
  );
const ready = (task_id: string, over: Partial<Todo> = {}): Boards => ({
  '': {
    todos: [
      { id: 'x', title: 'x', task_id, column: 'you', wait: 'test', ...over },
    ] as Todo[],
  },
});

describe('the page a task is on', () => {
  const tasks = [
    boss(),
    t('talk', { role: 'boss_chat', category_id: 'work' }),
    given('new'),
    given('g1'),
    given('g2'),
    given('g3'),
    given('old', { hours: 30 }),
    t('helper', { parent_task_id: 'new' }),
    t('mine'),
    t('chat', { chat: true }),
  ];
  const on = (id: string, all = tasks) =>
    pageOf(all.find((x) => x.id === id)!, listed(all));

  it('is that of the bosses for them, the talks with them and what is listed below them', () => {
    expect(['b', 'talk', 'new', 'g3'].map((id) => on(id))).toEqual(
      Array(4).fill('bosses'),
    );
  });

  it('is that of the tasks for what the user began, and for what is in its project only', () => {
    expect(['mine', 'chat', 'old', 'helper'].map((id) => on(id))).toEqual(
      Array(4).fill('tasks'),
    );
  });

  it('is that of the tasks once the boss is gone', () => {
    const left = [boss({ archived: true }), given('new')];
    expect(on('new', left)).toBe('tasks');
  });

  it('begins with the tasks, also for a stored value it does not know', () => {
    expect(['bosses', 'tasks', null, 'works', 3].map(asSidePage)).toEqual([
      'bosses',
      'tasks',
      'tasks',
      'tasks',
      'tasks',
    ]);
  });
});

describe('turning to a task that was opened', () => {
  const told = (marked: Record<string, number>, order = ['', 'box', 'away']) =>
    allTold(order, online, marked);
  it('is known once every device that is there has told its tasks', () => {
    expect(told({ '': 0 })).toBe(false);
    // One that is away tells nothing, and is not waited for.
    expect(told({ '': 0, box: 2 })).toBe(true);
    expect(told({}, [])).toBe(false);
  });

  it('waits only where another device may still say otherwise', () => {
    const job = given('job', { on: 'box' });
    expect(turnTo(job, listed([job]), false)).toBe(undefined);
    expect(turnTo(job, listed([job]), true)).toBe('tasks');
    expect(turnTo(job, listed([boss(), job]), false)).toBe('bosses');
    const talk = t('talk', { role: 'boss_chat', category_id: 'work' });
    expect(turnTo(talk, listed([talk]), false)).toBe(undefined);
    // Nobody gave this away.
    expect(turnTo(t('mine'), [], false)).toBe('tasks');
  });
});

describe('what goes back to a boss', () => {
  it('is what it gave away and what that gave away in turn', () => {
    const got = underBosses([
      boss(),
      given('a'),
      t('b1', { parent_task_id: 'a' }),
      t('b2', { parent_task_id: 'b1' }),
      t('mine'),
      t('child', { parent_task_id: 'mine' }),
      t('lost', { parent_task_id: 'nobody' }),
    ]);
    expect(Object.fromEntries(got)).toEqual({
      a: '小北',
      b1: '小北',
      b2: '小北',
    });
  });

  it('is nothing once the boss is put away, and ends for tasks in a circle', () => {
    expect(
      underBosses([
        boss({ archived: true }),
        given('a'),
        t('b1', { parent_task_id: 'a' }),
      ]).size,
    ).toBe(0);
    expect(
      underBosses([
        t('x', { parent_task_id: 'y' }),
        t('y', { parent_task_id: 'x' }),
      ]).size,
    ).toBe(0);
  });
});

describe('a boss while the list shows one device', () => {
  const tasks = [
    boss(),
    t('talk', { role: 'boss_chat', category_id: 'work', status: 'waiting' }),
    given('here', { status: 'running' }),
    given('there', { on: 'box', status: 'running' }),
    given('asks', { on: 'box', status: 'waiting' }),
  ];
  it('is there on any of them, with what is done on that one', () => {
    const [b] = listed(tasks, {}, 'box');
    expect(b.shown.first.map((r) => r.task.id).sort()).toEqual([
      'asks',
      'there',
    ]);
    expect(b).toMatchObject({ waiting: 1, running: 1, talks: [] });
    const [none] = listed(tasks, {}, 'away');
    expect(none).toMatchObject({ key: 'b', waiting: 0, running: 0 });
    expect(none.shown.first).toEqual([]);
  });

  it('counts what it asks itself only where it is', () => {
    const asks = [boss({ status: 'waiting' }), given('there', { on: 'box' })];
    expect(listed(asks, {}, '')[0].waiting).toBe(1);
    expect(listed(asks, {}, 'box')[0].waiting).toBe(0);
  });
});

describe('what a page is marked with', () => {
  const marks = (
    tasks: DeviceTask[],
    p: { boards?: Boards; device?: string; hidden?: string[] } = {},
  ) =>
    pageMarks({
      tasks,
      bosses: listed(tasks, p.boards, p.device),
      device: p.device,
      me: 'me',
      online,
      seen: freshSeen('me', now.getTime() - 2 * 3_600_000),
      hidden: new Set(p.hidden),
    });

  it('is what waits for the user on it', () => {
    expect(
      marks([boss(), given('a'), t('m', { status: 'waiting' })]).tasks,
    ).toBe('you');
    // At rest, but it is there to be looked at.
    expect(marks([boss(), given('a')], { boards: ready('a') })).toEqual({
      tasks: undefined,
      bosses: 'you',
    });
    expect(marks([boss({ status: 'waiting' })]).bosses).toBe('you');
  });

  it('is what was not looked at, where nothing waits', () => {
    expect(marks([boss({ hours: 5 }), t('m')])).toEqual({
      tasks: 'new',
      bosses: undefined,
    });
    expect(marks([boss({ hours: 5 }), given('a')])).toEqual({
      tasks: undefined,
      bosses: 'new',
    });
    expect(marks([boss({ hours: 5, unread: 2 })]).bosses).toBe('new');
  });

  it('leaves out other devices, hidden projects, the archive and what a boss told of', () => {
    expect(marks([boss(), t('m', { on: 'box' })], { device: '' }).tasks).toBe(
      undefined,
    );
    expect(marks([boss(), t('m')], { hidden: ['dir::/app'] }).tasks).toBe(
      undefined,
    );
    expect(marks([boss(), t('m', { archived: true })]).tasks).toBe(undefined);
    expect(
      marks([boss(), given('a'), t('h', { parent_task_id: 'a' })]).tasks,
    ).toBe(undefined);
    expect(
      marks([boss(), t('m', { on: 'away', status: 'waiting' })]).tasks,
    ).toBe(undefined);
  });
});

describe('the line for what bosses gave away in a project', () => {
  const line = (tasks: DeviceTask[], boards: Boards = {}) =>
    givenLine(
      { tasks, rows: [], more: 0, unseen: false },
      {
        about: aboutRows(listed([boss(), ...tasks], boards)),
        me: 'me',
        online,
      },
    );

  it('says how many there are, and hides nothing the user has to see to', () => {
    expect(line([given('a'), given('b1')])).toEqual({
      text: '总管派的 2 件',
      failed: '',
      yours: false,
    });
    expect(line([given('a'), given('e', { status: 'error' })])).toMatchObject({
      failed: '1 件出错',
      yours: false,
    });
    expect(line([given('a')], ready('a')).yours).toBe(true);
    // No boss lists it, but it asks all the same.
    expect(
      line([given('a'), t('h', { parent_task_id: 'a', status: 'waiting' })])
        .yours,
    ).toBe(true);
  });

  it('does not count what failed once the user ended it', () => {
    const e = given('e', { status: 'error', hours: 0.5 });
    expect(line([e], ready('e', { column: 'done' })).failed).toBe('');
  });

  it('says in a row what its state does not', () => {
    const about = (x: DeviceTask, boards: Boards) =>
      aboutRows(listed([boss(), x], boards)).get(x.key);
    const a = given('a');
    expect(givenNote(a, about(a, ready('a')), '')).toBe('等你看');
    expect(givenNote(a, about(a, ready('a', { ready: '走一遍' })), '')).toBe(
      '等你试',
    );
    const over = ready('a', { column: 'done' });
    expect(givenNote(a, about(a, over), '')).toBe('做好了');
    const runs = given('a', { status: 'running' });
    expect(givenNote(runs, undefined, '正在压缩首页大图')).toBe(
      '正在压缩首页大图',
    );
    expect(givenNote(runs, undefined, '')).toBe(undefined);
    expect(givenNote(given('a', { status: 'error' }), undefined, 'x')).toBe(
      undefined,
    );
  });
});
