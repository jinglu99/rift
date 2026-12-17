import type { Device, Project, ProvidersView } from '@shared/types';
import { Stack } from 'expo-router';
import {
  act,
  fireEvent,
  renderRouter,
  screen,
} from 'expo-router/testing-library';

import NewTaskScreen from '@/app/new';
import TaskScreen from '@/app/task/[device]/[id]';
import { RiftError } from '@/rift/client';
import { RiftContext } from '@/rift/context';
import { TasksProvider } from '@/rift/tasks';
import { fakeClient } from '@/test-utils/fake-client';
import { dev, task } from '@/test-utils/fixtures';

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
  const shared = { ...dev('nA', 'mbp', true), mine: false };
  const f = await open([shared], {});
  expect(
    await screen.findByText(
      /mbp 还没有项目。请在那台设备的 Rift 设置里添加项目/,
    ),
  ).toBeOnTheScreen();
  // A device shared by someone else cannot hold chats.
  expect(screen.queryByRole('radio', { name: /^对话/ })).toBeNull();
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

describe('chats', () => {
  it('offers 对话 first and starts a chat without a project', async () => {
    const f = await open([dev('nA', 'mbp', true)], {
      nA: [proj('/w/rift', 'Rift')],
    });
    await screen.findByText('Rift');
    expect(screen.getByRole('radio', { name: /^Rift$/ })).toBeSelected();
    await fireEvent.press(screen.getByRole('radio', { name: /^对话/ }));
    expect(screen.queryByText('/w/rift')).toBeNull();
    await fireEvent.changeText(screen.getByLabelText('要做的事'), '聊聊');
    await fireEvent.press(screen.getByText('开始'));
    expect(f.client.createTask).toHaveBeenCalledWith('nA', {
      workdir: '',
      chat: true,
      agent: 'claude-code',
      permission_mode: 'auto',
      prompt: '聊聊',
      client_msg_id: expect.any(String),
    });
  });

  it('defaults to 对话 on a device without projects', async () => {
    const f = await open([dev('nA', 'mbp', true)], {});
    await screen.findByText(/mbp 还没有项目/);
    await fireEvent.changeText(screen.getByLabelText('要做的事'), '聊聊');
    await fireEvent.press(screen.getByText('开始'));
    expect(f.client.createTask).toHaveBeenCalledWith(
      'nA',
      expect.objectContaining({ workdir: '', chat: true }),
    );
  });

  it('defaults to 对话 when the device last started a chat', async () => {
    let release = (_: Project[]) => {};
    const f = await open([dev('nA', 'mbp', true)], {}, (g) =>
      g.client.projects.mockReturnValue(
        new Promise<Project[]>((r) => (release = r)),
      ),
    );
    await act(async () =>
      f.emit('nA', {
        kind: 'task',
        task: task('c1', 'idle', {
          chat: true,
          created_at: '2026-12-14T10:00:00Z',
        }),
      }),
    );
    await act(async () =>
      release([proj('/w/rift', 'Rift', '2026-12-14T09:00:00Z')]),
    );
    await screen.findByText('Rift');
    expect(screen.getByRole('radio', { name: /^对话/ })).toBeSelected();
  });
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

const gateway = (ready: boolean): ProvidersView => ({
  synced: true,
  providers: [
    {
      provider: {
        id: 'p_gw',
        kind: 'api_anthropic',
        name: '公司网关',
        base_url: 'https://gw.example.com',
        models: [{ id: 'gw-sonnet' }, { id: 'gw-opus' }],
        home_device_id: 'nA',
        key_revision: 0,
        revision: 1,
      },
      has_key: false,
      self: {
        device_id: 'nB',
        mode: 'via',
        via_device_id: 'nA',
        explicit: false,
        ready,
        ...(ready ? {} : { reason: '借用的设备已不在你的设备里' }),
      },
      devices: [],
    },
  ],
});

it('runs on a model provider the execution device can use', async () => {
  const f = await open(
    [dev('nB', 'box', true), dev('nA', 'mbp', true)],
    { nB: [proj('/srv/app', 'App')] },
    (f) => f.client.providers.mockResolvedValue(gateway(true)),
  );
  await screen.findByText('App');
  expect(f.client.providers).toHaveBeenCalledWith('nB');
  await fireEvent.press(await screen.findByText('公司网关'));
  // The provider decides where the agent runs, so those choices go away.
  expect(screen.queryByText('Agent 设备 · Agent 在这里运行')).toBeNull();
  expect(screen.queryByRole('radio', { name: '默认' })).toBeNull();
  await fireEvent.press(screen.getByText('gw-opus'));
  await fireEvent.changeText(screen.getByLabelText('要做的事'), '修复重连');
  await fireEvent.press(screen.getByText('开始'));
  expect(f.client.createTask).toHaveBeenCalledWith('nB', {
    workdir: '/srv/app',
    permission_mode: 'auto',
    prompt: '修复重连',
    client_msg_id: expect.any(String),
    provider_id: 'p_gw',
    agent: 'claude-code',
    model: 'gw-opus',
  });
});

it('shows why a provider cannot be used', async () => {
  await open([dev('nB', 'box', true)], { nB: [proj('/srv/app', 'App')] }, (f) =>
    f.client.providers.mockResolvedValue(gateway(false)),
  );
  expect(await screen.findByRole('radio', { name: /公司网关/ })).toBeDisabled();
  expect(screen.getByText(/借用的设备已不在你的设备里/)).toBeOnTheScreen();
});

it('offers only the sign-in when the device cannot list providers', async () => {
  await open([dev('nB', 'box', true)], { nB: [proj('/srv/app', 'App')] }, (f) =>
    f.client.providers.mockRejectedValue(
      new RiftError(403, '只有设备主人能查看'),
    ),
  );
  await screen.findByText('App');
  expect(screen.queryByText('额度')).toBeNull();
  expect(screen.queryByText('只有设备主人能查看')).toBeNull();
  expect(screen.getByText('Agent 设备 · Agent 在这里运行')).toBeOnTheScreen();
});
