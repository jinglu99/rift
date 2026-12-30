import { describe, expect, it } from 'vitest';
import {
  actsOf,
  ALL,
  autosOf,
  beginThere,
  changeFor,
  columnsOf,
  doneDay,
  endOf,
  endsAs,
  goesAlong,
  headline,
  inTurn,
  kindOf,
  movingText,
  needsSetup,
  noteOf,
  originOf,
  partsOf,
  placeOf,
  placeText,
  startPrompt,
  tabsOf,
  taskPlaces,
  type Thing,
  thingAt,
  things,
  uncheckedTasks,
  withTodo,
} from '../../shared/board';
import { EventCursor } from '../../shared/sse';
import { initialState, reduce } from '../../shared/state';
import type { Category, Info, Todo } from '../../shared/types';

const now = new Date('2026-12-26T12:00:00');
const ago = (hours: number) =>
  new Date(now.getTime() - hours * 3_600_000).toISOString();
const todo = (over: Partial<Todo> = {}): Todo => ({
  id: 'todo_1',
  title: '登录改成手机号',
  state: 'next',
  created_at: ago(5),
  updated_at: ago(1),
  version: 3,
  column: 'next',
  ...over,
});
const thing = (over: Partial<Thing> = {}): Thing => ({
  ...todo(over),
  device: '',
  key: over.id ?? 'todo_1',
  ...over,
});
const cat = (id: string, name: string) =>
  ({ id, name: `${name}的事`, ways: { name } }) as Category;
const categories = {
  '': [cat('work', '工作'), cat('personal', '个人')],
  d1: [cat('w2', '工作')],
};

describe('what begins by itself', () => {
  const with_ = (name: string, on: boolean, today = 0) => ({
    ...cat(name, name),
    auto: { on, per_day: 5, today },
  });
  const some = {
    '': [with_('工作', true, 2), with_('个人', false)],
    d1: [with_('工作', true, 1)],
    d2: [cat('old', '工作')],
  };

  it('is summed up for the kind that is looked at, on the devices that are there', () => {
    expect(autosOf(some, ['', 'd1'], ALL).text).toContain(
      '做了 3 件，最多 10 件',
    );
    expect(autosOf(some, [''], '工作').text).toContain('做了 2 件，最多 5 件');
    expect(autosOf(some, ['', 'd1'], '个人')).toEqual({
      on: [],
      able: true,
      text: '',
    });
  });

  it('is not offered where Rift is too old for it', () => {
    expect(autosOf(some, ['d2'], ALL).able).toBe(false);
  });

  it('shows on a thing, also that it could not begin', () => {
    expect(originOf(thing({ auto: true, task_id: 't' }))).toContain(
      '空闲时自动开始的',
    );
    expect(
      noteOf(thing({ auto: true, note: '没能自动开始：没有登录' }), now),
    ).toBe('没能自动开始：没有登录');
  });
});

describe('the kinds of business on the board', () => {
  it('are one by name over all devices, with how much waits', () => {
    const list = things({
      '': {
        todos: [
          todo({ id: 'a', category_id: 'work', column: 'you' }),
          todo({ id: 'b' }),
        ],
      },
      d1: { todos: [todo({ id: 'c', category_id: 'w2', column: 'you' })] },
      d2: undefined,
    });
    expect(list.map((t) => [t.key, kindOf(t, categories)])).toEqual([
      ['a', '工作'],
      ['b', '没有总管的'],
      ['d1/c', '工作'],
    ]);
    expect(tabsOf(list, categories)).toEqual([
      { name: '工作', label: '工作', waiting: 2 },
      { name: '没有总管的', label: '没有总管的', waiting: 0 },
      { name: ALL, label: '全部', waiting: 2 },
    ]);
  });

  it("are nobody's when the user does without the boss", () => {
    const off = { '': [{ ...cat('work', '工作'), off: true }] };
    const list = [thing({ category_id: 'work', column: 'you' })];
    expect(kindOf(list[0], off)).toBe('没有总管的');
    expect(tabsOf([...list, thing({ id: 'b' })], off)).toEqual([]);
  });

  it('are no choice when there is one', () => {
    expect(tabsOf([thing()], categories)).toEqual([]);
  });
});

describe('the board at a glance', () => {
  it('has what waits longest first, and what was done last first', () => {
    const cols = columnsOf([
      thing({ id: 'new', column: 'you', updated_at: ago(1) }),
      thing({ id: 'old', column: 'you', updated_at: ago(9) }),
      thing({ id: 'x', column: 'done', done_at: ago(30) }),
      thing({ id: 'y', column: 'done', done_at: ago(2) }),
    ]);
    expect(cols.you.map((t) => t.id)).toEqual(['old', 'new']);
    expect(cols.done.map((t) => t.id)).toEqual(['y', 'x']);
    expect(headline(cols, '工作', now)).toEqual({
      title: '工作有 2 件事等你',
      sub: '今天结束了 1 件',
    });
    expect(headline(columnsOf([]), ALL, now).title).toBe('还没有事');
    expect(
      headline(columnsOf([thing({ column: 'now' })]), ALL, now).title,
    ).toBe('没有要你处理的');
  });

  it('says in a line how each thing stands', () => {
    const says = (over: Partial<Thing>) => noteOf(thing(over), now);
    expect(says({ column: 'you', wait: 'major' })).toMatch(/^要你同意才开始，/);
    expect(says({ column: 'now', card: { doing: '正在改' } })).toBe('正在改');
    expect(says({ column: 'now', card: { blocked: '缺账号' } })).toBe(
      '卡住了：缺账号',
    );
    expect(
      says({ column: 'later', note: '等定稿', remind_at: '2026-12-31' }),
    ).toBe('等定稿，12 月 31 日再问你');
  });
});

describe('what is finished and not checked yet', () => {
  const finished = {
    column: 'now',
    shows: 'finished',
    state: 'doing',
    task_id: 't',
    result: '提交 a1b2c3，没合并',
  } as const;

  it('has a column of its own, and says that it cannot be used', () => {
    const t = thing(finished);
    const cols = columnsOf([t, thing({ id: 'n' })]);
    expect([cols.finished, cols.now]).toEqual([[t], []]);
    expect(noteOf(t, now)).toBe('还不能用，检查完叫你');
    // What comes next gives way to it: one line has no room for both.
    expect(headline(cols, ALL, now)).toEqual({
      title: '没有要你处理的',
      sub: '1 件已完成',
    });
    expect(actsOf(t).main.map((a) => a.act)).toEqual(['open']);
    // What its agent wrote is not for the user yet.
    expect(partsOf(t)).toEqual([]);
    expect(
      partsOf(thing({ ...finished, column: 'you', shows: 'you' })),
    ).toEqual([['结果', '提交 a1b2c3，没合并']]);
  });

  it('is told from what a riftd from before says', () => {
    const old = (over: Partial<Thing>) =>
      placeOf(thing({ column: 'now', state: 'doing', ...over }));
    expect(old({ result: '好了' })).toBe('finished');
    expect(old({})).toBe('now');
    expect(old({ result: '好了', card: { blocked: '缺账号' } })).toBe('now');
    // What a riftd to come knows and this client does not.
    expect(old({ shows: 'somewhere' as Thing['shows'] })).toBe('now');
  });

  it('is found by its task, which is not over before all it does is', () => {
    const boards = {
      '': {
        todos: [
          todo({ ...finished, id: 'a' }),
          todo({ id: 'b', task_id: 't', column: 'done', state: 'done' }),
          todo({ id: 'c', task_id: 'u', column: 'you', shows: 'you' }),
        ],
      },
    };
    expect(taskPlaces(boards).get('t')?.id).toBe('a');
    expect([...uncheckedTasks(boards)]).toEqual(['t']);
  });
});

describe('what stands still', () => {
  it.each([
    [{ why: 'error' }, '出错停下了'],
    [{ why: 'user' }, '你停下的'],
    [{ why: 'task', by: '小北' }, '小北停下的'],
    [{ why: 'cut', cause: 'sleep' }, '上次没做完，电脑睡眠时断开'],
    [undefined, '停下了'],
  ] as const)('says why: %o', (halt, says) => {
    const t = thing({ column: 'you', wait: 'stopped', halt });
    expect(noteOf(t, now)).toBe(`${says}，11:00`);
  });
});

describe('what is done in another way', () => {
  const ask = thing({
    column: 'next',
    shows: 'you',
    replace_ask: { id: 'todo_9', title: '放进右侧栏', why: '位置换了' },
  });

  it('asks the user, who ends it or keeps it', () => {
    expect(noteOf(ask, now)).toMatch(
      /^「放进右侧栏」接着做了，这件可以结束吗？/,
    );
    expect(partsOf(ask).at(-1)).toEqual(['为什么换', '位置换了']);
    expect(actsOf(ask).main.map((a) => a.label)).toEqual(['结束这件', '留着']);
    expect(changeFor(ask, 'agree')).toEqual({
      version: 3,
      state: 'dropped',
      replaced_by: 'todo_9',
    });
    expect(changeFor(ask, 'keep')).toEqual({ version: 3, replaced_by: '' });
  });

  it('is over like what was dropped, and can be had back', () => {
    const replaced = thing({
      state: 'dropped',
      column: 'done',
      replaced_by: { id: 'todo_9', title: '放进右侧栏', why: '位置换了' },
    });
    const dropped = thing({ state: 'dropped', column: 'done', note: '用不上' });
    const done = thing({ state: 'done', column: 'done', result: '好了' });
    expect(
      [replaced, dropped, done].map((t) => [endOf(t).tag, noteOf(t, now)]),
    ).toEqual([
      ['被取代', '改由「放进右侧栏」接着做：位置换了'],
      ['不做了', '用不上'],
      ['', '好了'],
    ]);
    expect(actsOf(dropped).main.map((a) => a.act)).toEqual(['next']);
    expect(actsOf(done).main.map((a) => a.act)).toEqual(['back']);
    const by = (which: 'all' | 'done' | 'not') =>
      [replaced, dropped, done].filter((t) => endsAs(t, which)).length;
    expect([by('all'), by('done'), by('not')]).toEqual([3, 1, 2]);
  });
});

describe('what there is to do about a thing', () => {
  const acts = (over: Partial<Thing>) => {
    const { main, more } = actsOf(thing(over));
    return [main.map((c) => c.act), more.map((c) => c.act)];
  };
  it('goes by what it waits for', () => {
    expect(acts({ column: 'you', wait: 'major' })[0]).toEqual([
      'approve',
      'later',
    ]);
    expect(acts({ column: 'you', wait: 'test', task_id: 't' })).toEqual([
      ['done', 'back'],
      ['open', 'later', 'drop'],
    ]);
    expect(acts({ column: 'you', wait: 'stopped' })[0]).toEqual([
      'resume',
      'next',
    ]);
    expect(acts({ column: 'next' })[0]).toEqual(['start', 'later']);
    expect(acts({ column: 'done' })[0]).toEqual(['back']);
    // What is being done is not deleted from under its task.
    expect(acts({ column: 'now' }).flat()).not.toContain('delete');
  });

  it('names the version that was seen, and asks for more where that is needed', () => {
    expect(changeFor(thing(), 'approve')).toEqual({
      version: 3,
      approved: true,
    });
    expect(changeFor(thing(), 'next')).toEqual({
      version: 3,
      state: 'next',
      remind_at: '',
    });
    for (const a of ['later', 'drop', 'back', 'delete', 'open'] as const)
      expect(changeFor(thing(), a)).toBeUndefined();
  });

  it('begins at once, and leaves it to the user to pick where and how', () => {
    expect(acts({ column: 'next' })[1][0]).toBe('setup');
    expect(acts({ column: 'you', wait: 'major' })[1]).toContain('setup');
    expect(needsSetup(thing({ project: '/w/app' }))).toBe(false);
    // Nobody knows where, or the device is too old to begin it.
    expect(needsSetup(thing())).toBe(true);
    expect(needsSetup(thing({ project: '/w/app' }), 404)).toBe(true);
    expect(needsSetup(thing({ project: '/w/app' }), 400)).toBe(false);
  });

  it('tells a new task all that is known', () => {
    const t = thing({ text: '验证码为主', why: '少填一步', project: '/w/app' });
    expect(startPrompt(t)).toBe(
      '登录改成手机号\n\n验证码为主\n\n为什么要做：少填一步',
    );
    expect(originOf(t)).toBe('app · 你加的');
    expect(
      originOf(
        thing({ added_by: { task_id: 't', title: '小北', kind: 'note' } }),
      ),
    ).toBe('由「小北」提出');
  });

  it('puts what is done under its day', () => {
    expect(doneDay(ago(1), now)).toBe('今天');
    expect(doneDay(ago(20), now)).toBe('昨天');
    expect(doneDay('2026-12-01T10:00:00', now)).toBe('12 月 1 日');
  });
});

describe('a change of the board', () => {
  it('shows as soon as the device answered, before the board is read again', () => {
    const done = todo({ column: 'you', ready: 'x' });
    const list = { todos: [todo({ id: 'a' }), done], more_done: true };
    const back = todo({ version: 4, state: 'doing', column: 'now' });
    expect(withTodo(list, back)).toEqual({
      todos: [list.todos[0], back],
      more_done: true,
    });
    // What was read since then is newer.
    expect(
      withTodo({ todos: [todo({ version: 5 })] }, back)?.todos[0].version,
    ).toBe(5);
    expect(
      withTodo(list, todo({ version: 4, state: 'dropped' }))?.todos,
    ).toEqual([list.todos[0], expect.objectContaining({ state: 'dropped' })]);
    expect(withTodo(list, todo({ id: 'new' }))?.todos).toHaveLength(3);
    expect(withTodo(undefined, back)).toBeUndefined();
  });

  it('is not undone by an answer that comes late', () => {
    const ask = inTurn();
    const first = ask('');
    const other = ask('d1');
    const second = ask('');
    expect([first(), second(), other()]).toEqual([false, true, true]);
  });

  it('is heard of, also what happened while the connection was down', () => {
    let s = initialState;
    const cursor = new EventCursor(
      (n) =>
        (s = reduce(s, { type: 'notice', notice: { ...n, device: 'd1' } })),
    );
    cursor.connected();
    cursor.feed('event: todos\ndata: {}\n\n');
    expect(s.boards).toEqual({ d1: 1 });
    cursor.connected();
    cursor.feed('event: synced\ndata: {}\n\n');
    expect(s.boards).toEqual({ d1: 2 });
  });
});

describe('something that goes to another device', () => {
  const moving = { device_id: 'd1', task_id: 't_1', at: ago(1), device: 'box' };

  it('says so, and that nobody is to begin it again while that is not known', () => {
    const going = thing({ moving, major: '收不回来', approved: true });
    expect(noteOf(going, now)).toBe('正在交给「box」');
    const lost = thing({ moving: { ...moving, unsure: true } });
    expect(noteOf(lost, now)).toBe('正在交给「box」，断开了');
    expect(movingText(lost)?.why).toContain('先别另外开始');
    expect(partsOf(lost)).toContainEqual([
      '正在交给「box」，断开了',
      movingText(lost)?.why,
    ]);
    for (const t of [going, lost])
      expect(actsOf(t)).toEqual({ main: [], more: [] });
    expect(movingText(thing())).toBeUndefined();
  });

  it('shows once while it is on both boards', () => {
    const there = todo({ came: 't_1', state: 'doing', column: 'now' });
    const boards = {
      '': { todos: [todo({ moving }), todo({ id: 'todo_2' })] },
      d1: { todos: [there] },
    };
    expect(things(boards).map((t) => t.key)).toEqual(['todo_2', 'd1/todo_1']);
    expect(
      things({ '': { todos: [todo({ moving })] } }).map((t) => t.key),
    ).toEqual(['todo_1']);
  });

  it('stays open once it is there', () => {
    const list = things({
      '': { todos: [todo({ id: 'todo_2' })] },
      d1: { todos: [todo({ came: 't_1' })] },
    });
    expect(thingAt(list, 'todo_1')?.key).toBe('d1/todo_1');
    expect(thingAt(list, 'd2/todo_1')?.key).toBe('d1/todo_1');
    // One that was always there is not what was open.
    expect(thingAt(list, 'd1/todo_2')).toBeUndefined();
    expect(thingAt(list, null)).toBeUndefined();
  });
});

describe('something for a project another device has', () => {
  const place = {
    name: 'blog',
    device_id: 'd1',
    path: '/w/blog',
    group: { mode: 'auto' as const },
    on: ['书房电脑'],
  };

  it('says where it is done, and that it waits for that device', () => {
    expect(placeText(place)).toBe('在「书房电脑」上做');
    const t = thing({ place: { ...place, away: true }, text: '换成秋天的' });
    expect(noteOf(t, now)).toBe(
      '在「书房电脑」上做，它现在离线，上线后才能开始',
    );
    expect(originOf(t)).toContain('blog');
    expect(partsOf(thing({ place }))).toContainEqual([
      '在哪做',
      '在「书房电脑」上做',
    ]);
    expect(partsOf(thing()).map(([name]) => name)).not.toContain('在哪做');
    expect(needsSetup(t)).toBe(false);
    expect(placeText({ ...place, on: [], away: true })).toBe(
      '「blog」不在能看到的设备上',
    );
  });

  it('names the device of what is done instead when that is another one', () => {
    const by = { id: 'todo_9', title: '付款页改版' };
    const ask = (over: object) =>
      noteOf(thing({ column: 'you', replace_ask: { ...by, ...over } }), now);
    expect(ask({ device_id: 'd1', device: '客厅电脑' })).toContain(
      '「付款页改版」（在「客厅电脑」上）接着做了',
    );
    expect(ask({})).toContain('「付款页改版」接着做了');
    expect(
      endOf(
        thing({
          state: 'dropped',
          replaced_by: { ...by, device_id: 'd1', device: '客厅电脑' },
        }),
      ).text,
    ).toBe('改由「付款页改版」（在「客厅电脑」上）接着做');
  });
});

describe('something on its way to a device that is away', () => {
  const at = ago(1);
  const moving = {
    device_id: 'd1',
    task_id: 't_1',
    at,
    device: '客厅电脑',
    unsure: true,
  };
  const here = todo({ moving });
  const there = todo({ state: 'doing', column: 'now', came: 't_1' });

  it('stays on the board, though the other one had it when it was last seen', () => {
    const shown = things({
      '': { todos: [here] },
      d1: { todos: [there], off: { at } },
    });
    expect(shown.map((t) => t.device)).toEqual(['']);
    expect(noteOf(shown[0], now)).toBe('正在交给「客厅电脑」，断开了');
  });

  it('is where it arrived once that is there again, also when this one is not', () => {
    const boards = { '': { todos: [here] }, d1: { todos: [there] } };
    expect(things(boards).map((t) => t.device)).toEqual(['d1']);
    expect(
      things({ ...boards, '': { todos: [here], off: { at } } }).map(
        (t) => t.device,
      ),
    ).toEqual(['d1']);
  });
});

describe('something the user begins on another device', () => {
  const info = (over: object) => ({ hands_todos: true, ...over }) as Info;
  const from = { id: '', name: '书房电脑', info: info({}) };

  it('goes along, or says why it stays where it is', () => {
    expect(goesAlong(from, { id: '', name: '书房电脑' })).toEqual({
      how: 'here',
      note: '',
    });
    expect(goesAlong(from, { id: 'd1', name: '客厅电脑' })).toEqual({
      how: 'along',
      note: '这件事会跟着交给「客厅电脑」，任务板上还是同一件。',
    });
    const old = { ...from, info: info({ hands_todos: undefined }) };
    const older = goesAlong(old, { id: 'd1', name: '客厅电脑' });
    expect(older.how).toBe('stays');
    expect(older.note).toContain('「书房电脑」上的 Rift 是旧版');
    const theirs = goesAlong(from, { id: 'd2', name: '阿满的', mine: false });
    expect(theirs.how).toBe('stays');
    expect(theirs.note).toContain('别人分享给你的');
  });

  it('is handed over before the task is made, and asked for when none comes of it', async () => {
    const asked: unknown[] = [];
    const hand = async (req: object) => {
      asked.push(req);
      return todo({ moving: { device_id: 'd1', task_id: 't_1', at: '' } });
    };
    const thing = { id: 'todo_1', from: 'd0', to: 'd1' };
    await expect(
      beginThere(thing, hand, async (link) => link),
    ).resolves.toEqual({
      todo_id: 'todo_1',
      todo_device_id: 'd0',
      todo_task_id: 't_1',
    });
    expect(asked).toEqual([{ device_id: 'd1' }]);
    const no = async () => {
      throw new Error('没有这个分支');
    };
    await expect(beginThere(thing, hand, no)).rejects.toThrow('没有这个分支');
    expect(asked).toEqual([{ device_id: 'd1' }, { device_id: 'd1' }, {}]);
  });
});
