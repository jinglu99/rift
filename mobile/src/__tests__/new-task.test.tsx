import type { Device } from '@shared/types';
import { Stack } from 'expo-router';
import { fireEvent, renderRouter, screen } from 'expo-router/testing-library';

import NewTaskScreen from '@/app/new';
import TaskScreen from '@/app/task/[device]/[id]';
import { RiftError } from '@/rift/client';
import { RiftContext } from '@/rift/context';
import { TasksProvider } from '@/rift/tasks';
import { fakeClient } from '@/test-utils/fake-client';
import { dev } from '@/test-utils/fixtures';

async function open(devices: Device[], dirs: Record<string, string[]>) {
  const f = fakeClient(() => Promise.resolve(devices));
  f.client.workdirs.mockImplementation((d: string) =>
    Promise.resolve(dirs[d] ?? []),
  );
  const Layout = () => (
    <RiftContext.Provider value={f.client}>
      <TasksProvider>
        <Stack screenOptions={{ headerShown: false }} />
      </TasksProvider>
    </RiftContext.Provider>
  );
  await renderRouter(
    {
      _layout: Layout,
      index: () => null,
      new: NewTaskScreen,
      'task/[device]/[id]': TaskScreen,
    },
    { initialUrl: '/new' },
  );
  return f;
}

const three = [
  dev('nB', 'box', true),
  dev('nA', 'mbp', true),
  dev('nC', 'nas', false),
];

it('starts a task on the chosen device and opens it', async () => {
  const f = await open(three, { nA: ['/w/rift', '/w/web'], nB: ['/srv/app'] });
  expect(await screen.findByText('/srv/app')).toBeOnTheScreen();
  expect(screen.getByRole('radio', { name: /nas/ })).toBeDisabled();

  await fireEvent.press(screen.getByText('mbp'));
  expect(await screen.findByText('/w/web')).toBeOnTheScreen();
  expect(f.client.workdirs).toHaveBeenLastCalledWith('nA');
  await fireEvent.press(screen.getByText('/w/web'));
  expect(screen.getByRole('radio', { name: '自动' })).toBeSelected();
  await fireEvent.changeText(screen.getByLabelText('要做的事'), ' 修复重连 ');
  await fireEvent.press(screen.getByText('开始'));

  expect(f.client.createTask).toHaveBeenCalledWith('nA', {
    workdir: '/w/web',
    agent: 'claude-code',
    permission_mode: 'auto',
    prompt: '修复重连',
    client_msg_id: expect.any(String),
  });
  expect(screen).toHavePathname('/task/nA/tnew');
});

it('can still start a task that asks every time', async () => {
  const f = await open([dev('nA', 'mbp', true)], { nA: ['/w/rift'] });
  await screen.findByText('/w/rift');
  await fireEvent.press(screen.getByText('每次询问'));
  await fireEvent.changeText(screen.getByLabelText('要做的事'), '修复重连');
  await fireEvent.press(screen.getByText('开始'));
  expect(f.client.createTask).toHaveBeenCalledWith(
    'nA',
    expect.objectContaining({ permission_mode: 'ask' }),
  );
});

it('asks for the missing pieces before starting', async () => {
  const f = await open([dev('nA', 'mbp', true)], {});
  expect(
    await screen.findByText(/mbp 还没有允许 Agent 使用的目录/),
  ).toBeOnTheScreen();
  await fireEvent.press(screen.getByText('开始'));
  expect(screen.getByRole('alert')).toHaveTextContent('先写下要做的事');
  await fireEvent.changeText(screen.getByLabelText('要做的事'), '修复重连');
  await fireEvent.press(screen.getByText('开始'));
  expect(screen.getByRole('alert')).toHaveTextContent('先选一个工作目录');
  expect(f.client.createTask).not.toHaveBeenCalled();
});

it('stays on the form and says why when the device refuses', async () => {
  const f = await open([dev('nA', 'mbp', true)], { nA: ['/w/rift'] });
  f.client.createTask.mockRejectedValueOnce(
    new RiftError(400, '工作目录不在允许列表里'),
  );
  await screen.findByText('/w/rift');
  await fireEvent.changeText(screen.getByLabelText('要做的事'), '修复重连');
  await fireEvent.press(screen.getByText('开始'));
  expect(screen.getByRole('alert')).toHaveTextContent('工作目录不在允许列表里');
  expect(screen).toHavePathname('/new');
});

it('explains when no device is online', async () => {
  await open([dev('nC', 'nas', false)], {});
  expect(await screen.findByRole('radio', { name: /nas/ })).toBeDisabled();
  expect(screen.queryByText('工作目录')).toBeOnTheScreen();
});
