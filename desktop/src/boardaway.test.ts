import { describe, expect, it } from 'vitest';
import {
  askAway,
  awayHead,
  awayNotes,
  longAway,
  offBar,
  offPlace,
  offRow,
  reachable,
  seenAt,
  wasText,
  whereOf,
} from '../../shared/boardaway';
import {
  ALL,
  type Boards,
  changeFor,
  columnsOf,
  headline,
  kindOf,
  type Off,
  tabsOf,
  type Thing,
  things,
} from '../../shared/board';
import { inPlace } from '../../shared/ended';
import { columnHead } from '../../shared/line';
import { readLong, takenHow } from '../../shared/settled';
import { boardNotes } from '../../shared/outofsight';
import type { Category, Device, Todo } from '../../shared/types';

const now = new Date('2026-12-30T16:00:00');
const at = new Date('2026-12-30T14:05:00').toISOString();
const off: Off = { at };
const todo = (id: string, over: Partial<Todo> = {}): Todo => ({
  id,
  title: `事 ${id}`,
  state: 'next',
  created_at: at,
  updated_at: at,
  version: 3,
  column: 'next',
  ...over,
});
const test_ = { column: 'you', wait: 'test', state: 'doing' } as const;
const doing = { column: 'now', state: 'doing' } as const;
const thing = (over: Partial<Todo> = {}, o: Off | null = off): Thing => ({
  ...todo('a', over),
  device: 'd1',
  key: 'd1/a',
  ...(o ? { off: o } : {}),
});
const name = (d: string) =>
  ({ '': '本机', d1: '书房电脑', d2: '客厅电脑', d3: '旧笔记本' })[d] ?? d;
const ids = (l: Thing[]) => l.map((t) => t.id);

describe('a thing of a device that is away', () => {
  it.each<[string, Partial<Todo>, string]>([
    ['is to be tried', test_, '做好了，等你看'],
    [
      'is to be decided',
      { ...test_, decide: '要不要收费' },
      '要你定：要不要收费',
    ],
    ['asks a yes', { column: 'you', wait: 'major' }, '要你同意才开始'],
    [
      'asks something',
      { ...doing, column: 'you', wait: 'ask' },
      '有一步要你批准',
    ],
    [
      'broke',
      { ...doing, column: 'you', wait: 'stopped', halt: { why: 'error' } },
      '出错停下了',
    ],
    ['came due', { column: 'you', wait: 'remind' }, '到了你说的日子'],
    [
      'goes on',
      { ...doing, card: { doing: '正在检查手机版' } },
      '正在检查手机版',
    ],
    ['goes on and says nothing', doing, '正在做'],
    ['is stuck', { ...doing, card: { blocked: '缺密钥' } }, '卡住了：缺密钥'],
    ['is finished', { ...doing, shows: 'finished' }, '做完了，还没检查'],
    ['is next', { why: '好找' }, '还没人做'],
    [
      'goes to another device',
      {
        why: '好找',
        moving: { device_id: 'd2', task_id: 't_1', at, device: '客厅电脑' },
      },
      '正在交给「客厅电脑」',
    ],
    ['is agreed to', { approved: true, major: 'x' }, '你同意了，还没开始'],
    ['is put aside', { state: 'later', column: 'later' }, '暂时不做'],
    [
      'waits in line',
      { queue: { at: 1, queued_at: at, start: {} as never } },
      '在排队',
    ],
  ])('says how it was when it %s', (_, over, says) => {
    expect(wasText(thing(over))).toBe(`离线前：${says}`);
  });

  it('says where it is and when it was seen', () => {
    expect(offRow(thing(test_), name)).toBe(
      '书房电脑离线，离线前：做好了，等你看',
    );
    expect(offPlace(thing(), name)).toBe('书房电脑离线');
    expect(offPlace(thing(), () => 'MacBook')).toBe('MacBook 离线');
    expect(seenAt(off, now)).toBe('14:05');
    expect(seenAt(off, new Date('2026-12-31T09:00:00'))).toBe('昨天 14:05');
    expect(offPlace(thing({}, { at, back: true }), name)).toBe(
      '书房电脑，正在读最新的',
    );
  });

  it('says on its page what cannot be done and until when', () => {
    expect(offBar(thing(test_), name, now)).toEqual({
      title: '「书房电脑」离线了',
      until: '连上后才能点「没问题」',
      text: '上面是今天 14:05 看到的样子，那以后可能变过。',
    });
    expect(offBar(thing(doing), name, now).until).toBe('连上后才能操作');
    expect(
      offBar(thing({ ...doing, shows: 'finished' }), name, now).until,
    ).toBe('连上后才能点「结束」');
    expect(askAway(thing(), name)).toBe('「书房电脑」连上后才能接着聊');
  });

  it('says that the words it went by are to be had later', () => {
    const t = { ...thing(), settled: { by: 'said' as const, boss: '小北' } };
    expect(takenHow(t, now)?.text).toBe(
      '小北按你说的话收走的，原话要等那台设备连上才看得到。',
    );
  });

  it('is not swept away with what was read long ago', () => {
    const read = (o: Off | null) => ({
      ...thing({ ...test_, read: 'long' }, o),
    });
    expect(readLong([read(null)], () => true)).toHaveLength(1);
    expect(readLong([read({ at, back: true })], () => true)).toEqual([]);
  });

  // What was seen then may have changed since.
  it('changes nothing, whatever is picked', () => {
    for (const act of ['approve', 'done', 'agree', 'keep', 'next'] as const) {
      expect(changeFor(thing(test_, null), act)).toBeTruthy();
      expect(changeFor(thing(test_), act)).toBeUndefined();
    }
    const up = () => true;
    expect(reachable(thing(test_, null), up)).toBe(true);
    expect(reachable(thing(test_, null), () => false)).toBe(false);
    expect(reachable(thing(test_, { at, back: true }), up)).toBe(false);
  });

  it('stays away also where it was ended on this page', () => {
    const was = thing({ ...doing, shows: 'finished' }, null);
    const over = thing({ state: 'done', column: 'done', done_at: at });
    const [t] = inPlace([over], { 'd1/a': { was, at } });
    expect(t).toMatchObject({ ended: true, off });
  });
});

describe('the board with a device away', () => {
  const boards: Boards = {
    '': {
      todos: [
        todo('pay', test_),
        todo('home', doing),
        todo('over', { state: 'done', column: 'done', done_at: at }),
      ],
    },
    d1: {
      off,
      todos: [
        todo('member', { ...test_, updated_at: '2026-12-01T00:00:00Z' }),
        todo('tags', doing),
        todo('gone', { state: 'done', column: 'done', done_at: at }),
        todo('old', { state: 'later', column: 'later' }),
      ],
    },
  };
  const all = things(boards);
  const cols = columnsOf(all);

  it('has its things in the column they were in, behind those that can be acted on', () => {
    expect(ids(cols.you)).toEqual(['pay', 'member']);
    expect(ids(cols.now)).toEqual(['home', 'tags']);
    // Of what is over there nothing is kept.
    expect(ids(cols.done)).toEqual(['over']);
  });

  it('counts none of them, in no place', () => {
    expect(headline(cols, ALL, now)).toEqual({
      title: '有 1 件事等你',
      sub: '1 件正在做，今天结束了 1 件',
    });
    expect(columnHead('you', cols, []).count).toBe('1');
    expect(columnHead('later', cols, []).count).toBe('');
    const cats = {
      '': [{ id: 'w', name: '', ways: { name: '小北' } } as Category],
    };
    const of = (t: Thing): Thing => ({ ...t, category_id: 'w' });
    expect(
      tabsOf([...all.map(of), { ...all[0], id: 'x' }], cats).map((t) => [
        t.name,
        t.waiting,
      ]),
    ).toEqual([
      ['小北', 1],
      ['没有总管的', 1],
      ['', 2],
    ]);
  });

  it('says how many are grey, since when, and how many waited then', () => {
    expect(awayNotes({ boards, shown: all, name, now })).toEqual([
      '「书房电脑」离线，灰的 3 件是 14:05 看到的样子。其中 1 件当时在等你，没算进这 1 件',
    ]);
    const only = all.filter((t) => t.off);
    expect(awayNotes({ boards, shown: only, name, now })).toEqual([
      '「书房电脑」离线，灰的 3 件是 14:05 看到的样子。其中 1 件当时在等你',
    ]);
    expect(awayNotes({ boards, shown: [], name, now })).toEqual([
      '「书房电脑」离线，14:05 看到时这里没有它的事',
    ]);
    const two = { ...boards, d2: { off, todos: [todo('z')] } };
    expect(awayNotes({ boards: two, shown: things(two), name, now })).toEqual([
      '「书房电脑」、「客厅电脑」离线，灰的 4 件是最后看到的样子。其中 1 件当时在等你，没算进这 1 件',
    ]);
    expect(
      awayNotes({
        boards: { d1: { off: { at, back: true }, todos: [] } },
        shown: [],
        name,
        now,
      }),
    ).toEqual(['正在读「书房电脑」上最新的']);
  });

  it('says that all are off instead of that there is nothing', () => {
    const only = { d1: boards.d1, d2: { off, todos: [todo('z')] } };
    const head = (shown: Thing[], known = true) =>
      awayHead({ boards: only, shown, known });
    expect(head(things(only))).toEqual({
      title: '电脑都离线了',
      sub: '连上后才能处理。下面是最后看到的样子，当时有 1 件等你',
    });
    expect(head([])).toEqual({
      title: '电脑都离线了',
      sub: '连上后才能处理。最后看到时这里没有事',
    });
    expect(head(things(only), false).title).toBe('正在连接电脑');
    // Nothing is kept on the web, and nothing was seen yet on a new phone.
    expect(awayHead({ boards: {}, shown: [], known: true })).toEqual({
      title: '电脑都离线了',
      sub: '连上后才能看',
    });
  });

  it('is said once: not also that it may not be the latest', () => {
    const dev = {
      info: { device_id: 'd1', name: '书房电脑' },
      online: false,
      local: false,
      mine: true,
      kind: 'computer',
    } as Device;
    const p = { devices: [dev], failed: {}, unlisted: false };
    expect(boardNotes({ ...p, boards })).toEqual([]);
    expect(boardNotes({ ...p, boards: {} })).toEqual([
      '看不到「书房电脑」上的事：现在离线',
    ]);
    // It is back, and could not be read.
    expect(
      boardNotes({
        ...p,
        devices: [{ ...dev, online: true }],
        failed: { d1: '设备暂时连不上' },
        boards: { d1: { off: { at, back: true }, todos: [] } },
      }),
    ).toEqual(['「书房电脑」上的事可能不是最新：设备暂时连不上']);
  });

  it('knows whose they were though the device cannot say so now', () => {
    const cats = {
      '': [{ id: 'w', name: '', ways: { name: '小北' } } as Category],
    };
    expect(kindOf({ ...thing({ category_id: 'w' }), kind: '旧名' }, cats)).toBe(
      '小北',
    );
    expect(kindOf({ ...thing({ category_id: 'v' }), kind: '阿满' }, cats)).toBe(
      '阿满',
    );
    expect(kindOf(thing(), cats)).toBe('没有总管的');
  });
});

describe('something that is on two boards', () => {
  it('shows as the device that is there has it, without a shadow of the other', () => {
    const boards: Boards = {
      '': { todos: [todo('a', { version: 9, ...doing })] },
      d1: { off, todos: [todo('a'), todo('b')] },
    };
    expect(things(boards).map((t) => t.key)).toEqual(['a', 'd1/b']);
  });
  it('shows once when both are away, as it was seen last', () => {
    const newer = { at: now.toISOString() };
    const boards: Boards = {
      d1: { off, todos: [todo('a')] },
      d2: { off: newer, todos: [todo('a')] },
    };
    expect(things(boards).map((t) => t.key)).toEqual(['d2/a']);
  });

  describe('while it goes from one to the other', () => {
    const moving = { device_id: 'd1', task_id: 't_1', at };
    const goes = todo('a', { moving });
    const came = todo('a', { ...doing, came: 't_1' });
    const newer = { at: now.toISOString() };
    it.each<[string, Boards, string]>([
      [
        'both are there',
        { '': { todos: [goes] }, d1: { todos: [came] } },
        'd1/a',
      ],
      [
        'it had just arrived when that device went',
        { '': { todos: [goes] }, d1: { off, todos: [came] } },
        'a',
      ],
      [
        'the one that gave it away went',
        { d1: { todos: [came] }, d2: { off: newer, todos: [goes] } },
        'd1/a',
      ],
      [
        'both went',
        { d1: { off, todos: [came] }, d2: { off: newer, todos: [goes] } },
        'd2/a',
      ],
      [
        'only the one that gives it away was seen, and went',
        { d2: { off, todos: [goes] } },
        'd2/a',
      ],
    ])('shows once when %s', (_, boards, key) => {
      expect(things(boards).map((t) => t.key)).toEqual([key]);
    });
  });
});

describe('a device that was not there for a week', () => {
  const long: Off = {
    at: new Date('2026-12-21T09:00:00').toISOString(),
    long: true,
  };
  const boards: Boards = {
    '': { todos: [todo('x')] },
    d3: { off: long, todos: [todo('p', test_), todo('q'), todo('r')] },
  };
  const all = things(boards);
  it('takes one line, and no place in the columns', () => {
    expect(ids(columnsOf(all).next)).toEqual(['x']);
    expect(columnsOf(all).you).toEqual([]);
    expect(longAway(all, name, now)).toMatchObject([
      {
        device: 'd3',
        title: '旧笔记本 9 天没上线',
        note: '12 月 21 日看到有 3 件没结束，其中 1 件在等你',
      },
    ]);
    expect(ids(longAway(all, name, now)[0].things)).toEqual(['p', 'q', 'r']);
    expect(awayNotes({ boards, shown: all, name, now })).toEqual([]);
    // Its line says how much waited there; the title is about what is below it.
    const only = { d1: { off, todos: [todo('m', test_)] }, d3: boards.d3 };
    expect(
      awayHead({ boards: only, shown: things(only), known: true }).sub,
    ).toContain('当时有 1 件等你');
  });
});

describe('where a thing is', () => {
  it('is said on a computer only of what is elsewhere', () => {
    const p = { self: true, computers: 3, name };
    expect(whereOf('', p)).toBe('');
    expect(whereOf('d2', p)).toBe('客厅电脑');
  });
  it('is said of everything on a phone, which is none of them, once there are two', () => {
    expect(whereOf('d2', { self: false, computers: 1, name })).toBe('');
    expect(whereOf('d2', { self: false, computers: 2, name })).toBe('客厅电脑');
  });
});
