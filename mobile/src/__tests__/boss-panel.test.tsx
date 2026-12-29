import type { Category, CutOff, Task, Todo } from '@shared/types';
import { act, fireEvent, screen, within } from 'expo-router/testing-library';

import { RiftError } from '@/rift/client';
import { dev, task } from '@/test-utils/fixtures';
import { openApp } from '@/test-utils/open-app';

beforeEach(() => void jest.useFakeTimers());
afterEach(() => void jest.useRealTimers());

const TODOS = '/v1/devices/nA/v1/todos';
const boss = (id: string, title: string, category_id: string) =>
  task(id, 'idle', { title, role: 'boss', category_id });
const job = (id: string, status: Task['status'], over: Partial<Task> = {}) =>
  task(id, status, { parent_task_id: 'b1', ...over });
const talk = (id: string, over: Partial<Task> = {}) =>
  task(id, 'idle', { role: 'boss_chat', category_id: 'work', ...over });
const ready: Todo = {
  id: 'l',
  title: '登录不再掉线',
  state: 'doing',
  created_at: '2026-12-26T08:00:00Z',
  updated_at: '2026-12-26T08:00:00Z',
  version: 2,
  column: 'you',
  wait: 'test',
  task_id: 't1',
};

async function begin(tasks: Task[], todos: Todo[] = []) {
  const f = await openApp({
    devices: [dev('nA', 'mbp', true), dev('nOff', '客厅电脑', false)],
    url: '/task/nA/b1',
    prep: (f) => {
      f.reply('GET', `${TODOS}?q=&ended=1`, { todos });
      f.reply('GET', '/v1/devices/nA/v1/categories', [
        { id: 'work', name: '工作', ways: { name: '小北' } } as Category,
        { id: 'home', name: '个人', ways: { name: '阿满' } } as Category,
      ]);
    },
  });
  await act(async () => {
    for (const t of [boss('b1', '小北', 'work'), ...tasks])
      f.emit('nA', { kind: 'task', task: t });
  });
  return f;
}
const press = (name: string | RegExp) =>
  fireEvent.press(screen.getByRole('button', { name }));
const open = () => press(/^任务和单独聊/);
const part = (name: string) => within(screen.getByLabelText(name));

describe('the panel of a boss', () => {
  it('says how much waits, and settles it from the list', async () => {
    const f = await begin([job('t1', 'idle'), job('t2', 'running')], [ready]);
    await press('任务和单独聊，1 件等你');
    expect(part('任务').getByText('1 件等你，1 件在做')).toBeOnTheScreen();
    f.client.run.mockRejectedValueOnce(new RiftError(409, '它刚改过'));
    await press('没问题：任务 t1');
    expect(screen.getByRole('alert')).toHaveTextContent('它刚改过');

    const done = { ...ready, version: 3, state: 'done', column: 'done' };
    f.reply('PATCH', `${TODOS}/l`, done);
    f.reply('PUT', `${TODOS}/l`, done);
    f.reply('GET', `${TODOS}?q=&ended=1`, { todos: [done] });
    await press('没问题：任务 t1');
    expect(part('任务').getByText('1 件在做')).toBeOnTheScreen();
    expect(
      screen.getByRole('button', { name: '刚结束 1 件' }),
    ).toBeOnTheScreen();
  });

  it('has what failed or was cut off go on, but only leads to what it asks', async () => {
    const f = await begin([
      job('t1', 'error'),
      job('t2', 'interrupted', {
        cut_off: { id: 'c2', cause: 'sleep', at: '', break: 'night' },
      }),
      job('t3', 'waiting'),
    ]);
    await open();
    await press('继续：任务 t1');
    expect(f.client.send).toHaveBeenCalledTimes(1);
    expect(f.client.send).toHaveBeenCalledWith(
      'nA',
      't1',
      expect.objectContaining({ text: '接着做。' }),
    );
    // Once is enough, until what comes of it is here.
    await press('继续：任务 t1');
    expect(f.client.send).toHaveBeenCalledTimes(1);

    f.client.run.mockResolvedValue({});
    await press('继续：任务 t2');
    expect(f.client.run).toHaveBeenLastCalledWith(
      expect.objectContaining({
        path: '/v1/devices/nA/v1/tasks/t2/continue',
        body: { cut_off_id: 'c2' },
      }),
    );
    await press('去看看：任务 t3');
    expect(screen).toHavePathname('/task/nA/t3');
    expect(f.client.respond).not.toHaveBeenCalled();
  });

  it('can be asked to go on again each time it could not', async () => {
    const cut = (over: Partial<CutOff> = {}) =>
      job('t2', 'interrupted', {
        cut_off: { id: 'c2', cause: 'sleep', at: '', break: 'night', ...over },
      });
    const f = await begin([cut()]);
    const tell = (t: Task) =>
      act(async () => f.emit('nA', { kind: 'task', task: t }));
    const asked = () =>
      f.client.run.mock.calls.filter(([r]) => r.path.endsWith('/t2/continue'))
        .length;
    await open();
    f.client.run.mockResolvedValue({});
    await press('继续：任务 t2');
    await tell(cut({ going: true }));
    expect(part('任务').getAllByText(/正在等网络恢复/)[0]).toBeOnTheScreen();
    await tell(cut({ failed: '还连不上网络' }));
    expect(asked()).toBe(1);
    // It fails in the very same way: nothing about the task is any different.
    await press('再试一次：任务 t2');
    expect(asked()).toBe(2);
    await press('再试一次：任务 t2');
    expect(asked()).toBe(3);
  });

  it('no longer says that it was not heard once it is', async () => {
    const cut = (over: Partial<CutOff> = {}) =>
      job('t2', 'interrupted', {
        cut_off: { id: 'c2', cause: 'sleep', at: '', break: 'night', ...over },
      });
    const f = await begin([cut()]);
    await open();
    f.client.run.mockRejectedValueOnce(new RiftError(502, '设备没有回答'));
    await press('继续：任务 t2');
    expect(screen.getByRole('alert')).toHaveTextContent('设备没有回答');
    await act(async () =>
      f.emit('nA', { kind: 'task', task: cut({ going: true }) }),
    );
    expect(screen.queryByText('设备没有回答')).toBeNull();
    expect(part('任务').getAllByText(/正在等网络恢复/)[0]).toBeOnTheScreen();
  });

  it('has only what is of this boss, and no more what is archived', async () => {
    const f = await begin([
      boss('b2', '阿满', 'home'),
      job('t1', 'running'),
      job('t2', 'running', { parent_task_id: 'b2' }),
      talk('c1', { title: '要不要涨价' }),
      talk('c2', { title: '周末去哪', category_id: 'home' }),
    ]);
    await open();
    expect(part('任务').getByText('任务 t1')).toBeOnTheScreen();
    expect(part('任务').queryByText('任务 t2')).toBeNull();
    expect(part('单独聊').getByText('要不要涨价')).toBeOnTheScreen();
    expect(part('单独聊').queryByText('周末去哪')).toBeNull();
    await act(async () =>
      f.emit('nA', {
        kind: 'task',
        task: job('t1', 'idle', { archived: true }),
      }),
    );
    expect(part('任务').getByText(/^没有派出去的事/)).toBeOnTheScreen();
  });

  it('says how much of a talk is unread once it was opened', async () => {
    await begin([
      talk('c1', {
        title: '要不要涨价',
        unread: 2,
        seen_at: new Date().toISOString(),
      }),
    ]);
    await open();
    expect(part('单独聊').getByLabelText('2 条没看过')).toBeOnTheScreen();
  });

  it('puts talks of long ago behind a line', async () => {
    const at = new Date(Date.now() - 9 * 86_400_000).toISOString();
    await begin([
      ...[1, 2, 3, 4, 5, 6].map((i) => talk(`c${i}`)),
      talk('old', { title: '很久以前', updated_at: at, active_at: at }),
    ]);
    await open();
    expect(screen.queryByText('很久以前')).toBeNull();
    await press('更早的 2 段');
    await press(/^很久以前，9 天前/);
    expect(screen).toHavePathname('/task/nA/old');
  });

  it('says what will be there while there is nothing', async () => {
    await begin([]);
    await press('任务和单独聊');
    expect(part('任务').getByText(/^没有派出去的事/)).toBeOnTheScreen();
    expect(part('单独聊').getByText(/就在这里另开一段/)).toBeOnTheScreen();
  });
});
