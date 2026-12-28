import type { Event, Todo, TodoList } from '@shared/types';
import { act, fireEvent, screen } from 'expo-router/testing-library';

import { RiftError } from '@/rift/client';
import { dev, task } from '@/test-utils/fixtures';
import { openApp, wait } from '@/test-utils/open-app';

beforeEach(() => void jest.useFakeTimers());
afterEach(() => void jest.useRealTimers());

const TODOS = '/v1/devices/nA/v1/todos';
const boss = task('b', 'idle', {
  title: '小北',
  role: 'boss',
  category_id: 'work',
});
const todo = (id: string, title: string, over: Partial<Todo> = {}): Todo => ({
  id,
  title,
  text: '老用户要重新登录一次',
  major: '删掉的收不回来',
  state: 'next',
  created_at: '2026-12-26T08:00:00Z',
  updated_at: '2026-12-26T08:00:00Z',
  version: 2,
  column: 'you',
  wait: 'major',
  ask: { task_id: 'b' },
  ...over,
});

const begin = async (todos: Todo[], events: Event[] = []) => {
  const f = await openApp({
    devices: [dev('nA', 'mbp', true)],
    url: '/task/nA/b',
    prep: (f) => {
      f.reply('GET', `${TODOS}?q=&ended=1`, { todos } satisfies TodoList);
      f.reply('GET', '/v1/devices/nA/v1/categories', []);
    },
  });
  await act(async () => {
    f.emit('nA', { kind: 'task', task: boss });
    for (const event of events) f.emit('nA', { kind: 'event', event });
  });
  await wait();
  return f;
};
const sent = (f: Awaited<ReturnType<typeof begin>>) =>
  f.client.run.mock.calls
    .map(([r]) => r)
    .filter((r) => r.method === 'PATCH')
    .map((r) => [r.path.replace(TODOS, ''), r.body]);
const press = (name: string | RegExp) =>
  fireEvent.press(screen.getByRole('button', { name }));

it('asks in the conversation and takes a yes to what is shown', async () => {
  const x = todo('x', '删掉旧的登录方式');
  const f = await begin([x]);
  expect(screen.getByText('删掉的收不回来')).toBeTruthy();
  // The box to go on talking is still there.
  expect(screen.getByLabelText('消息')).toBeTruthy();
  const done = {
    ...x,
    version: 3,
    approved: true,
    wait: undefined,
    column: 'next' as const,
    ask: { task_id: 'b', answered: true },
  };
  f.reply('PATCH', `${TODOS}/x`, done);
  f.reply('GET', `${TODOS}?q=&ended=1`, { todos: [done] } satisfies TodoList);
  await press('批准');
  expect(sent(f)).toEqual([['/x', { version: 2, approved: true }]]);
  expect(screen.getByText('你批准了，正在安排开工…')).toBeTruthy();
  expect(screen.queryByRole('button', { name: '批准' })).toBeNull();
});

it('puts aside what the user does not agree to, as the board does', async () => {
  const x = todo('x', '删掉旧的登录方式');
  const f = await begin([x]);
  await press('不批准');
  await wait();
  await fireEvent.changeText(
    screen.getByLabelText('为什么先不做（可以不写）'),
    '下周再说',
  );
  f.reply('PATCH', `${TODOS}/x`, {
    ...x,
    version: 3,
    state: 'later',
    column: 'later',
    wait: undefined,
  });
  await press('放下');
  expect(sent(f)).toEqual([
    ['/x', { version: 2, note: '下周再说', state: 'later', remind_at: '' }],
  ]);
});

it('says why a yes was not taken', async () => {
  const f = await begin([todo('x', '删掉旧的登录方式')]);
  f.reply(
    'PATCH',
    `${TODOS}/x`,
    new RiftError(400, '它刚被改过，看一下最新的再改'),
  );
  await press('批准');
  expect(screen.getByRole('alert')).toHaveTextContent(
    '它刚被改过，看一下最新的再改',
  );
});

it('keeps several apart, and has nothing for what is ordinary', async () => {
  await begin([
    todo('x', '删掉旧的登录方式'),
    todo('y', '把数据库搬到新机器', { major: '搬的时候网站会停' }),
    todo('z', '首页换张图', {
      wait: undefined,
      column: 'next',
      ask: undefined,
    }),
  ]);
  expect(screen.getByText('有 2 件事等你批准，互不影响')).toBeTruthy();
  expect(screen.queryByText('搬的时候网站会停')).toBeNull();
  await press('把数据库搬到新机器');
  expect(screen.getByText('搬的时候网站会停')).toBeTruthy();
  expect(screen.queryByText('首页换张图')).toBeNull();
});

it('shows what became of it, with nothing left to tap', async () => {
  await begin(
    [],
    [
      {
        task_id: 'b',
        seq: 1,
        ts: '2026-12-26T08:00:00Z',
        type: 'notice',
        text: '你没有批准「删掉旧的登录方式」，先放着',
        from: [
          {
            task_id: 'b',
            title: '删掉旧的登录方式',
            kind: 'declined',
            answer: {
              id: 'x',
              title: '删掉旧的登录方式',
              said: 'later',
              note: '下周再说',
            },
          },
        ],
      },
    ],
  );
  expect(screen.getByText('你没有批准，先放着：下周再说')).toBeTruthy();
  expect(screen.queryByRole('button', { name: '批准' })).toBeNull();
});
