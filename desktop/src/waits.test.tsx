import type { ReactNode } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Boards } from '../../shared/board';
import { bossesOf } from '../../shared/bosses';
import { panelRow, panelTasks } from '../../shared/bosspanel';
import { bossWork } from '../../shared/bosswork';
import {
  awaitingReply,
  conversation,
  type DeviceTask,
} from '../../shared/state';
import { endedSteps, recentRows, turnTimes } from '../../shared/turns';
import type {
  BossHands,
  Event,
  Task,
  TaskWait,
  Todo,
} from '../../shared/types';
import {
  howLong,
  isWaited,
  tillNext,
  waited,
  waitNow,
  waitOn,
  whenSent,
} from '../../shared/waits';
import { BackgroundBarView } from './BackgroundBar';
import { BoardPage } from './Board';
import { Bosses, OtherTasks } from './Bosses';
import { QueueList } from './Queue';
import { type RowContext, SessionRow } from './SessionList';
import { Blocks } from './TaskView';
import { BossPanel } from './panels/BossPanel';
import { aTask } from './testtask';
import { StepWait } from './Waits';

const now = new Date('2026-12-30T12:00:00Z');
const ago = (seconds: number) =>
  new Date(now.getTime() - seconds * 1000).toISOString();
const checks: TaskWait = { kind: 'checks', since: ago(12 * 60 + 20) };
const behind: TaskWait = { ...checks, background: true };
const t = (id: string, over: Partial<Task> = {}, device = ''): DeviceTask => ({
  ...aTask({
    id,
    title: id,
    status: 'running',
    parent_task_id: 'b',
    updated_at: ago(60),
    active_at: ago(60),
    ...over,
  }),
  device,
  key: device ? `${device}/${id}` : id,
});
// How long is kept together, which is of no matter here.
const draw = (node: ReactNode) =>
  renderToStaticMarkup(node).replace(
    /<span class="(?:held|what)">(.*?)<\/span>/g,
    '$1',
  );
const online = (d: string) => d !== 'away';
const none = () => {};

beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime(now);
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('what a task waits for', () => {
  it('is said with how long, and what is not known as a command', () => {
    const says = (kind: string, seconds: number) =>
      waited({ kind, since: ago(seconds) } as TaskWait, now.getTime());
    expect(says('checks', 740)).toBe('在等检查，已 12 分钟');
    expect(says('tests', 3 * 60)).toBe('在等测试跑完，已 3 分钟');
    expect(says('build', 119)).toBe('在等打包，已 1 分钟');
    expect(says('command', 360)).toBe('在等一条命令，已 6 分钟');
    expect(says('of a later version', 360)).toBe('在等一条命令，已 6 分钟');
    // The clock of its device is ahead.
    expect(says('checks', -30)).toBe('在等检查，已 1 分钟');
  });

  it('says something else as soon as another minute is over', () => {
    const at = now.getTime();
    expect(tillNext(checks, at)).toBe(40_000);
    expect(howLong(checks, at + 39_999)).toBe('已 12 分钟');
    expect(howLong(checks, at + 40_000)).toBe('已 13 分钟');
    const ahead = { ...checks, since: ago(-30) };
    expect(howLong(ahead, at + tillNext(ahead, at))).toBe('已 2 分钟');
  });

  it('goes behind what is more urgent, and is nothing on a device that is away', () => {
    const of = (over: Partial<Task>, device = '') =>
      waitNow(t('x', { waits: checks, ...over }, device), online);
    expect(of({})).toBe(checks);
    expect(of({}, 'box')).toBe(checks);
    expect(of({}, 'away')).toBeUndefined();
    for (const status of ['waiting', 'error', 'interrupted', 'idle'] as const)
      expect(of({ status })).toBeUndefined();
    expect(of({ status: 'idle', waits: behind })).toBe(behind);
    expect(of({ status: 'running', waits: behind })).toBeUndefined();
    expect(of({ waits: undefined })).toBeUndefined();
    expect(waitNow(undefined, online)).toBeUndefined();
  });

  it('is said on the board only of what is being done', () => {
    const thing = (over: Partial<Todo>) =>
      ({ id: 'x', key: 'x', device: '', column: 'now', ...over }) as never;
    const task = t('x', { waits: checks });
    expect(waitOn(thing({}), task, online)).toBe(checks);
    expect(waitOn(thing({ column: 'you' }), task, online)).toBeUndefined();
    expect(
      waitOn(thing({ off: { at: ago(1) } } as never), task, online),
    ).toBeUndefined();
  });

  it('says of what is queued when it gets there', () => {
    const at = now.getTime();
    const usual = '这一轮结束后依次发出';
    expect(whenSent(undefined, at)).toBe(usual);
    expect(whenSent(behind, at)).toBe(usual);
    expect(whenSent(checks, at)).toBe(
      '手上这一步不能放到后台，这一轮结束后送到',
    );
    const till = (s: number) => whenSent({ ...checks, lets_in: ago(-s) }, at);
    expect(till(40)).toBe('再过 40 秒还没跑完就先送到');
    expect(till(0.2)).toBe('再过 1 秒还没跑完就先送到');
    expect(till(0)).toBe('马上先送到');
    expect(till(300)).toBe('再过 60 秒还没跑完就先送到');
  });

  it('is the step in front of it, or the one it left to run', () => {
    expect(isWaited('running', checks)).toBe(true);
    expect(isWaited('background', checks)).toBe(false);
    expect(isWaited('background', behind)).toBe(true);
    expect(isWaited('running', behind)).toBe(false);
    expect(isWaited('done', checks)).toBe(false);
    expect(isWaited('running', undefined)).toBe(false);
  });
});

const context = (over: Partial<RowContext> = {}): RowContext => ({
  me: 'u_me',
  now,
  selected: null,
  editing: null,
  deviceName: (d) => (d ? '客厅电脑' : '本机'),
  deviceOnline: online,
  deleting: new Set(),
  forkedFrom: () => undefined,
  unseen: () => false,
  unread: () => 0,
  onSelect: none,
  onMenu: none,
  onRename: none,
  onEdited: none,
  ...over,
});
const CLOCK = 'M12 6v6l4 2';

describe('a row in the sidebar', () => {
  const row = (task: DeviceTask, note?: string) =>
    draw(
      <SessionRow
        row={{ task, offline: !online(task.device), time: task.updated_at }}
        note={note}
        c={context()}
      />,
    );

  it('never shows a part of the number', () => {
    const task = t('x', { waits: checks });
    expect(
      renderToStaticMarkup(
        <SessionRow
          row={{ task, offline: false, time: ago(60) }}
          c={context()}
        />,
      ),
    ).toContain('<span class="held">已 12 分钟</span>');
  });

  it('has a clock instead of the ring, and says what for', () => {
    for (const waits of [checks, behind]) {
      const html = row(
        t('x', {
          status: waits.background ? 'idle' : 'running',
          background_running: 1,
          waits,
        }),
      );
      expect(html).toContain(CLOCK);
      expect(html).toContain('在等检查，已 12 分钟');
      expect(html).not.toContain('class="spin"');
      expect(html).not.toContain('后台运行中');
    }
  });

  it('is as it was for a device from before, and for one that is at work', () => {
    const html = row(t('x'));
    expect(html).toContain('class="spin"');
    expect(html).toContain('CC');
    expect(html).not.toContain(CLOCK);
  });

  it('says it on a line of its own above where it is', () => {
    const task = t('x', { waits: checks });
    const html = draw(
      <SessionRow
        row={{ task, offline: false, time: ago(60), device: '', boss: '小北' }}
        c={context()}
      />,
    );
    expect(html).toContain('在等检查，已 12 分钟</span></span></span>');
    expect(html.indexOf('在等检查')).toBeLessThan(html.indexOf('devtag'));
    expect(html.match(/class="s"/g)).toHaveLength(2);
  });

  it('says what is more urgent', () => {
    expect(row(t('x', { waits: checks }), '要你定')).not.toContain('在等检查');
    const html = row(t('x', { status: 'waiting', waits: checks }));
    expect(html).toContain('等你批准');
    expect(html).toContain('class="aw"');
    expect(html).not.toContain('在等检查');
    expect(row(t('x', { waits: checks }, 'away'))).not.toContain('在等检查');
  });
});

const bossTask = t('b', {
  title: '小北',
  role: 'boss',
  category_id: 'work',
  status: 'idle',
  parent_task_id: undefined,
});
const category = { id: 'work', name: '工作', ways: { name: '小北' } } as never;
const see = (tasks: DeviceTask[], boards: Boards = {}) => {
  const [boss] = bossesOf({
    tasks: [bossTask, ...tasks],
    categories: { '': [category] },
    order: [''],
    online,
    now,
  });
  return { boss, work: bossWork(boss, boards, online, {}, now) };
};
const hands = (busy: string[]): Boards => ({
  '': {
    todos: [],
    hands: [
      {
        category_id: 'work',
        limit: 4,
        busy: busy.map((task_id) => ({ task_id, title: task_id })),
        waiting: 0,
      } as BossHands,
    ],
  } as never,
});

describe('the work of a boss', () => {
  const about = (boss: ReturnType<typeof see>['boss']) => ({
    boss,
    online,
    deviceName: () => '客厅电脑',
    doing: () => '大图都压好了',
    now,
  });

  it('says in the sidebar on which device it waits', () => {
    const { boss, work } = see([t('x', { waits: checks }, 'box')]);
    const html = draw(
      <Bosses
        bosses={[{ ...boss, shown: work }]}
        c={context()}
        folded={new Set()}
        expanded={new Set()}
        onFold={none}
        onExpand={none}
        onOlder={none}
        project={() => 'web-app'}
        names={(d) => d !== ''}
      />,
    );
    expect(html).toContain('在等检查，已 12 分钟');
    expect(html.indexOf('在等检查')).toBeLessThan(html.indexOf('web-app'));
    expect(html).toContain('web-app · 客厅电脑');
  });

  it('has a look of its own for what waits, with what it is at kept', () => {
    const { boss, work } = see([
      t('here', { waits: checks }),
      t('there', { waits: { ...checks, kind: 'command' } }, 'box'),
      t('works'),
      t('left', { status: 'idle', background_running: 1, waits: behind }),
    ]);
    const rows = Object.fromEntries(
      work.open.map((r) => [r.task.id, panelRow(r, about(boss))]),
    );
    expect(rows.here).toMatchObject({
      look: 'waits',
      text: '在等检查，已 12 分钟',
      before: '',
      doing: '大图都压好了',
    });
    expect(rows.there).toMatchObject({
      look: 'waits',
      text: '在「客厅电脑」上 · 在等一条命令，已 12 分钟',
      before: '在「客厅电脑」上 · ',
    });
    expect(rows.works).toMatchObject({ look: 'goes', text: '大图都压好了' });
    expect(rows.left).toMatchObject({ look: 'waits' });
  });

  it('is not said over what asks, failed, was stopped or is away', () => {
    const { boss, work } = see([
      t('asks', { status: 'waiting', waits: checks }),
      t('bad', { status: 'error', waits: checks }),
      t('still', { status: 'interrupted', waits: checks }),
      t('gone', { waits: checks }, 'away'),
    ]);
    const looks = work.open.map((r) => panelRow(r, about(boss)));
    expect(looks.map((r) => r.look).sort()).toEqual([
      'asks',
      'away',
      'bad',
      'still',
    ]);
    expect(looks.some((r) => r.text.includes('在等检查'))).toBe(false);
  });

  it('counts how much of what is at work only waits', () => {
    const tasks = [
      t('x', { waits: checks }),
      t('y', { waits: checks }),
      t('z'),
      t('asks', { status: 'waiting', waits: checks }),
    ];
    const note = (boards: Boards, list = tasks) => {
      const p = panelTasks(see(list, boards).work, {}, online);
      return [p.noteWaits, p.note];
    };
    expect(note({})).toEqual([
      '1 件等你，3 件在做（2 件在等）',
      '1 件等你，3 件在做',
    ]);
    expect(note(hands(['x', 'z', 'asks']))).toEqual([
      '1 件等你，3 / 4 在做（1 件在等）',
      '1 件等你，3 / 4 在做',
    ]);
    expect(note({}, [t('z')])).toEqual(['1 件在做', '1 件在做']);
  });

  it('shows all that in the page beside the conversation', () => {
    const { boss, work } = see([t('x', { waits: checks }), t('z')]);
    const html = draw(
      <OtherTasks.Provider
        value={{
          find: () => undefined,
          deviceName: () => '',
          online,
          open: none,
          doing: (id) => (id === 'x' ? '大图都压好了' : ''),
        }}
      >
        <BossPanel
          side={
            {
              boss,
              work,
              ended: {},
              now,
              me: 'u_me',
              unseen: () => false,
              unread: () => 0,
            } as never
          }
          on=""
          blocked=""
          onTalkAside={none}
          onTodo={none}
          quoting={{ has: () => false, why: '', toggle: none } as never}
          onLeave={none}
        />
      </OtherTasks.Provider>,
    );
    expect(html).toContain('2 件在做（1 件在等）');
    expect(html).toContain('>在等检查，已 12 分钟</small>');
    expect(html).toContain('title="大图都压好了"');
    expect(html).toContain('rp-row look-waits');
    expect(html).toContain(CLOCK);
    expect(html.match(/class="spin"/g)).toHaveLength(1);
  });
});

describe('the board', () => {
  const thing = (id: string, over: Partial<Todo> = {}) =>
    ({
      id,
      title: `事 ${id}`,
      version: 1,
      state: 'doing',
      column: 'now',
      task_id: id,
      created_at: ago(900),
      updated_at: ago(60),
      ...over,
    }) as Todo;
  const board = (view: string, tasks: DeviceTask[], todos: Todo[]) => {
    const kept: Record<string, string> = { 'rift.board.view': view };
    vi.stubGlobal('window', {
      localStorage: { getItem: (k: string) => kept[k] ?? null, setItem: none },
    });
    const boards = hands(tasks.map((x) => x.id));
    const all = {
      '': { ...boards[''], todos },
    } as Boards;
    const wrap = (children: ReactNode) => (
      <OtherTasks.Provider
        value={{
          find: (_, id) => tasks.find((x) => x.id === id),
          deviceName: () => '客厅电脑',
          online,
          open: none,
        }}
      >
        {children}
      </OtherTasks.Provider>
    );
    return draw(
      wrap(
        <BoardPage
          boards={all}
          works={[]}
          justEnded={{}}
          online={online}
          self
          computers={1}
          allAway={false}
          categories={{ '': [category] }}
          devices={['']}
          deviceName={() => '客厅电脑'}
          notes={() => []}
          projects={{}}
          moved={{}}
          onTodo={none}
          now={now}
          onOpenTask={none}
          onCategories={none}
          onSettings={none}
          onSetup={none}
        />,
      ),
    );
  };
  const card = { doing: '大图都压好了' };
  const list = (html: string) => html.slice(0, html.indexOf('bd-main'));

  it('has a line more on a card, below what the task says it is at', () => {
    const html = board(
      'cards',
      [t('x', { waits: checks }), t('z')],
      [thing('x', { card }), thing('z', { card: { doing: '在改' } })],
    );
    expect(html).toContain('<span>大图都压好了</span>');
    expect(html).toMatch(/class="bd-wait tnum">.*?在等检查，已 12 分钟<\/div>/);
    expect(html.match(/bd-wait/g)).toHaveLength(1);
  });

  it('leaves out that it is being done where there is nothing else to say', () => {
    const html = board('cards', [t('x', { waits: checks })], [thing('x')]);
    expect(html).toContain('在等检查，已 12 分钟');
    expect(html).not.toContain('<span>正在做</span>');
    expect(board('cards', [t('x')], [thing('x')])).toContain(
      '<span>正在做</span>',
    );
  });

  it('says it in the list, but not over that the task is stuck', () => {
    const says = (c: Todo['card']) =>
      list(
        board('list', [t('x', { waits: checks })], [thing('x', { card: c })]),
      );
    expect(says(card)).toContain(
      '<small title="大图都压好了" class="all">在等检查，已 12 分钟</small>',
    );
    expect(says(card)).toContain(CLOCK);
    expect(says(card)).not.toContain('class="spin"');
    expect(says({ blocked: '没有权限' })).toContain('卡住了：没有权限');
    expect(says({ blocked: '没有权限' })).not.toContain('在等检查');
  });

  it('keeps what the task is at on the page of the thing', () => {
    const html = board(
      'list',
      [t('x', { waits: checks })],
      [thing('x', { card })],
    );
    const page = html.slice(html.indexOf('bd-main'));
    expect(page).toContain('大图都压好了');
    expect(page).toContain('在等检查，已 12 分钟');
    expect(page).not.toContain('class="spin"');
  });

  it('says it of what takes a place without being on the board', () => {
    for (const view of ['cards', 'list']) {
      const html = board(view, [t('x', { waits: checks })], []);
      expect(html).toContain('在等检查，已 12 分钟');
      expect(html).not.toContain('也占一个位置');
      expect(board(view, [t('x')], [])).toContain('也占一个位置');
    }
  });
});

describe('the page of a task', () => {
  let seq = 0;
  const ev = (type: Event['type'], over: Partial<Event> = {}) =>
    ({ task_id: 't1', seq: ++seq, ts: ago(600), type, ...over }) as Event;
  const steps = (events: Event[], wait?: TaskWait) => {
    const items = conversation(events);
    const turns = turnTimes(events);
    return draw(
      <StepWait.Provider value={wait}>
        <Blocks
          items={items}
          workdir="/w"
          onOpen={none}
          onStep={none}
          ended={endedSteps(items, turns.ended)}
          recent={recentRows(items, turns)}
        />
      </StepWait.Provider>,
    );
  };
  const running = () => [
    ev('user_message', { text: '查' }),
    ev('tool_call', {
      tool: 'Bash',
      tool_use_id: 'u',
      input: { command: 'gh run watch' },
    }),
  ];

  it('says at the step what it waits for, with nothing that turns', () => {
    const html = steps(running(), checks);
    expect(html).toContain('在等检查，已 12 分钟');
    expect(html).toContain('sdot waits');
    expect(html).not.toContain('sdot live');
    expect(html).not.toContain('class="spin"');
    expect(html).not.toContain('n grow on');
    const usual = steps(running());
    expect(usual).toContain('运行中');
    expect(usual).toContain('sdot live');
    expect(usual).not.toContain('在等');
  });

  it('leaves what runs in the background as it is called, without the ring', () => {
    const events = [
      ...running(),
      ev('task_started', { tool_use_id: 'u', background: true }),
      ev('tool_result', { tool_use_id: 'u', text: 'moved', background: true }),
      ev('turn_done'),
    ];
    const html = steps(events, behind);
    expect(html).toContain('后台运行中');
    expect(html).not.toContain('class="spin"');
    expect(steps(events)).toContain('class="spin"');
  });

  it('is not said to think below what was said to it meanwhile', () => {
    const items = conversation([
      ...running(),
      ev('user_message', { text: '还有' }),
    ]);
    expect(awaitingReply(items, 'running')).toBe(true);
    expect(awaitingReply(items, 'running', true)).toBe(false);
  });

  const entry = (key: string) =>
    ({
      kind: 'step',
      key,
      label: `命令 ${key}`,
      step: {
        kind: 'tool',
        key,
        id: key,
        tool: 'Bash',
        input: {},
        state: 'background',
        background: true,
        startedAt: ago(740),
      },
    }) as never;
  const bar = (n: number, wait?: TaskWait, open = false) =>
    draw(
      <BackgroundBarView
        entries={Array.from({ length: n }, (_, i) => entry(`${i}`))}
        wait={wait}
        disabled={false}
        open={open}
        onToggle={none}
        onOpen={none}
        onOpenAll={none}
        onStop={none}
      />,
    );

  it('says over the message box what it waits for', () => {
    for (const n of [1, 2]) {
      const html = bar(n, behind);
      expect(html.match(/在等检查，已 12 分钟/g)).toHaveLength(1);
      expect(html).toContain(CLOCK);
      expect(html).not.toContain('class="spin"');
      expect(bar(n)).toContain('class="spin"');
      expect(bar(n)).not.toContain('在等');
    }
    // Each has been there for another while.
    const open = bar(2, behind, true);
    expect(open.match(/在等检查/g)).toHaveLength(1);
    expect(open.match(/后台运行中 · /g)).toHaveLength(2);
  });

  it('says when what is queued gets there, and still lets it in at once', () => {
    const queue = (wait?: TaskWait, paused = false) =>
      draw(
        <QueueList
          queue={{
            items: [{ id: 'q', text: '也压一下', created_at: ago(5) }],
            paused,
          }}
          home={t('x')}
          wait={wait}
          disabled={false}
          actions={{
            edit: async () => true,
            withdraw: none,
            steer: none,
            resume: none,
          }}
        />,
      );
    const soon = queue({ ...checks, lets_in: ago(-40) });
    expect(soon).toContain('排队中 1 条，再过 40 秒还没跑完就先送到');
    expect(soon).toMatch(/<button class="qbtn text">立即插话/);
    expect(queue(checks)).toContain(
      '排队中 1 条，手上这一步不能放到后台，这一轮结束后送到',
    );
    expect(queue()).toContain('排队中 1 条，这一轮结束后依次发出');
    expect(queue(checks, true)).toContain('排队的消息已暂停');
    expect(queue(checks, true)).not.toContain('这一轮结束后送到');
  });
});
