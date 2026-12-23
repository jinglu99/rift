import type { Device, Project, ProvidersView } from '@shared/types';
import { act, fireEvent, screen } from 'expo-router/testing-library';

import { blank } from '@/components/new-task';
import { RiftError } from '@/rift/client';
import { keep } from '@/rift/kept';
import { dev, task } from '@/test-utils/fixtures';
import { openApp } from '@/test-utils/open-app';

const proj = (path: string, name: string, last?: string): Project => ({
  path,
  name,
  default_name: false,
  init_script: '',
  ...(last ? { last_used_at: last } : {}),
});

const open = (
  devices: Device[],
  projects: Record<string, Project[]>,
  prep?: NonNullable<Parameters<typeof openApp>[0]>['prep'],
) =>
  openApp({
    devices,
    url: '/new',
    prep: (f) => {
      f.client.projects.mockImplementation((d: string) =>
        Promise.resolve(projects[d] ?? []),
      );
      prep?.(f);
    },
  });

// The sentence that says where and how, a part at a time.
const says = (what: string) =>
  String(
    screen.getByRole('button', { name: new RegExp(`^${what}：`) }).props
      .accessibilityLabel,
  ).slice(what.length + 1);
const change = (what: string) =>
  fireEvent.press(
    screen.getByRole('button', { name: new RegExp(`^${what}：`) }),
  );
const pick = async (what: string, ...names: (string | RegExp)[]) => {
  await change(what);
  for (const name of names)
    await fireEvent.press(screen.getByRole('radio', { name }));
};
const write = (text: string) =>
  fireEvent.changeText(screen.getByLabelText('要做的事'), text);
const start = () => fireEvent.press(screen.getByText('开始'));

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
  expect(says('设备')).toBe('box');
  expect(says('项目')).toBe('App');
  await change('设备');
  expect(screen.getByRole('radio', { name: 'nas，离线' })).toBeDisabled();
  await fireEvent.press(screen.getByRole('radio', { name: 'mbp' }));
  expect(f.client.projects).toHaveBeenLastCalledWith('nA');
  expect(says('项目')).toBe('官网');
  await change('项目');
  expect(
    screen.getAllByRole('radio').map((r) => r.props.accessibilityLabel),
  ).toEqual(['只是聊聊，不用选项目', '官网，/w/web', 'Rift，/w/rift']);
  expect(screen.getByRole('radio', { name: '官网，/w/web' })).toBeChecked();
  await fireEvent.press(screen.getByRole('radio', { name: 'Rift，/w/rift' }));
  expect(says('项目')).toBe('Rift');
  await pick('项目', '官网，/w/web');
  expect(says('权限')).toBe('自动');
  await write(' 修复重连 ');
  const reads = f.client.projects.mock.calls.length;
  await start();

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
  await fireEvent.press(screen.getByLabelText('返回'));
  expect(screen).toHavePathname('/');
});

it('keeps what was written when it is closed, and nothing once the task has started', async () => {
  const f = await open([dev('nA', 'mbp', true)], {
    nA: [proj('/w/rift', 'Rift')],
  });
  await write('修复重连');
  await pick('权限', /^每次询问/);
  await fireEvent.press(screen.getByLabelText('取消'));
  expect(screen).toHavePathname('/');
  await fireEvent.press(screen.getByRole('link', { name: '新建' }));
  expect(screen.getByLabelText('要做的事')).toHaveDisplayValue('修复重连');
  expect(says('权限')).toBe('每次询问');
  await start();
  expect(f.client.createTask).toHaveBeenCalledTimes(1);
  await fireEvent.press(screen.getByLabelText('返回'));
  await fireEvent.press(screen.getByRole('link', { name: '新建' }));
  expect(screen.getByLabelText('要做的事')).toHaveDisplayValue('');
});

it('starts with the device it was opened for, until another is picked', async () => {
  keep('new.form', { ...blank, device: 'nB' });
  await openApp({ devices: three, url: '/new?device=nA' });
  expect(says('设备')).toBe('mbp');
  await pick('设备', 'box');
  expect(says('设备')).toBe('box');
});

it('tells projects with the same name apart by their path', async () => {
  await open([dev('nA', 'mbp', true)], {
    nA: [proj('/a/x/app', 'app'), proj('/b/y/app', 'app')],
  });
  await change('项目');
  for (const name of [/^app · x\/app/, /^app · y\/app/])
    expect(screen.getByRole('radio', { name })).toBeOnTheScreen();
});

it('falls back to allowed directories when the device has no projects to offer', async () => {
  const f = await open([dev('nA', 'mbp', true)], {}, (g) => {
    g.client.projects.mockRejectedValue(new RiftError(404, 'not found'));
    g.client.workdirs.mockResolvedValue(['/w/rift']);
  });
  expect(says('项目')).toBe('rift');
  expect(screen.queryByRole('alert')).toBeNull();
  await write('修复重连');
  await start();
  expect(f.client.createTask).toHaveBeenCalledWith(
    'nA',
    expect.objectContaining({ workdir: '/w/rift' }),
  );
});

it('can still start a task that asks every time', async () => {
  const f = await open([dev('nA', 'mbp', true)], {
    nA: [proj('/w/rift', 'Rift')],
  });
  await pick('权限', /^每次询问/);
  await write('修复重连');
  await start();
  expect(f.client.createTask).toHaveBeenCalledWith(
    'nA',
    expect.objectContaining({ permission_mode: 'ask' }),
  );
});

it('asks for the missing pieces before starting', async () => {
  const shared = { ...dev('nA', 'mbp', true), mine: false };
  const f = await open([shared], {});
  expect(says('项目')).toBe('选项目');
  await change('项目');
  expect(
    screen.getByText(/mbp 还没有项目。请在那台设备的 Rift 设置里添加项目/),
  ).toBeOnTheScreen();
  // A device shared by someone else cannot hold chats.
  expect(screen.queryByRole('radio')).toBeNull();
  await fireEvent.press(screen.getByLabelText('关闭弹窗'));
  await start();
  expect(screen.getByRole('alert')).toHaveTextContent('先写下要做的事');
  await write('修复重连');
  await start();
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
  await write('修复重连');
  await start();
  expect(screen.getByRole('alert')).toHaveTextContent('工作目录不在允许列表里');
  expect(screen).toHavePathname('/new');
  expect(screen.getByLabelText('要做的事')).toHaveDisplayValue('修复重连');
});

it('explains when no device is online', async () => {
  await open([dev('nC', 'nas', false)], {});
  expect(screen.getByText(/你的电脑都离线了/)).toBeOnTheScreen();
  expect(screen.getByRole('button', { name: '开始' })).toBeDisabled();
});

describe('chats', () => {
  it('starts a chat without a project', async () => {
    const f = await open([dev('nA', 'mbp', true)], {
      nA: [proj('/w/rift', 'Rift')],
    });
    expect(says('项目')).toBe('Rift');
    await pick('项目', /^只是聊聊/);
    expect(says('项目')).toBe('只是聊聊');
    await write('聊聊');
    await start();
    expect(f.client.createTask).toHaveBeenCalledWith('nA', {
      workdir: '',
      chat: true,
      agent: 'claude-code',
      permission_mode: 'auto',
      prompt: '聊聊',
      client_msg_id: expect.any(String),
    });
  });

  it('is the default on a device without projects', async () => {
    const f = await open([dev('nA', 'mbp', true)], {});
    await write('聊聊');
    await start();
    expect(f.client.createTask).toHaveBeenCalledWith(
      'nA',
      expect.objectContaining({ workdir: '', chat: true }),
    );
  });

  it('is the default when the device last started a chat', async () => {
    let release = (_projects: Project[]) => {};
    const f = await open([dev('nA', 'mbp', true)], {}, (g) =>
      g.client.projects.mockReturnValue(
        new Promise<Project[]>((r) => (release = r)),
      ),
    );
    expect(says('项目')).toBe('正在读取…');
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
    expect(says('项目')).toBe('只是聊聊');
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
  expect(says('模型')).toBe('Claude Code');
  await change('模型');
  // box executes; agy may run there but not on mbp, and mbp's models appear once it hosts the agent.
  expect(screen.getByRole('radio', { name: /^Antigravity/ })).toBeDisabled();
  await fireEvent.press(screen.getByRole('radio', { name: /^mbp/ }));
  expect(screen.getByRole('radio', { name: /^Antigravity/ })).toBeDisabled();
  await fireEvent.press(screen.getByRole('radio', { name: 'Opus' }));
  await fireEvent.press(screen.getByText('好了'));
  expect(says('模型')).toBe('mbp 的 Opus');
  await write('修复重连');
  await start();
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
  expect(f.client.providers).toHaveBeenCalledWith('nB');
  await pick('模型', /^公司网关/);
  // The provider decides where the agent runs, so those choices go away.
  expect(screen.queryByText('用哪台设备上登录的账号')).toBeNull();
  expect(screen.queryByRole('radio', { name: '默认' })).toBeNull();
  await fireEvent.press(screen.getByRole('radio', { name: 'gw-opus' }));
  await fireEvent.press(screen.getByText('好了'));
  expect(says('模型')).toBe('公司网关 的 gw-opus');
  await write('修复重连');
  await start();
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
  await change('模型');
  expect(screen.getByRole('radio', { name: /公司网关/ })).toBeDisabled();
  expect(screen.getByText(/借用的设备已不在你的设备里/)).toBeOnTheScreen();
});

it('offers only the sign-in when the device cannot list providers', async () => {
  await open([dev('nB', 'box', true)], { nB: [proj('/srv/app', 'App')] }, (f) =>
    f.client.providers.mockRejectedValue(
      new RiftError(403, '只有设备主人能查看'),
    ),
  );
  await change('模型');
  expect(screen.queryByText('额度')).toBeNull();
  expect(screen.queryByText('只有设备主人能查看')).toBeNull();
  expect(screen.getByText('用哪台设备上登录的账号')).toBeOnTheScreen();
});
