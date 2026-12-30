import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import {
  actsOf,
  ALL,
  type Boards,
  columnsOf,
  headline,
  needsSetup,
  noteOf,
  placeOf,
  startPrompt,
  type Thing,
  things,
} from '../../shared/board';
import { bossesOf, bossNote } from '../../shared/bosses';
import { panelCall, panelTasks, sentRows } from '../../shared/bosspanel';
import { bossWork } from '../../shared/bosswork';
import { linedUp } from '../../shared/hub';
import {
  columnHead,
  handsIn,
  lineActs,
  lineSteps,
  lineSum,
  offBoard,
  StopNews,
  stopText,
  waitsAs,
} from '../../shared/line';
import { type Context, StatusWatcher } from '../../shared/notify';
import { conversation, type DeviceTask } from '../../shared/state';
import type {
  BossHands,
  Category,
  Event,
  QueueStop,
  Task,
  Todo,
  TodoQueue,
} from '../../shared/types';
import { Aside, Handed, OtherTasks } from './Bosses';
import { aTask } from './testtask';

const now = new Date('2026-12-30T12:00:00');
const at = (hours: number) =>
  new Date(now.getTime() + hours * 3_600_000).toISOString();
const queue = (n: number, over: Partial<TodoQueue> = {}): TodoQueue => ({
  at: n,
  ahead: n - 1,
  queued_at: at(-1),
  start: {
    caller: {
      task_id: 'b',
      title: '小北',
      category_id: 'work',
      agent: 'claude-code',
      mode: 'auto',
    },
    request: { action: 'start', text: `做第 ${n} 件，写清楚些` },
  },
  ...over,
});
const todo = (id: string, over: Partial<Todo> = {}): Todo => ({
  id,
  title: id,
  state: 'next',
  created_at: at(-5),
  updated_at: at(-1),
  version: 3,
  column: 'next',
  shows: 'next',
  project: '/w/app',
  ...over,
});
const lined = (id: string, n: number, over: Partial<TodoQueue> = {}) =>
  todo(id, { queue: queue(n, over) });
const doing = (id: string, over: Partial<Todo> = {}) =>
  todo(id, {
    state: 'doing',
    column: 'now',
    shows: 'now',
    task_id: `t-${id}`,
    ...over,
  });
const cat = (id: string, name: string) =>
  ({ id, name, ways: { name, worker: 'claude-code' } }) as Category;
const categories = {
  '': [cat('work', '小北'), cat('home', '阿满')],
  d1: [cat('work', '小北')],
};
const online = (d: string) => d !== 'away';
const hand = (over: Partial<BossHands> = {}): BossHands => ({
  category_id: 'work',
  limit: 4,
  busy: [],
  ...over,
});
const busy = (...ids: string[]) =>
  ids.map((id) => ({ task_id: `t-${id}`, title: id }));
const board = (todos: Todo[], ...hands: BossHands[]): Boards => ({
  '': { todos, ...(hands.length ? { hands } : {}) },
});
const see = (boards: Boards, tab = ALL) => ({
  cols: columnsOf(things(boards)),
  hands: handsIn({ boards, categories, online, tab }),
});
const ids = (list: Thing[]) => list.map((t) => t.id);

describe('what waits in line', () => {
  it('has a column of its own, in its order, and what is major or was taken out has not', () => {
    const { cols } = see(
      board([
        lined('c', 3),
        lined('a', 1),
        lined('b', 2),
        lined('off', 4, { off: true }),
        todo('major', {
          queue: queue(5),
          major: '发出去收不回来',
          wait: 'major',
          column: 'you',
          shows: 'you',
        }),
        todo('plain'),
      ]),
    );
    expect(ids(cols.lined)).toEqual(['a', 'b', 'c']);
    expect(ids(cols.next).sort()).toEqual(['off', 'plain']);
    expect(ids(cols.you)).toEqual(['major']);
  });

  it('says where it stands, or why it could not begin', () => {
    const [a, b, stuck, off] = things(
      board([
        lined('a', 1),
        lined('b', 2),
        lined('s', 3, { stuck: '没有设备能做：\n- 「客厅电脑」离线' }),
        lined('o', 4, { off: true }),
      ]),
    );
    expect([a, b, stuck, off].map((t) => noteOf(t, now))).toEqual([
      '下一个开始',
      '前面还有 1 件',
      '没有设备能做：\n- 「客厅电脑」离线',
      '取消了排队，要求还留着',
    ]);
  });

  it('does not repeat what riftd says for clients from before', () => {
    const [t, other] = things(
      board([
        { ...lined('a', 1), text: '在排队，有空位自动开始' },
        todo('b', { text: '在排队，有空位自动开始' }),
      ]),
    );
    expect([t.text, other.text]).toEqual(['', '在排队，有空位自动开始']);
  });

  it('says once why it could not begin', () => {
    const why = '这个项目现在归阿满管，不归小北管了';
    const [t] = things(
      board([
        {
          ...lined('a', 1, { stuck: why }),
          text: `还没开始，过一会儿再试：${why}`,
        },
      ]),
    );
    expect([t.text, noteOf(t, now)]).toEqual(['', why]);
  });

  it('begins in the words of the boss, wherever that is', () => {
    const [t, plain] = things(
      board([
        { ...lined('a', 1), project: undefined },
        todo('b', { project: undefined }),
      ]),
    );
    expect([needsSetup(t), needsSetup(plain)]).toEqual([false, true]);
    expect(startPrompt(t)).toBe('做第 1 件，写清楚些');
  });

  it('offers what can be done from where it stands', () => {
    const { cols, hands } = see(
      board(
        [lined('a', 1), lined('b', 2), lined('c', 3)],
        hand({ busy: busy('1', '2', '3', '4') }),
      ),
    );
    const acts = (i: number) =>
      lineActs(cols.lined[i], cols.lined, hands).map((x) => x.act);
    expect(acts(0)).toEqual(['start', 'down', 'off', 'later']);
    expect(acts(1)).toEqual(['start', 'first', 'down', 'off', 'later']);
    expect(acts(2)).toEqual(['start', 'first', 'off', 'later']);
    expect(lineActs(cols.lined[0], cols.lined, hands)[0]).toMatchObject({
      note: '不等空位，会变成同时 5 件',
      hint: '会变成 5 件',
    });
    // These are no part of what every thing has.
    const { main, more } = actsOf(cols.lined[0]);
    expect([main, more.map((x) => x.act)]).toEqual([
      [],
      ['setup', 'drop', 'delete'],
    ]);
    const [off] = things(board([lined('o', 1, { off: true })]));
    expect(actsOf(off).more[0]).toEqual({ act: 'line', label: '放回排队' });
    expect(actsOf(things(board([todo('p')]))[0]).more[0].act).toBe('setup');
  });

  it('tells on its page who goes before it', () => {
    const { cols, hands } = see(
      board(
        [
          lined('a', 1),
          lined('s', 2, { stuck: '账号没登录' }),
          lined('b', 3, { ahead: 1 }),
        ],
        hand({ busy: busy('1') }),
      ),
    );
    const [a, s, b] = cols.lined.map((t) =>
      lineSteps(t, cols.lined, hands, now),
    );
    expect(a).toMatchObject({
      sent: '小北 11:00 派出，要求已经留好',
      at: '下一个就是它',
      next: '有空位就自动开始，不用你点',
    });
    expect(b.at).toBe('排在第 2 个，前面还有「a」');
    expect(s).toMatchObject({ at: '账号没登录', bad: true });
  });

  it('that has begun without a task to be named leads to none', () => {
    const [t] = things(board([doing('a', { task_id: undefined })]));
    expect([placeOf(t), actsOf(t).main]).toEqual(['now', []]);
  });
});

describe('how much is at work', () => {
  const four = ['1', '2', '3'].map((id) => doing(id));

  it('is counted by riftd, with what is not on the board listed', () => {
    const boards = board(
      [...four, lined('a', 1)],
      hand({
        busy: [
          ...busy('1', '2', '3'),
          { task_id: 't-m', title: '合并', device_id: 'd1' },
        ],
        waiting: 1,
      }),
    );
    const { cols, hands } = see(boards);
    expect(columnHead('now', cols, hands)).toEqual({
      count: '4 / 4',
      note: '满了',
    });
    expect(columnHead('lined', cols, hands)).toEqual({
      count: '1',
      note: '有空位自动开始',
    });
    expect(columnHead('next', cols, hands).note).toBe('还没排，不会自己开始');
    expect(columnHead('next', cols, hands, true).note).toBe('还没排');
    expect(offBoard(hands, boards, () => '客厅电脑')).toMatchObject([
      {
        task_id: 't-m',
        device: 'd1',
        note: '在「客厅电脑」上，不用你管，也占一个位置',
      },
    ]);
    expect(headline(cols, ALL, now, false, lineSum(hands))).toEqual({
      title: '没有要你处理的',
      sub: '同时 4 / 4 件在做，1 件在排队',
    });
  });

  it('may be over the limit, and what takes no place is said to take none', () => {
    const { cols, hands } = see(
      board(
        [...four, doing('own')],
        hand({ limit: 2, busy: busy('1', '2', '3') }),
      ),
    );
    expect(columnHead('now', cols, hands)).toEqual({
      count: '3 / 2',
      note: '满了，另有 1 件不占位置',
    });
  });

  it('names each boss where several are looked at, and none that has nothing to do', () => {
    const boards = (home: BossHands) =>
      board(four, hand({ busy: busy('1', '2') }), home);
    const both = see(boards(hand({ category_id: 'home', busy: busy('3') })));
    expect(columnHead('now', both.cols, both.hands)).toEqual({
      count: '3',
      note: '小北 2 / 4，阿满 1 / 4',
    });
    expect(lineSum(both.hands)?.going).toBe('3 件在做');
    const one = see(boards(hand({ category_id: 'home' })));
    expect(columnHead('now', one.cols, one.hands).count).toBe('2 / 4');
    expect(see(boards(hand()), '阿满').hands).toEqual([]);
  });

  it('is only how many there are where the device is from before, or away', () => {
    const old = see(board([...four, todo('n')]));
    expect(columnHead('now', old.cols, old.hands)).toEqual({ count: '3' });
    expect(columnHead('next', old.cols, old.hands)).toEqual({ count: '1' });
    expect(headline(old.cols, ALL, now, false, lineSum(old.hands)).sub).toBe(
      '3 件正在做，1 件接下来',
    );
    const away = { away: { todos: [], hands: [hand()] } };
    expect(
      handsIn({
        boards: away,
        categories: { away: categories[''] },
        online,
        tab: ALL,
      }),
    ).toEqual([]);
  });

  it('begins nothing new while as many wait for the user', () => {
    const { cols, hands } = see(
      board([lined('a', 1)], hand({ asking: 4, waiting: 1 })),
    );
    expect(columnHead('lined', cols, hands).note).toBe(
      '有 4 件等你处理，先不开新的',
    );
  });
});

describe('a line that stands still', () => {
  const spent = (over: Partial<QueueStop> = {}): QueueStop => ({
    why: 'spent',
    agent: 'claude-code',
    at: at(-1),
    ...over,
  });
  const agy = (id: string, n: number) => {
    const q = queue(n);
    return todo(id, {
      queue: {
        ...q,
        start: { ...q.start, request: { ...q.start.request, agent: 'agy' } },
      },
    });
  };
  const stopped = (stop: QueueStop, todos = [lined('a', 1), lined('b', 2)]) => {
    const s = see(
      board(todos, hand({ busy: busy('1'), waiting: 2, stops: [stop] })),
    );
    return { ...s, says: stopText(stop, s.hands[0], s.cols.lined, now) };
  };

  it('says whose account has nothing left, and until when', () => {
    const until = (s: Partial<QueueStop>) => stopped(spent(s)).says.text;
    const { says, cols, hands } = stopped(spent({ until: at(6) }));
    expect(says).toEqual({
      title: '排队先停下了：Claude 的额度用完',
      text: '大约 18:00 恢复。2 件还排着，要求都在。在做的不受影响。',
    });
    expect(until({ until: at(15) })).toContain('大约 明天 03:00 恢复');
    expect(until({ until: at(72) })).toContain('大约 1月2日 12:00 恢复');
    expect(until({ until: at(-0.5) })).toContain('应该已经恢复了');
    expect(until({ resets: '4h12m' })).toContain('它说的恢复时间是 4h12m');
    expect(until({})).toMatch(/^2 件还排着/);
    expect(columnHead('lined', cols, hands).note).toBe('先停着');
    expect(cols.lined.map((t) => waitsAs(t, hands))).toEqual([
      '等你点「接着开始」',
      '前面还有 1 件',
    ]);
    expect(headline(cols, ALL, now, false, lineSum(hands)).title).toBe(
      '排队停着，等你处理',
    );
  });

  it('is no matter to what goes to another account', () => {
    const { says, cols, hands } = stopped(spent(), [
      agy('x', 1),
      lined('a', 2),
    ]);
    expect(says.text).toBe(
      '1 件还排着，要求都在。在做的和用别的 Agent 的不受影响。',
    );
    expect(columnHead('lined', cols, hands).note).toBe('有空位自动开始');
    expect(waitsAs(cols.lined[0], hands)).toBe('下一个开始');
    // The boss goes by a provider, and so does what it gives away as itself.
    const q = queue(1);
    const provided = todo('p', {
      queue: {
        ...q,
        start: { ...q.start, caller: { ...q.start.caller, provider_id: 'p1' } },
      },
    });
    const other = stopped(spent(), [provided]);
    expect(waitsAs(other.cols.lined[0], other.hands)).toBe('下一个开始');
  });

  it('says what broke down, or that the user stopped it', () => {
    const failing = stopped({ why: 'failing', tasks: busy('甲', '乙') });
    expect(failing.says).toEqual({
      title: '排队先停下了：连着 2 件一开始就出错',
      text: '「甲」和「乙」都没能开始。先看原因，再接着排。',
    });
    const own = stopped({ why: 'user' });
    expect(own.says.title).toBe('你让排队先停着');
    // With nothing in line that is no news.
    const idle = see(board([], hand({ stops: [{ why: 'user' }] })));
    expect(lineSum(idle.hands)?.stopped).toBe(false);
  });
});

describe('beside the conversation of a boss', () => {
  const task = (id: string, over: Partial<Task> = {}): DeviceTask => ({
    ...aTask({ id, title: id, updated_at: at(-1), ...over }),
    device: '',
    key: id,
  });
  const work = (boards: Boards) => {
    const [b] = bossesOf({
      tasks: [
        task('b', { title: '小北', role: 'boss', category_id: 'work' }),
        task('t-1', { parent_task_id: 'b', status: 'running' }),
      ],
      categories,
      order: [''],
      online,
      now,
    });
    return { b, w: bossWork(b, boards, online) };
  };

  it('counts as riftd does, and lists what waits after what goes on', () => {
    const theirs = lined('theirs', 1);
    theirs.queue!.start.caller.category_id = 'home';
    const { b, w } = work(
      board(
        [doing('1'), lined('b2', 2), lined('a', 1), theirs],
        hand({ busy: busy('1', 'm'), waiting: 2 }),
      ),
    );
    const { lined: waits, note } = panelTasks(w);
    expect([ids(waits), note]).toEqual([['a', 'b2'], '2 / 4 在做，2 件排队']);
    expect(bossNote({ ...b, ...w })).toBe('1 件在做');
    expect(panelCall(w, { first: [] })).toBeNull();
  });

  it('says that the line stands still where nothing else is seen of it', () => {
    const stops: QueueStop[] = [{ why: 'failing', tasks: busy('甲', '乙') }];
    const { b, w } = work(
      board([doing('1'), lined('a', 1)], hand({ waiting: 1, stops })),
    );
    expect(bossNote({ ...b, ...w })).toBe('排队停下了');
    expect(panelCall(w, { first: [] })?.text).toBe('排队停下了');
  });

  it('goes on as before with a device from before', () => {
    const { w } = work(board([doing('1')]));
    expect(panelTasks(w)).toMatchObject({ lined: [], note: '1 件在做' });
  });
});

describe('what a turn gave away while there was no room', () => {
  let seq = 0;
  const ev = (over: Partial<Event>): Event =>
    ({ task_id: 'b', seq: ++seq, ts: at(-1), ...over }) as Event;
  const call = (text: string) => {
    const tool_use_id = `u${++seq}`;
    return [
      ev({
        type: 'tool_call',
        tool: 'mcp__rift__start_task',
        tool_use_id,
        input: { text: 'x' },
      }),
      ev({ type: 'tool_result', tool_use_id, text }),
    ];
  };
  const turn = [
    ev({ type: 'user_message', text: '三件事' }),
    ...call('已派出：t_0a「写导出」，分支 x。'),
    ...call('已排队：todo_01「会员「年付」」，它是下一个。同时做的已经满了。'),
    ...call('已排队：todo_02「短信」，前面还有 1 件。同时做的已经满了。'),
    // The same thing once more, with other words.
    ...call('已排队：todo_01「会员「年付」」，它是下一个。同时做的已经满了。'),
    ev({ type: 'turn_done' }),
  ];
  const began = ev({
    type: 'notice',
    text: '「短信」排到了，已经开始',
    from: [{ task_id: 't_0c', title: '短信', kind: 'note' }],
  });

  it('is listed with the rest, each thing once', () => {
    expect(linedUp('已派出：t_0a「写导出」')).toBeUndefined();
    const blocks = conversation([...turn, began]);
    expect(blocks.find((b) => b.kind === 'handed')).toMatchObject({
      ids: ['t_0a', 'todo_01', 'todo_02'],
      lined: {
        todo_01: { title: '会员「年付」' },
        todo_02: { title: '短信', task: 't_0c' },
      },
    });
    const plain = conversation(turn.slice(0, 3).concat(turn.slice(-1)));
    expect(plain.find((b) => b.kind === 'handed')).not.toHaveProperty('lined');
  });

  const rows = (todos: Todo[], tasks: string[] = []) =>
    sentRows({
      ids: ['t_0a', 'todo_01', 'todo_02'],
      lined: {
        todo_01: { title: '会员' },
        todo_02: { title: '短信', task: 't_0c' },
      },
      task: (id) =>
        tasks.includes(id)
          ? { ...aTask({ id, status: 'running' }), device: '', key: id }
          : undefined,
      about: (t) => ({ name: `名字 ${t.id}` }),
      thing: (id) => things(board(todos)).find((t) => t.id === id),
      waits: (t) => noteOf(t, now),
      online,
    }).map((r) => [r.name, r.state, r.how]);

  it('says how each stands by now', () => {
    expect(rows([lined('todo_01', 1)], ['t_0a', 't_0c'])).toEqual([
      ['名字 t_0a', '在做', 'sent'],
      ['todo_01', '在排队，下一个开始', 'lined'],
      // It was no thing of its own, and is off the board since it began.
      ['名字 t_0c', '在做', 'sent'],
    ]);
    const state = (t?: Todo) => rows(t ? [t] : [])[1].slice(1);
    expect(state(lined('todo_01', 1, { stuck: '离线' }))).toEqual([
      '排到了，还没能开始',
      'lined',
    ]);
    expect(state(lined('todo_01', 1, { off: true }))).toEqual([
      '没在排队',
      'idle',
    ]);
    expect(state(todo('todo_01', { state: 'later', shows: 'later' }))).toEqual([
      '暂时不做',
      'idle',
    ]);
    expect(state(doing('todo_01', { task_id: 'gone' }))).toEqual([
      '已经开始',
      'sent',
    ]);
    expect(state()).toEqual(['不在任务板上了', 'idle']);
  });

  it('is counted apart in the one line, which leads to the board', () => {
    const [waits] = things(board([lined('todo_01', 1)]));
    const draw = (thing: () => Thing | undefined) =>
      renderToStaticMarkup(
        <OtherTasks.Provider
          value={{
            find: (_, id) =>
              id === 't_0a'
                ? { ...aTask({ id, title: '导出' }), device: '', key: id }
                : undefined,
            deviceName: () => '',
            online,
            open: () => {},
            thing,
            openThing: () => {},
          }}
        >
          <Handed
            ids={['t_0a', 'todo_01']}
            lined={{ todo_01: { title: '会员' } }}
            device=""
          />
          <Aside
            text="「短信」排到了，已经开始"
            from={{ task_id: 't_0a', title: '短信', kind: 'note' }}
            device=""
          />
        </OtherTasks.Provider>,
      );
    expect(draw(() => waits)).toContain(
      '派出去 1 件，1 件在排队：导出、todo_01',
    );
    expect(draw(() => undefined)).toContain('1 件没在排队：导出、会员');
    expect(draw(() => waits)).toMatch(
      /fromcard-h[^>]*>(?:(?!<\/button>).)*「短信」排到了，已经开始/,
    );
  });
});

describe('telling that a line stopped by itself', () => {
  const memory = () => {
    const kept: Record<string, string> = {};
    return {
      getItem: (k: string) => kept[k] ?? null,
      setItem: (k: string, v: string) => void (kept[k] = v),
    };
  };
  const ctx = (over: Partial<Context> = {}): Context => ({
    enabled: true,
    muted: new Set(),
    viewing: null,
    focused: true,
    ...over,
  });
  let last_seq = 0;
  const notice = (line_stop?: QueueStop) => ({
    kind: 'task' as const,
    device: 'd1',
    task: aTask({
      id: 'b',
      role: 'boss',
      status: 'idle',
      last_seq: ++last_seq,
      created_at: '2026-12-01T00:00:00Z',
      line_stop,
    }),
  });
  const stop: QueueStop = { why: 'spent', agent: 'claude-code', at: at(-1) };

  it('happens once for each time, also after a restart', () => {
    const store = memory();
    const say = (s: QueueStop | undefined, c = ctx()) =>
      new StatusWatcher(0).see(notice(s), c, undefined, new StopNews(store));
    expect(say(stop, ctx({ enabled: false }))).toBeNull();
    expect(say(stop)).toEqual({
      key: 'd1/b',
      // What the boss does next must not take its place.
      tag: 'd1/b#line',
      title: '排队先停下了',
      body: 'Claude 的额度用完。打开 Rift 可以接着开始',
    });
    expect(say(stop)).toBeNull();
    expect(say(undefined)).toBeNull();
    const failing = { why: 'failing', at: at(0), tasks: busy('甲', '乙') };
    expect(say(failing as QueueStop)?.body).toBe(
      '连着 2 件一开始就出错。打开 Rift 看看原因',
    );
  });

  it('is not needed where the user looks at it', () => {
    const news = new StopNews(memory());
    const w = new StatusWatcher(0);
    const here = ctx({ viewing: 'd1/b' });
    expect(w.see(notice(stop), here, undefined, news)).toBeNull();
    expect(w.see(notice(stop), ctx(), undefined, news)).toBeNull();
  });
});
