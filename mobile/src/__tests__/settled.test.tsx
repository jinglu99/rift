import type { Category, Event, Task, Todo } from '@shared/types';
import { act, fireEvent, screen } from 'expo-router/testing-library';

import { RiftError } from '@/rift/client';
import { dev, task } from '@/test-utils/fixtures';
import { openApp } from '@/test-utils/open-app';

beforeEach(() => void jest.useFakeTimers());
afterEach(() => void jest.useRealTimers());

const TODOS = '/v1/devices/nA/v1/todos';
const at = () => new Date(Date.now() - 60_000).toISOString();
const words = {
  text: '就用第二版',
  message: '图标就用第二版。插件市场先不做',
  seq: 1,
  ts: at(),
  chat_id: 'b1',
  chat: '小北',
  untried: '看不出用户是说试过、可以了',
};
const icon = (over: Partial<Todo> = {}): Todo => ({
  id: 'x',
  title: '新图标用哪版',
  state: 'done',
  column: 'done',
  shows: 'done',
  task_id: 't1',
  result: '缩小后更清楚',
  created_at: at(),
  updated_at: at(),
  done_at: at(),
  version: 4,
  settled: { by: 'said', boss: '小北', words },
  ...over,
});
const back = icon({
  state: 'doing',
  column: 'you',
  shows: 'you',
  wait: 'test',
  done_at: undefined,
  settled: undefined,
  kept: true,
  version: 5,
});
const tasks: Task[] = [
  task('b1', 'idle', { title: '小北', role: 'boss', category_id: 'work' }),
  task('t1', 'idle', { parent_task_id: 'b1' }),
];
const events = [
  { type: 'user_message', text: '图标就用第二版。插件市场先不做' },
  {
    type: 'settled',
    settled: { id: 'x', title: '新图标用哪版', state: 'done', words },
  },
  { type: 'assistant_text', text: '好，图标定第二版。' },
  { type: 'turn_done' },
].map((e, i) => ({ seq: i + 1, task_id: 'b1', ts: at(), ...e })) as Event[];

async function begin(url: string, todo = icon()) {
  const f = await openApp({
    devices: [dev('nA', 'mbp', true)],
    url,
    prep: (f) => {
      f.reply('GET', `${TODOS}?q=&ended=1`, { todos: [todo] });
      f.reply('GET', `${TODOS}?q=&done=50&ended=1`, { todos: [todo] });
      f.reply('GET', '/v1/devices/nA/v1/categories', [
        { id: 'work', name: '工作', ways: { name: '小北' } } as Category,
      ]);
      f.history('nA', 'b1', events);
    },
  });
  await act(async () => {
    for (const t of tasks) f.emit('nA', { kind: 'task', task: t });
  });
  return f;
}
const press = (name: string | RegExp) =>
  fireEvent.press(screen.getByRole('button', { name }));

describe('what is only there to be read', () => {
  const long = { ...back, kept: undefined, read: 'long' as const };

  it('goes in one line once it was read long ago, when the user says so', async () => {
    const f = await begin('/board', long);
    const line = '有 1 件早看过的结论';
    expect(screen.queryByText('新图标用哪版')).toBeNull();
    await press(line);
    expect(screen.getByText('新图标用哪版')).toBeOnTheScreen();
    const why = '它刚变过，不是早看过的结论了。看一下再点';
    f.client.run.mockRejectedValueOnce(new RiftError(400, why));
    await press(`一起收走：${line}`);
    expect(screen.getByRole('alert')).toHaveTextContent(
      `有 1 件没收走：${why}`,
    );
    const gone = icon({ settled: { by: 'swept' }, version: 6 });
    f.reply('PATCH', `${TODOS}/x`, gone);
    f.reply('GET', `${TODOS}?q=&ended=1`, { todos: [gone] });
    await press(`一起收走：${line}`);
    expect(screen.queryByText(line)).toBeNull();
    expect(
      f.client.run.mock.calls
        .map(([r]) => r)
        .filter((r) => r.method === 'PATCH')
        .map((r) => r.body),
    ).toContainEqual({ version: 5, state: 'done', read: true });
  });
});

describe('what a boss took away by the words of the user', () => {
  it('is said in the conversation, and taken back from there', async () => {
    const f = await begin('/task/nA/b1');
    expect(screen.getByLabelText('按你说的收走 1 件')).toBeOnTheScreen();
    expect(screen.getByText('你说“就用第二版”')).toBeOnTheScreen();
    expect(screen.getByText('放到「已结束」')).toBeOnTheScreen();
    expect(screen.queryByText(/看不出用户/)).toBeNull();
    f.client.run.mockRejectedValueOnce(new RiftError(409, '它刚改过'));
    await press('拿回来：新图标用哪版');
    expect(screen.getByRole('alert')).toHaveTextContent('没能拿回来：它刚改过');
    f.reply('PATCH', `${TODOS}/x`, back);
    f.reply('GET', `${TODOS}?q=&ended=1`, { todos: [back] });
    await press('拿回来：新图标用哪版');
    expect(screen.getByText('拿回来了，在「等你」')).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: /^拿回来：/ })).toBeNull();
    expect(
      f.client.run.mock.calls
        .map(([r]) => r)
        .filter((r) => r.method === 'PATCH')
        .map((r) => r.body),
    ).toContainEqual({ version: 4, state: 'next', remind_at: '' });
  });

  it('is among what just ended, with the way back in place of quoting', async () => {
    const f = await begin('/task/nA/b1');
    await press(/^任务和单独聊/);
    await press('刚结束 1 件');
    expect(
      screen.getByRole('button', { name: '新图标用哪版，你说“就用第二版”' }),
    ).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: /^引用：/ })).toBeNull();
    f.reply('PATCH', `${TODOS}/x`, back);
    f.reply('GET', `${TODOS}?q=&ended=1`, { todos: [back] });
    const all = screen.getAllByRole('button', { name: /^拿回来：/ });
    await fireEvent.press(all[all.length - 1]);
    expect(
      screen.getByRole('button', { name: '任务和单独聊，1 件等你' }),
    ).toBeOnTheScreen();
  });

  it('is marked among what is over, and says on its page how it ended', async () => {
    await begin('/board');
    await press(/^已结束/);
    await act(async () => void jest.advanceTimersByTime(300));
    await press('新图标用哪版，你说“就用第二版”，替你收的');
    expect(screen.getByText('怎么结束的')).toBeOnTheScreen();
    expect(
      screen.getByText('图标就用第二版。插件市场先不做'),
    ).toBeOnTheScreen();
    expect(
      screen.getByText('小北按这句话收走的，你没有亲手点过。'),
    ).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: '拿回来' })).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: '还有问题' })).toBeOnTheScreen();
    await press('看原话：新图标用哪版');
    expect(screen).toHavePathname('/task/nA/b1');
  });
});
