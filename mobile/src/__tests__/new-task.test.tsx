import type { Device, Project } from '@shared/types';
import { Stack } from 'expo-router';
import { fireEvent, renderRouter, screen } from 'expo-router/testing-library';

import NewTaskScreen from '@/app/new';
import TaskScreen from '@/app/task/[device]/[id]';
import { RiftError } from '@/rift/client';
import { RiftContext } from '@/rift/context';
import { TasksProvider } from '@/rift/tasks';
import { fakeClient } from '@/test-utils/fake-client';
import { dev } from '@/test-utils/fixtures';

const proj = (path: string, name: string, last?: string): Project => ({
  path,
  name,
  default_name: false,
  init_script: '',
  ...(last ? { last_used_at: last } : {}),
});

async function open(
  devices: Device[],
  projects: Record<string, Project[]>,
  prep?: (f: ReturnType<typeof fakeClient>) => void,
) {
  const f = fakeClient(() => Promise.resolve(devices));
  f.client.projects.mockImplementation((d: string) =>
    Promise.resolve(projects[d] ?? []),
  );
  prep?.(f);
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

it('starts a task in the chosen project and opens it', async () => {
  const f = await open(three, {
    nA: [
      proj('/w/rift', 'Rift'),
      proj('/w/web', '官网', '2026-12-14T09:00:00Z'),
    ],
    nB: [proj('/srv/app', 'App')],
  });
  expect(await screen.findByText('App')).toBeOnTheScreen();
  expect(screen.getByText('/srv/app')).toBeOnTheScreen();
  expect(screen.getByRole('radio', { name: /nas/ })).toBeDisabled();

  await fireEvent.press(screen.getAllByText('mbp')[0]);
  expect(await screen.findByText('官网')).toBeOnTheScreen();
  expect(f.client.projects).toHaveBeenLastCalledWith('nA');
  expect(
    screen
      .getAllByRole('radio', { name: /^(官网|Rift)$/ })
      .map((r) => (r.props.accessibilityState.selected ? '*' : '')),
  ).toEqual(['*', '']);
  expect(screen.getByText('/w/web')).toBeOnTheScreen();
  await fireEvent.press(screen.getByText('Rift'));
  expect(screen.getByText('/w/rift')).toBeOnTheScreen();
  await fireEvent.press(screen.getByText('官网'));
  expect(screen.getByRole('radio', { name: '自动' })).toBeSelected();
  await fireEvent.changeText(screen.getByLabelText('要做的事'), ' 修复重连 ');
  const reads = f.client.projects.mock.calls.length;
  await fireEvent.press(screen.getByText('开始'));

  expect(f.client.createTask).toHaveBeenCalledWith('nA', {
    workdir: '/w/web',
    agent: 'claude-code',
    permission_mode: 'auto',
    prompt: '修复重连',
    client_msg_id: expect.any(String),
  });
  expect(screen).toHavePathname('/task/nA/tnew');
  // Read again so the project just used moves to the front next time.
  expect(f.client.projects).toHaveBeenCalledTimes(reads + 1);
});

it('tells projects with the same name apart by their path', async () => {
  await open([dev('nA', 'mbp', true)], {
    nA: [proj('/a/x/app', 'app'), proj('/b/y/app', 'app')],
  });
  expect(await screen.findByText('app · x/app')).toBeOnTheScreen();
  expect(screen.getByText('app · y/app')).toBeOnTheScreen();
});

it('falls back to allowed directories when the device has no projects to offer', async () => {
  const f = await open([dev('nA', 'mbp', true)], {}, (g) => {
    g.client.projects.mockRejectedValue(new RiftError(404, 'not found'));
    g.client.workdirs.mockResolvedValue(['/w/rift']);
  });
  expect(await screen.findByText('rift')).toBeOnTheScreen();
  expect(screen.queryByRole('alert')).toBeNull();
  await fireEvent.changeText(screen.getByLabelText('要做的事'), '修复重连');
  await fireEvent.press(screen.getByText('开始'));
  expect(f.client.createTask).toHaveBeenCalledWith(
    'nA',
    expect.objectContaining({ workdir: '/w/rift' }),
  );
});

it('can still start a task that asks every time', async () => {
  const f = await open([dev('nA', 'mbp', true)], {
    nA: [proj('/w/rift', 'Rift')],
  });
  await screen.findByText('Rift');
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
    await screen.findByText(
      /mbp 还没有项目。请在那台设备的 Rift 设置里添加项目/,
    ),
  ).toBeOnTheScreen();
  await fireEvent.press(screen.getByText('开始'));
  expect(screen.getByRole('alert')).toHaveTextContent('先写下要做的事');
  await fireEvent.changeText(screen.getByLabelText('要做的事'), '修复重连');
  await fireEvent.press(screen.getByText('开始'));
  expect(screen.getByRole('alert')).toHaveTextContent('先选一个项目');
  expect(f.client.createTask).not.toHaveBeenCalled();
});

it('stays on the form and says why when the device refuses', async () => {
  const f = await open([dev('nA', 'mbp', true)], {
    nA: [proj('/w/rift', 'Rift')],
  });
  f.client.createTask.mockRejectedValueOnce(
    new RiftError(400, '工作目录不在允许列表里'),
  );
  await screen.findByText('Rift');
  await fireEvent.changeText(screen.getByLabelText('要做的事'), '修复重连');
  await fireEvent.press(screen.getByText('开始'));
  expect(screen.getByRole('alert')).toHaveTextContent('工作目录不在允许列表里');
  expect(screen).toHavePathname('/new');
});

it('explains when no device is online', async () => {
  await open([dev('nC', 'nas', false)], {});
  expect(await screen.findByRole('radio', { name: /nas/ })).toBeDisabled();
  expect(screen.getByText('项目')).toBeOnTheScreen();
});

it('runs the agent on another device with a chosen model', async () => {
  const withModels = dev('nA', 'mbp', true);
  withModels.info.agents = [
    {
      kind: 'claude-code',
      installed: true,
      logged_in: true,
      models: [{ id: 'claude-opus-4-6', name: 'Opus' }],
    },
    { kind: 'agy', installed: true, logged_in: true },
  ];
  const f = await open([dev('nB', 'box', true), withModels], {
    nB: [proj('/srv/app', 'App')],
  });
  await screen.findByText('App');
  // box executes; agy may run there but not on mbp, and mbp's models appear once it hosts the agent.
  expect(screen.getByRole('radio', { name: /Antigravity|agy/ })).toBeDisabled();
  await fireEvent.press(screen.getAllByText('mbp')[1]);
  expect(screen.getByRole('radio', { name: /Antigravity|agy/ })).toBeDisabled();
  await fireEvent.press(screen.getByText('Opus'));
  await fireEvent.changeText(screen.getByLabelText('要做的事'), '修复重连');
  await fireEvent.press(screen.getByText('开始'));
  expect(f.client.createTask).toHaveBeenCalledWith('nB', {
    workdir: '/srv/app',
    agent: 'claude-code',
    permission_mode: 'auto',
    prompt: '修复重连',
    client_msg_id: expect.any(String),
    agent_device_id: 'nA',
    model: 'claude-opus-4-6',
  });
});
