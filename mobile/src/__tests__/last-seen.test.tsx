import AsyncStorage from '@react-native-async-storage/async-storage';
import type { AccessibleDevice, Category, Project, Task } from '@shared/types';
import {
  act,
  fireEvent,
  screen,
  testRouter,
} from 'expo-router/testing-library';

import { fakeAppState } from '@/test-utils/app-state';
import { dev, task } from '@/test-utils/fixtures';
import { later, listed, openInW, wait } from '@/test-utils/open-app';

type App = Awaited<ReturnType<typeof openInW>>;

const tell = (f: App, device: string, ...tasks: Task[]) =>
  act(async () => {
    for (const task of tasks) f.emit(device, { kind: 'task', task });
  });
const kept = () => AsyncStorage.getItem('rift.lastseen');
const known = (device_id: string) => ({ device_id }) as AccessibleDevice;
const rift: Project = {
  path: '/w',
  name: 'Rift 仓库',
  default_name: false,
  init_script: 'export TOKEN=sk-secret',
};

// The app has seen task t1 on mbp, and was then closed.
async function seen() {
  const f = await openInW({
    prep: (f) => f.client.projects.mockResolvedValue([rift]),
  });
  await tell(f, 'nA', task('t1', 'idle'));
  await wait(2_000);
  await screen.unmount();
}

beforeEach(() => void jest.useFakeTimers());
afterEach(() => void jest.useRealTimers());

it('still shows the tasks of an offline device after a restart, but no keys', async () => {
  await seen();
  expect(await kept()).not.toContain('sk-secret');
  await openInW({ devices: [dev('nA', 'mbp', false)] });
  expect(listed()).toEqual(['# Rift 仓库', '任务 t1']);
  expect(screen.getByText('任务 t1').props.accessibilityHint).toBe('设备离线');
});

it('says why the conversation of a remembered task is not there, not that there is none', async () => {
  await seen();
  const f = await openInW({ devices: [dev('nA', 'mbp', false)] });
  await fireEvent.press(screen.getByText('任务 t1'));
  expect(screen).toHavePathname('/task/nA/t1');
  expect(screen.queryByText('还没有内容。')).toBeNull();
  expect(screen.getByText('等设备上线后才能看到对话记录。')).toBeOnTheScreen();
  expect(screen.queryByRole('alert')).toBeNull();

  f.history('nA', 't1', [
    { task_id: 't1', seq: 1, ts: '', type: 'user_message', text: '修一下' },
  ]);
  await f.setDevices([dev('nA', 'mbp', true)]);
  expect(screen.getByText('修一下')).toBeOnTheScreen();
});

it('says so too of a device that went offline just now', async () => {
  const f = await openInW();
  await tell(f, 'nA', task('t1', 'idle'));
  await f.setDevices([dev('nA', 'mbp', false)]);
  await fireEvent.press(screen.getByText('任务 t1'));
  expect(screen.queryByText('还没有内容。')).toBeNull();
  expect(screen.getByText('等设备上线后才能看到对话记录。')).toBeOnTheScreen();
  expect(screen.queryByRole('alert')).toBeNull();
});

it('waits until it knows who is logged in', async () => {
  await seen();
  const f = await openInW({
    devices: [dev('nA', 'mbp', false)],
    user: undefined,
  });
  expect(await kept()).toContain('任务 t1');
  await f.login('u1');
  expect(listed()).toEqual(['# Rift 仓库', '任务 t1']);
});

it('knows the name of a device the list does not have yet', async () => {
  await seen();
  await openInW({
    devices: [dev('nB', 'box', true)],
    prep: (f) => f.client.accessibleDevices.mockResolvedValue([known('nA')]),
  });
  expect(listed()).toEqual(['# Rift 仓库', '任务 t1']);
  expect(screen.getByText('1 个任务，mbp 离线')).toBeOnTheScreen();
});

it('takes the word of a device that is back over what it kept', async () => {
  await seen();
  const f = await openInW();
  // It has no projects any more.
  expect(listed()).toEqual(['# w', '任务 t1']);
  await tell(f, 'nA', task('t2', 'idle'));
  await act(async () => f.emit('nA', { kind: 'synced', task_ids: ['t2'] }));
  expect(listed()).toEqual(['# w', '任务 t2']);
});

it('forgets a device that left the account, once rift-server says so', async () => {
  await seen();
  const f = await openInW({
    devices: [dev('nB', 'box', true)],
    serverOnline: false,
    prep: (f) => f.client.accessibleDevices.mockResolvedValue([known('nB')]),
  });
  expect(listed()).toContain('任务 t1');
  expect(f.client.accessibleDevices).not.toHaveBeenCalled();
  await f.server(true);
  expect(f.client.accessibleDevices).toHaveBeenCalledTimes(1);
  expect(screen.queryByText('任务 t1')).toBeNull();
  expect(screen.queryByLabelText(/^只看一台设备/)).toBeNull();
  await wait(2_000);
  expect(await kept()).not.toMatch(/任务 t1|Rift 仓库/);
});

it('forgets nothing while rift-server does not answer', async () => {
  await seen();
  await openInW({
    devices: [],
    prep: (f) =>
      f.client.accessibleDevices.mockRejectedValue(new Error('连不上')),
  });
  expect(listed()).toEqual(['# Rift 仓库', '任务 t1']);
});

it('keeps the latest when the app goes to the background at once', async () => {
  const app = fakeAppState();
  const f = await openInW();
  await tell(f, 'nA', task('t1', 'idle'));
  expect(await kept()).toBeNull();
  await app.set('background');
  expect(await kept()).toContain('任务 t1');
  app.restore();
});

it('forgets the projects of a device that leaves while the app is open', async () => {
  const f = await openInW({
    devices: [dev('nA', 'mbp', true), dev('nB', 'box', true)],
    prep: (f) => f.client.projects.mockResolvedValue([rift]),
  });
  f.client.accessibleDevices.mockResolvedValue([known('nA')]);
  expect(screen.getByLabelText(/^只看一台设备/)).toBeOnTheScreen();
  await f.setDevices([dev('nA', 'mbp', true)]);
  expect(screen.queryByLabelText(/^只看一台设备/)).toBeNull();
});

it('deletes what it kept when somebody logs out, and shows the next account nothing of it', async () => {
  await seen();
  const f = await openInW({
    prep: (f) => f.client.projects.mockResolvedValue([rift]),
  });
  expect(listed()).toEqual(['# Rift 仓库', '任务 t1']);
  await f.login('');
  expect(await kept()).toBeNull();
  await wait(4_000);
  expect(await kept()).toBeNull();

  // Nothing of the first account may show, also not while nobody can say whose devices these are.
  f.devices.mockRejectedValueOnce(new Error('连不上'));
  f.client.accessibleDevices.mockRejectedValue(new Error('连不上'));
  await f.login('u2');
  // As the login page does.
  await testRouter.replace('/');
  expect(screen.getByText('正在读取设备…')).toBeOnTheScreen();
  expect(screen.queryByText('任务 t1')).toBeNull();
  await f.setDevices([dev('nB', 'box', true)]);
  expect(screen.getByText(/还没有任务/)).toBeOnTheScreen();
  expect(screen.queryByText('任务 t1')).toBeNull();
  expect(screen.queryByLabelText(/^只看一台设备/)).toBeNull();
});

it('gives the next account no projects that were asked for by the one before', async () => {
  const reply = later<Project[]>();
  const f = await openInW({
    prep: (f) => {
      f.client.projects.mockReturnValueOnce(reply.answer);
      // Else rift-server would soon say that the device is not theirs.
      f.client.accessibleDevices.mockRejectedValue(new Error('连不上'));
    },
  });
  await f.login('');
  f.devices.mockResolvedValue([dev('nB', 'box', true)]);
  await f.login('u2');
  await testRouter.replace('/');
  await reply.done([rift]);
  expect(screen.getByText(/还没有任务/)).toBeOnTheScreen();
  expect(screen.queryByLabelText(/^只看一台设备/)).toBeNull();
  await wait(2_000);
  expect(await kept()).not.toContain('Rift 仓库');
});

it('gives nothing to another account that is logged in at the next start', async () => {
  await seen();
  await openInW({ devices: [dev('nA', 'mbp', false)], user: 'u2' });
  expect(screen.queryByText('任务 t1')).toBeNull();
});

it('calls the work of a boss as the board did, on a device that is away since before the start', async () => {
  const both = (on: boolean) => ({
    url: '/task/nA/b1',
    devices: [dev('nA', 'mbp', true), dev('nB', '客厅电脑', on)],
    prep: (f: Pick<App, 'reply'>) => {
      f.reply('GET', '/v1/devices/nA/v1/categories', [
        { id: 'work', name: '工作', ways: { name: '小北' } } as Category,
      ]);
      f.reply('GET', '/v1/devices/nB/v1/todos?q=&ended=1', {
        todos: [
          {
            id: 'l',
            title: '文章列表按标签筛选',
            state: 'doing',
            column: 'now',
            task_id: 't2',
            version: 1,
          },
        ],
      });
    },
  });
  const boss = task('b1', 'idle', {
    title: '小北',
    role: 'boss',
    category_id: 'work',
  });
  const f = await openInW(both(true));
  await tell(f, 'nA', boss);
  await tell(
    f,
    'nB',
    task('t2', 'running', { title: 'tag filter', parent_task_id: 'b1' }),
  );
  await wait(2_000);
  await screen.unmount();

  await tell(await openInW(both(false)), 'nA', boss);
  await fireEvent.press(screen.getByRole('button', { name: /^任务和单独聊/ }));
  expect(
    screen.getByRole('button', { name: '引用：文章列表按标签筛选' }),
  ).toBeOnTheScreen();
  expect(screen.queryByText('tag filter')).toBeNull();
});
