import type { CutOff, Task } from '@shared/types';
import { act, fireEvent, screen } from 'expo-router/testing-library';

import { RiftError } from '@/rift/client';
import { dev, task } from '@/test-utils/fixtures';
import { later, openApp } from '@/test-utils/open-app';

type App = Awaited<ReturnType<typeof openApp>>;

const cut = (id: string, over: Partial<CutOff> = {}): Task =>
  task(id, 'interrupted', {
    cut_off: {
      id: `cut_${id}`,
      cause: 'sleep',
      at: '2026-12-28T20:00:00Z',
      break: 'night',
      ...over,
    },
  });
const tell = (f: App, ...tasks: Task[]) =>
  act(async () => {
    for (const t of tasks) f.emit('nA', { kind: 'task', task: t });
  });
const calls = (f: App) =>
  f.client.run.mock.calls
    .map(([r]) => [r.path, r.body])
    .filter(([path]) => String(path).includes('/continue'));
const press = (name: string) =>
  fireEvent.press(screen.getByRole('button', { name }));

beforeEach(() => void jest.useFakeTimers());
afterEach(() => void jest.useRealTimers());

describe('the first page', () => {
  it('has each and all of them go on, and only once', async () => {
    const f = await openApp({ devices: [dev('nA', 'mbp', true)] });
    f.client.run.mockResolvedValue({});
    await tell(
      f,
      cut('t1'),
      cut('t2'),
      cut('t3', { cause: '' }),
      cut('t4', { later: true }),
      task('t5', 'interrupted'),
    );
    expect(screen.getByText('3 个任务上次没做完')).toBeOnTheScreen();
    expect(screen.getAllByText('w · 电脑睡眠时断开')).toHaveLength(2);
    expect(screen.getByText('w · 没做完就断开了')).toBeOnTheScreen();
    await press('继续：任务 t2');
    expect(calls(f)).toEqual([
      ['/v1/devices/nA/v1/tasks/t2/continue', { cut_off_id: 'cut_t2' }],
    ]);
    await tell(f, task('t2', 'running', { last_seq: 2 }));
    expect(screen.getByText('2 个任务上次没做完')).toBeOnTheScreen();
    await press('全部继续');
    expect(calls(f).map(([path]) => path)).toEqual([
      '/v1/devices/nA/v1/tasks/t2/continue',
      '/v1/devices/nA/v1/tasks/t1/continue',
      '/v1/devices/nA/v1/tasks/t3/continue',
    ]);
  });

  it('puts them off everywhere', async () => {
    const f = await openApp({ devices: [dev('nA', 'mbp', true)] });
    f.client.run.mockResolvedValue({});
    await tell(f, cut('t1'));
    expect(screen.getByRole('button', { name: '继续' })).toBeOnTheScreen();
    await press('先不管');
    expect(calls(f)).toEqual([
      ['/v1/devices/nA/v1/tasks/t1/continue/later', { cut_off_id: 'cut_t1' }],
    ]);
    await tell(f, cut('t1', { later: true }));
    expect(screen.queryByText(/个任务上次没做完/)).toBeNull();
  });

  it('puts off only what was not told to go on yet', async () => {
    const f = await openApp({ devices: [dev('nA', 'mbp', true)] });
    f.client.run.mockResolvedValue({});
    await tell(f, cut('t1', { going: true }), cut('t2'));
    // Its answer is still on the way.
    const slow = later<object>();
    f.client.run.mockReturnValueOnce(slow.answer);
    await tell(f, cut('t3'));
    await press('继续：任务 t3');
    await press('先不管');
    expect(calls(f).map(([path]) => path)).toEqual([
      '/v1/devices/nA/v1/tasks/t3/continue',
      '/v1/devices/nA/v1/tasks/t2/continue/later',
    ]);
    await tell(f, cut('t2', { later: true }));
    // Nothing is left that could be put off.
    expect(screen.getByText('2 个任务上次没做完')).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: '先不管' })).toBeDisabled();
    await press('先不管');
    expect(calls(f)).toHaveLength(2);
    await slow.done({});
  });

  it('says why one could not go on', async () => {
    const f = await openApp({ devices: [dev('nA', 'mbp', true)] });
    await tell(f, cut('t1', { failed: '还连不上网络' }), cut('t2'));
    expect(screen.getByText('还连不上网络')).toBeOnTheScreen();
    expect(
      screen.getByRole('button', { name: '再试一次：任务 t1' }),
    ).toBeOnTheScreen();
    f.client.run.mockRejectedValueOnce(new RiftError(502, '设备暂时连不上'));
    await press('继续：任务 t2');
    expect(screen.getByText(/设备暂时连不上/)).toBeOnTheScreen();
  });
});

describe('the conversation', () => {
  it('lets it go on, also after it was put off', async () => {
    const f = await openApp({
      devices: [dev('nA', 'mbp', true)],
      url: '/task/nA/t1',
    });
    f.client.run.mockResolvedValue({});
    await tell(f, cut('t1', { later: true }));
    expect(
      screen.getByText('电脑睡眠时断开了。继续后会先核对做到哪了，再接着做'),
    ).toBeOnTheScreen();
    await press('继续');
    expect(calls(f)).toEqual([
      ['/v1/devices/nA/v1/tasks/t1/continue', { cut_off_id: 'cut_t1' }],
    ]);
    await tell(f, cut('t1', { going: true }));
    expect(screen.getByText('正在等网络恢复…')).toBeOnTheScreen();
    await tell(f, task('t1', 'running', { last_seq: 2 }));
    expect(screen.queryByText('上次没做完')).toBeNull();
  });

  it('has nothing of the kind for a task the user stopped', async () => {
    const f = await openApp({
      devices: [dev('nA', 'mbp', true)],
      url: '/task/nA/t1',
    });
    await tell(f, task('t1', 'interrupted'));
    expect(screen.queryByRole('button', { name: '继续' })).toBeNull();
  });
});
