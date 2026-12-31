import type {
  BossHands,
  Category,
  Event,
  Task,
  TaskWait,
  Todo,
} from '@shared/types';
import { act, fireEvent, screen, within } from 'expo-router/testing-library';

import { local } from '@/rift/local';
import { dev, task } from '@/test-utils/fixtures';
import { enter, openApp } from '@/test-utils/open-app';

beforeEach(() => {
  jest.useFakeTimers();
  local.setItem('rift.board.tab', '');
});
afterEach(() => void jest.useRealTimers());

const TODOS = '/v1/devices/nA/v1/todos';
const ago = (seconds: number) =>
  new Date(Date.now() - seconds * 1000).toISOString();
const checks = (over: Partial<TaskWait> = {}): TaskWait => ({
  kind: 'checks',
  since: ago(12 * 60 + 40),
  ...over,
});
const said = '在等检查，已 12 分钟';
const job = (id: string, waits?: TaskWait, over: Partial<Task> = {}) =>
  task(id, waits?.background ? 'idle' : 'running', {
    parent_task_id: 'b1',
    waits,
    ...over,
  });
const thing = (id: string, over: Partial<Todo> = {}): Todo => ({
  id,
  title: `事 ${id}`,
  state: 'doing',
  created_at: ago(900),
  updated_at: ago(60),
  version: 2,
  column: 'now',
  task_id: id,
  ...over,
});

let seq = 0;
const ev = (over: Partial<Event>): Event => ({
  task_id: 't1',
  seq: ++seq,
  ts: ago(700),
  type: 'status',
  ...over,
});

async function begin(
  url: string,
  tasks: Task[],
  p: { todos?: Todo[]; hands?: BossHands[]; events?: Event[] } = {},
) {
  const f = await openApp({
    devices: [dev('nA', 'mbp', true)],
    url,
    prep: (f) => {
      f.reply('GET', `${TODOS}?q=&ended=1`, {
        todos: p.todos ?? [],
        hands: p.hands,
      });
      f.reply('GET', '/v1/devices/nA/v1/categories', [
        { id: 'work', name: '工作', ways: { name: '小北' } } as Category,
      ]);
      if (p.events) f.history('nA', 't1', p.events);
    },
  });
  const boss = task('b1', 'idle', {
    title: '小北',
    role: 'boss',
    category_id: 'work',
  });
  await act(async () => {
    for (const t of [boss, ...tasks]) f.emit('nA', { kind: 'task', task: t });
  });
  return f;
}
const turning = () => screen.queryAllByLabelText('运行中').length;
const press = (name: string | RegExp) =>
  fireEvent.press(screen.getByRole('button', { name }));

describe('the task list', () => {
  it('says below a boss what a task waits for, and counts on by itself', async () => {
    await begin('/', [job('t1', checks())]);
    await fireEvent.press(screen.getByRole('tab', { name: '总管' }));
    await press('展开小北派出去的');
    expect(screen.getAllByText(new RegExp(said)).length).toBeGreaterThan(0);
    expect(turning()).toBe(0);
    // Before the time of the list goes on, which is once a minute.
    await act(async () => jest.advanceTimersByTime(25_000));
    expect(screen.queryByText(new RegExp(said))).toBeNull();
    expect(screen.getAllByText(/在等检查，已 13 分钟/).length).toBeGreaterThan(
      0,
    );
  });

  it.each([undefined, true])(
    'says it on the card of what goes on above the projects',
    async (background) => {
      const own = { parent_task_id: undefined, pinned_at: ago(5) };
      const more = background ? { background_running: 1 } : {};
      await begin('/', [
        job('t1', checks({ background }), { ...own, ...more }),
      ]);
      expect(screen.getByText(`${said}，w`)).toBeOnTheScreen();
      expect(screen.queryByText(/后台运行中/)).toBeNull();
      expect(turning()).toBe(0);
    },
  );

  it('has the ring where something is at work, and as before without a word of it', async () => {
    await begin('/', [job('t1')]);
    // On the project it is in.
    expect(turning()).toBeGreaterThan(0);
    expect(screen.queryByText(/在等/)).toBeNull();
  });

  it('says in a project what is more urgent', async () => {
    await begin('/', [
      job('t1', checks(), { status: 'error', last_error: '断了' }),
      job('t2', checks({ background: true }), { background_running: 1 }),
    ]);
    await enter('w');
    await press(/^总管派的 2 件，1 件出错/);
    expect(screen.getByText('断了')).toBeOnTheScreen();
    expect(screen.getAllByText(new RegExp(said))).toHaveLength(1);
    expect(screen.queryByText(/后台运行中/)).toBeNull();
    expect(turning()).toBe(0);
  });
});

it('says it beside the conversation of a boss, with the count as short as there is room', async () => {
  await begin('/task/nA/b1', [job('t1', checks()), job('t2')], {
    hands: [
      {
        category_id: 'work',
        limit: 4,
        busy: ['t1', 't2'].map((task_id) => ({ task_id, title: task_id })),
        waiting: 0,
      },
    ],
  });
  await press(/^任务和单独聊/);
  const part = within(screen.getByLabelText('任务'));
  expect(part.getByText('2 / 4 在做')).toBeOnTheScreen();
  expect(part.getByText(said)).toBeOnTheScreen();
  expect(part.getAllByLabelText('运行中')).toHaveLength(1);
});

describe('the board', () => {
  const card = { doing: '大图都压好了' };
  const board = async (view: string, todos: Todo[], hands?: BossHands[]) => {
    local.setItem('rift.board.view', view);
    await begin('/board', [job('t1', checks())], { todos, hands });
  };

  it('has a line more on a card, below what the task says it is at', async () => {
    await board('cards', [thing('t1', { card })]);
    expect(screen.getByText('大图都压好了')).toBeOnTheScreen();
    expect(screen.getByText(said)).toBeOnTheScreen();
  });

  it('leaves out on a card that it is being done where there is no more to say', async () => {
    await board('cards', [thing('t1')]);
    expect(screen.getByText(said)).toBeOnTheScreen();
    expect(screen.queryAllByText('正在做')).toHaveLength(0);
  });

  it('says it in the list, and keeps the rest on the page of the thing', async () => {
    await board('list', [thing('t1', { card })]);
    expect(turning()).toBe(0);
    await press(`事 t1，${said}`);
    expect(screen.getByText('大图都压好了')).toBeOnTheScreen();
    expect(screen.getByText(said)).toBeOnTheScreen();
    expect(turning()).toBe(0);
  });

  it('says first that the task is stuck', async () => {
    await board('list', [thing('t1', { card: { blocked: '没有权限' } })]);
    expect(screen.getByText('卡住了：没有权限')).toBeOnTheScreen();
    expect(screen.queryByText(said)).toBeNull();
  });

  it.each(['cards', 'list'])(
    'says it in %s of what takes a place without being there',
    async (view) => {
      await board(
        view,
        [thing('else', { column: 'next', task_id: undefined })],
        [
          {
            category_id: 'work',
            limit: 4,
            busy: [{ task_id: 't1', title: '合并' }],
            waiting: 0,
          },
        ],
      );
      expect(
        screen.getByRole('button', { name: `合并，${said}` }),
      ).toBeOnTheScreen();
      expect(screen.queryByText(/也占一个位置/)).toBeNull();
      expect(turning()).toBe(0);
    },
  );
});

describe('the page of a task', () => {
  const call = () => [
    ev({ type: 'user_message', text: '查' }),
    ev({
      type: 'tool_call',
      tool: 'Bash',
      tool_use_id: 'u',
      input: { command: 'gh run watch', description: '等检查跑完' },
    }),
  ];
  const queue = () =>
    ev({
      type: 'queue',
      queue: [{ id: 'q', text: '也压一下', created_at: ago(5) }],
    });
  const show = (waits: TaskWait | undefined, events: Event[]) =>
    begin('/task/nA/t1', [job('t1', waits, { last_seq: events.length })], {
      events,
    });
  beforeEach(() => void (seq = 0));

  it('says below the title what it waits for, and when what is queued gets there', async () => {
    await show(checks({ since: ago(80), lets_in: ago(-40) }), [
      ...call(),
      queue(),
    ]);
    expect(screen.getByText('在等检查，已 1 分钟')).toBeOnTheScreen();
    expect(screen.queryByText(/在 mbp 上/)).toBeNull();
    // At the step.
    expect(screen.getByText('已 1 分钟')).toBeOnTheScreen();
    expect(turning()).toBe(0);
    expect(screen.getByText('再过 40 秒还没跑完就先送到')).toBeOnTheScreen();
    await act(async () => jest.advanceTimersByTime(3_000));
    expect(screen.getByText('再过 37 秒还没跑完就先送到')).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: '现在就说' })).toBeEnabled();
  });

  it('says that what is queued waits where the step cannot be left', async () => {
    await show(checks(), [...call(), queue()]);
    expect(
      screen.getByText('手上这一步不能放到后台，这一轮结束后送到'),
    ).toBeOnTheScreen();
  });

  it('is not said to think below what was said to it meanwhile', async () => {
    const said = () => [...call(), ev({ type: 'user_message', text: '还有' })];
    await show(checks(), said());
    expect(screen.queryByText('思考中')).toBeNull();
    expect(turning()).toBe(0);
  });

  it('says over the message box how long it waits for what it left to run', async () => {
    await show(checks({ background: true }), [
      ...call(),
      ev({ type: 'task_started', tool_use_id: 'u', background: true }),
      ev({ type: 'turn_done' }),
    ]);
    expect(screen.getByText(said)).toBeOnTheScreen();
    const bar = within(screen.getByLabelText('正在运行的后台任务'));
    expect(bar.getByText('已 12 分钟')).toBeOnTheScreen();
    expect(bar.queryByText(/开始/)).toBeNull();
    expect(turning()).toBe(0);
  });

  it('is as it was for a device from before', async () => {
    await show(undefined, [...call(), queue()]);
    expect(screen.getByText(/^mbp \/ w \//)).toBeOnTheScreen();
    expect(screen.queryByText(/在等|送到/)).toBeNull();
    expect(turning()).toBeGreaterThan(0);
  });
});
