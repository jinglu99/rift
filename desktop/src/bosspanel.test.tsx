import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { Boards } from '../../shared/board';
import { bossesOf, bossNote } from '../../shared/bosses';
import {
  panelCall,
  panelRow,
  panelTalks,
  panelTasks,
  sentLine,
  sentState,
  splitPanel,
} from '../../shared/bosspanel';
import { bossWork } from '../../shared/bosswork';
import type { Ended } from '../../shared/ended';
import type { DeviceTask } from '../../shared/state';
import type { CutOff, Event, Task, Todo } from '../../shared/types';
import { OtherTasks } from './Bosses';
import { BossPanel } from './panels/BossPanel';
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
const boss = (id = 'b', category_id = 'work', over: Over = {}) =>
  t(id, {
    title: id === 'b' ? '小北' : '阿满',
    role: 'boss',
    category_id,
    parent_task_id: undefined,
    ...over,
  });
const talk = (id: string, over: Over = {}) =>
  t(id, {
    role: 'boss_chat',
    category_id: 'work',
    parent_task_id: undefined,
    ...over,
  });
const cut = (over: Partial<CutOff> = {}): Over => ({
  status: 'interrupted',
  cut_off: { id: 'c', break: 'x', cause: 'sleep', at: ago(1), ...over },
});
const online = (d: string) => d !== 'away';
const ready = (task_id: string, over: Partial<Todo> = {}): Boards => ({
  '': {
    todos: [
      {
        id: 'x',
        title: 'x',
        version: 3,
        task_id,
        column: 'you',
        wait: 'test',
        ...over,
      },
    ] as Todo[],
  },
});
const all = (tasks: DeviceTask[]) =>
  bossesOf({ tasks, categories: {}, order: [''], online, now });
const see = (tasks: DeviceTask[], boards: Boards = {}) => {
  const [b] = all([boss(), ...tasks]);
  return { b, w: bossWork(b, boards, online) };
};
const rows = (
  tasks: DeviceTask[],
  boards: Boards = {},
  asks?: Partial<Event>,
) => {
  const { b, w } = see(tasks, boards);
  return panelTasks(w).open.map((r) => {
    const { look, text, act } = panelRow(r, {
      boss: b,
      online,
      deviceName: () => '客厅电脑',
      doing: (id) => (id === 'at it' ? '正在压缩大图' : ''),
      asks: () => asks as Event,
      now,
    });
    return [r.task.id, look, text, act?.label];
  });
};

describe('the work in the page', () => {
  it('has what waits for the user first, each with what they can do about it', () => {
    expect(
      rows(
        [
          t('at it', { status: 'running' }),
          t('asks', { status: 'waiting', hours: 3 }),
          t('failed', { status: 'error', hours: 2 }),
          t('ready', { hours: 1 }),
          t('cut', { hours: 4, ...cut() }),
          t('over'),
        ],
        ready('ready'),
      ),
    ).toEqual([
      ['ready', 'asks', '做好了，你看一下', '没问题'],
      // What it asks is answered in its conversation, never from the list.
      ['asks', 'asks', '有一步要你批准', '去看看'],
      ['cut', 'cut', '电脑睡眠时断开，等你决定要不要继续', '继续'],
      ['failed', 'bad', '出错停下了，2 小时前', '继续'],
      ['at it', 'goes', '正在压缩大图', undefined],
    ]);
  });

  it('has what the user stopped go on from here, and what is finished with a way to end it', () => {
    const stopped = ready('s', {
      wait: 'stopped',
      halt: { why: 'user' },
    });
    expect(
      rows([t('s', { status: 'interrupted', hours: 2 })], stopped),
    ).toEqual([['s', 'still', '你停下的，2 小时前', '继续']]);
    const { b, w } = see(
      [t('f')],
      ready('f', { column: 'now', shows: 'finished' }),
    );
    const tasks = panelTasks(w);
    expect([tasks.open, tasks.note]).toEqual([[], '1 件已完成，等检查']);
    expect(
      panelRow(tasks.finished[0], {
        boss: b,
        online,
        deviceName: () => '',
        doing: () => '',
        now,
      }),
    ).toEqual({
      task: tasks.finished[0].task,
      name: 'x',
      look: 'finished',
      text: '还不能用，检查完叫你',
      act: { does: 'end', label: '结束' },
    });
    expect(bossNote({ ...b, ...w })).toBe('1 件已完成，等检查');
  });

  describe('what is finished', () => {
    const many = (n: number, over: Over = {}) =>
      Array.from({ length: n }, (_, i) =>
        t(`f${i}`, { hours: i + 1, ...over }),
      );
    // The board of what those tasks do; those of over were ended by the user.
    const board = (n: number, over: string[] = []): Boards => ({
      '': {
        todos: Array.from({ length: n }, (_, i) => ({
          id: `x${i}`,
          title: `事 ${i}`,
          task_id: `f${i}`,
          version: 1,
          ...(over.includes(`f${i}`)
            ? { state: 'done', column: 'done', shows: 'done', done_at: ago(0) }
            : { state: 'doing', column: 'now', shows: 'finished' }),
        })) as Todo[],
      },
    });
    const ended = (...n: number[]): Ended =>
      Object.fromEntries(
        n.map((i) => [`x${i}`, { was: {} as never, at: ago(0) }]),
      );
    const given = (tasks: DeviceTask[], boards: Boards, e: Ended = {}) => {
      const { b } = see(tasks);
      const w = bossWork(b, boards, online, e);
      const of = (here: Ended) => {
        const p = panelTasks(w, here);
        return [p.finished, p.more, p.done].map((l) => l.map((r) => r.task.id));
      };
      const says = (here: Ended) =>
        panelTasks(w, here).finished.map((r) => {
          const p = panelRow(r, {
            boss: b,
            online,
            deviceName: () => '客厅电脑',
            doing: () => '',
            now,
          });
          return [p.look, p.text, p.act?.label];
        });
      return { of, says };
    };

    it('shows the last three, and the rest behind a line', () => {
      expect(given(many(5), board(5)).of({})).toEqual([
        ['f0', 'f1', 'f2'],
        ['f3', 'f4'],
        [],
      ]);
      expect(given(many(3), board(3)).of({})[1]).toEqual([]);
    });

    it('does not move while the user ends one after the other', () => {
      const e = ended(1);
      const { of, says } = given(many(5), board(5, ['f1']), e);
      expect(of(e)).toEqual([['f0', 'f1', 'f2'], ['f3', 'f4'], []]);
      expect(says(e)[1]).toEqual([
        'ended',
        '已结束，没检查过，未必能用',
        '撤回',
      ]);
      // They come back later.
      expect(of({})).toEqual([['f0', 'f2', 'f3'], ['f4'], ['f1']]);
    });

    it('cannot be ended while its device is away, and says so', () => {
      const away = given(many(1, { on: 'away' }), board(1));
      expect(away.says({})).toEqual([
        ['finished', '在「客厅电脑」上，离线了，连上后才能结束', undefined],
      ]);
      const there = given(many(1, { on: 'd1' }), board(1));
      expect(there.says({})).toEqual([
        ['finished', '在「客厅电脑」上 · 还不能用，检查完叫你', '结束'],
      ]);
    });
  });

  it('says where it is done and which talk it is from', () => {
    expect(
      rows([
        talk('要不要做会员'),
        t('price', { status: 'running', parent_task_id: '要不要做会员' }),
        t('far', { status: 'running', on: 'd1', hours: 2 }),
      ]),
    ).toEqual([
      ['price', 'goes', '「要不要做会员」里派的 · 正在做', undefined],
      ['far', 'goes', '在「客厅电脑」上 · 正在做', undefined],
    ]);
  });

  it('does not guess about a device that is away, and offers nothing there', () => {
    const [row] = rows([t('far', { status: 'waiting', on: 'away' })]);
    expect(row).toEqual([
      'far',
      'away',
      '在「客厅电脑」上，离线了，连上后自动更新',
      undefined,
    ]);
    expect(see([t('far', { status: 'waiting', on: 'away' })]).w.waiting).toBe(
      0,
    );
  });

  it.each([
    ['once told to go on', cut({ going: true }), '正在等网络恢复…', undefined],
    [
      'when it could not',
      cut({ failed: '还连不上网络' }),
      '没能继续：还连不上网络',
      '再试一次',
    ],
    ['put off by the user', cut({ later: true }), '上次没做完，先放着', '继续'],
  ])('says of what was cut off how it is %s', (_, over, text, label) => {
    const [row] = rows([t('x', over)]);
    expect([row[2], row[3]]).toEqual([text, label]);
  });

  it('knows a question from a step to agree to', () => {
    const w = t('x', { status: 'waiting' });
    expect(rows([w], {}, { tool: 'AskUserQuestion' })[0][2]).toBe(
      '有问题想问你',
    );
    expect(rows([w], {}, { tool: 'Bash' })[0][2]).toBe('有一步要你批准');
  });

  it('does not offer to go on with what the user stopped', () => {
    expect(rows([t('x', { status: 'interrupted' })])).toEqual([
      ['x', 'still', '停下了，1 小时前', undefined],
    ]);
  });

  it('counts the same as below the boss in the sidebar', () => {
    const tasks = [
      talk('ask', { status: 'waiting' }),
      t('ready'),
      t('failed', { status: 'error' }),
      t('cut', cut()),
      t('goes', { status: 'running' }),
    ];
    const { b, w } = see(tasks, ready('ready'));
    // The talk has its place among the talks.
    expect(panelTasks(w).note).toBe('3 件等你，1 件在做');
    expect(bossNote({ ...b, ...w })).toBe('4 件等你，1 件在做');
    expect(panelCall(w, { first: [] })).toEqual({
      text: '4 件等你',
      waits: 4,
    });
    // The user says that it is fine: both follow from the board.
    const fine = bossWork(b, ready('ready', { column: 'done' }), online);
    expect([fine.waiting, panelTasks(fine).done.length]).toEqual([3, 1]);
  });

  it('keeps the work and talks of two bosses apart', () => {
    const [north, full] = all([
      boss(),
      boss('b2', 'home'),
      t('mine', { status: 'running' }),
      t('theirs', { status: 'error', parent_task_id: 'b2' }),
      talk('about work'),
      talk('about home', { category_id: 'home' }),
    ]).map((b) => ({ b, w: bossWork(b, {}, online) }));
    expect(panelTasks(north.w).open.map((r) => r.task.id)).toEqual(['mine']);
    expect(panelTasks(full.w).open.map((r) => r.task.id)).toEqual(['theirs']);
    expect(north.b.talks.map((x) => x.id)).toEqual(['about work']);
    expect(full.b.talks.map((x) => x.id)).toEqual(['about home']);
  });

  it('no longer has what was cleaned up', () => {
    const { w } = see([t('gone', { archived: true }), t('kept')]);
    expect(panelTasks(w).done.map((r) => r.task.id)).toEqual(['kept']);
  });
});

describe('the talks in the page', () => {
  const talks = (
    list: DeviceTask[],
    on = '',
    news: string[] = [],
    fits?: number,
  ) => {
    const { b } = see(list);
    const s = panelTalks(b, {
      online,
      unseen: (x) => news.includes(x.id),
      now,
      on,
      fits,
    });
    return {
      first: s.first.map((r) => [r.task.id, r.look, r.time]),
      rest: s.rest.map((r) => r.task.id),
      note: s.note,
    };
  };
  const day = 24;

  it('has as many as there is room for, however old, or else five', () => {
    const many = [
      ...[1, 2, 3, 4, 5, 6].map((i) => talk(`t${i}`, { hours: i })),
      talk('old', { hours: 8 * day }),
    ];
    const first = (fits?: number) =>
      talks(many, '', [], fits).first.map(([id]) => id);
    expect(first()).toEqual(['t1', 't2', 't3', 't4', 't5']);
    expect(first(2)).toEqual(['t1', 't2']);
    expect(first(7)).toEqual([...first(), 't6', 'old']);
    expect(talks(many, '', [], 6).rest).toEqual(['old']);
  });

  it('keeps what is new in sight even where there is no room for it', () => {
    const s = talks(
      [1, 2, 3, 4].map((i) => talk(`t${i}`, { hours: i })),
      '',
      ['t2', 't3', 't4'],
      2,
    );
    expect(s.first.map(([id]) => id)).toEqual(['t2', 't3', 't4']);
    expect(s.rest).toEqual(['t1']);
  });

  it('never puts away what is new, goes on, asks or is on screen', () => {
    const old = { hours: 9 * day };
    const s = talks(
      [
        ...[1, 2, 3, 4, 5].map((i) => talk(`t${i}`, { hours: i })),
        talk('asks', { ...old, status: 'waiting' }),
        talk('says', { ...old, status: 'running' }),
        talk('new', old),
        talk('here', old),
      ],
      'here',
      ['new', 'here'],
    );
    expect(s.first).toEqual([
      ['asks', 'asks', '等你回答'],
      ['t1', 'seen', '1 小时前'],
      ['says', 'goes', '在回答'],
      ['new', 'new', '9 天前'],
      // It is being looked at.
      ['here', 'seen', '9 天前'],
    ]);
    expect(s.note).toBe('1 段等你');
  });

  it('says of a new answer on the closed button, unless more waits', () => {
    const { b, w } = see([talk('x')]);
    const s = panelTalks(b, { online, unseen: () => true, now });
    expect(panelCall(w, s)).toEqual({ text: '新回复', waits: 0 });
    expect(
      panelCall(w, panelTalks(b, { online, unseen: () => false, now })),
    ).toBeNull();
  });
});

describe('how the page is divided', () => {
  const sizes = {
    room: 750,
    tasks: 1000,
    least: 144,
    talks: 9,
    talk: 34,
    more: 32,
    frame: 48,
  };
  const divide = (over: Partial<typeof sizes> = {}, at?: number) => {
    const s = splitPanel({ ...sizes, ...over }, at);
    return s && [s.tasks, s.fits];
  };

  it.each([
    // 750 − 450 − 48 leaves 252: six talks, and the line that leads to the others.
    ['much of both: the work takes six tenths', {}, [450, 6]],
    ['little work: the talks come right below it', { tasks: 200 }, [200, 9]],
    ['few talks: the work has what they leave', { talks: 2 }, [634, 2]],
    ['little of both', { tasks: 200, talks: 2 }, [200, 2]],
    ['as many talks as just fit', { talks: 7 }, [464, 7]],
    ['a low window: two talks stay', { room: 270 }, [154, 2]],
    ['no room for some of both', { room: 259 }, null],
    ['one task needs less room', { room: 259, tasks: 92 }, [92, 2]],
    ['one talk needs less room', { room: 230, talks: 1 }, [148, 1]],
  ])('%s', (_, over, want) => {
    expect(divide(over)).toEqual(want);
  });

  it('is where the user put it, whatever there is to show', () => {
    expect(divide({}, 0.4)).toEqual([300, 9]);
    expect(divide({ tasks: 200 }, 0.4)).toEqual([300, 9]);
    expect(divide({ talks: 2 }, 0.4)).toEqual([300, 2]);
    // With the window, by its share.
    expect(divide({ room: 1000 }, 0.4)).toEqual([400, 9]);
  });

  it('keeps two of each in sight', () => {
    expect(divide({}, 0.01)).toEqual([144, 9]);
    expect(divide({}, 0.99)).toEqual([634, 2]);
    expect(divide({ room: 259 }, 0.5)).toBeNull();
    expect(splitPanel(sizes)).toMatchObject({ min: 144, max: 634 });
  });

  it('takes work of which nothing is known yet for much', () => {
    expect(divide({ tasks: Infinity })).toEqual([450, 6]);
  });
});

describe('the line about what was given away', () => {
  it('names them, and says how each stands', () => {
    expect(sentLine(['甲', '', '乙'])).toBe('派出去 3 件：甲、乙');
    expect(sentLine([''])).toBe('派出去 1 件');
    const says = (x?: DeviceTask) => sentState(x, online);
    expect(
      [
        undefined,
        t('x', { archived: true }),
        t('x', { status: 'running', on: 'away' }),
        t('x', cut()),
        t('x', { status: 'running' }),
        t('x', { status: 'error' }),
        t('x'),
      ].map(says),
    ).toEqual([
      '已删除',
      '已归档，能找回',
      '设备离线',
      '上次没做完',
      '在做',
      '出错了',
      '这一轮做完了',
    ]);
    // What the board knows of it says more than its conversation.
    const at = (place: 'you' | 'finished' | 'later' | 'done') =>
      sentState(t('x'), online, place);
    expect([at('finished'), at('you'), at('done'), at('later')]).toEqual([
      '已完成，还不能用',
      '等你看',
      '已结束',
      '暂时不做',
    ]);
  });
});

describe('BossPanel', () => {
  const draw = (
    tasks: DeviceTask[],
    blocked = '',
    boards: Boards = {},
    noQuote = '',
  ) => {
    const { b, w } = see(tasks, boards);
    return renderToStaticMarkup(
      <OtherTasks.Provider
        value={{
          find: () => undefined,
          deviceName: () => '客厅电脑',
          online,
          open: () => {},
        }}
      >
        <BossPanel
          side={{
            boss: b,
            work: w,
            all: { boss: b, work: w },
            me: '',
            now,
            unseen: () => false,
            unread: () => 0,
            asks: () => undefined,
            onAct: () => {},
            settle: async () => null,
            ended: {},
            goOn: async () => null,
            away: [],
          }}
          quoting={{ has: (t) => t.id === 'x', toggle: () => {}, why: noQuote }}
          on="talk"
          blocked={blocked}
          onTalkAside={() => {}}
          onTodo={() => {}}
          onLeave={() => {}}
        />
      </OtherTasks.Provider>,
    );
  };

  it('says what will be there while there is nothing', () => {
    const out = draw([]);
    expect(out).toContain('告诉小北要做什么，派出去的会列在这里');
    expect(out).toContain('就在这里另开一段');
    expect(out).not.toContain('刚结束');
  });

  it('has what is done in one line, and marks the talk on screen', () => {
    const out = draw([t('d1'), t('d2', { hours: 2 }), talk('talk')]);
    expect(out).toContain('<i>刚结束 2 件</i>d1、d2');
    expect(out).toMatch(/aria-current="true"[^>]*>.*talk/);
  });

  it('goes by the names on the board, in the rows as well as in the lines', () => {
    const out = draw([t('x')], '', ready('x', { title: '付款页改版' }));
    expect(out).toContain('<b>付款页改版</b>');
    expect(out).toContain('aria-label="没问题：付款页改版"');
    const done = draw(
      [t('x')],
      '',
      ready('x', { title: '付款页改版', column: 'done', state: 'done' }),
    );
    expect(done).toContain('<i>刚结束 1 件</i>付款页改版');
  });

  it('has a button for each task to quote it, but none for a talk', () => {
    const tasks = [
      t('x', { status: 'running' }),
      t('y', { status: 'error' }),
      talk('talk'),
    ];
    const out = draw(tasks);
    expect(out).toMatch(/aria-label="引用：x" aria-pressed="true"/);
    expect(out).toMatch(/aria-label="引用：y" aria-pressed="false"/);
    expect(out).not.toContain('引用：talk');
    const off = draw(tasks, '', {}, '设备离线');
    expect(off).toMatch(/title="设备离线" disabled=""/);
  });

  it('shows no branch, and cannot begin a talk while the device is away', () => {
    const out = draw(
      [t('x', { status: 'running', branch: 'feat/secret' })],
      '设备离线',
    );
    expect(out).not.toContain('feat/secret');
    expect(out).toMatch(/class="rp-plus" disabled=""/);
  });
});
