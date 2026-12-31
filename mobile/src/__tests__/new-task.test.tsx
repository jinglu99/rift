import type {
  Device,
  Project,
  ProvidersView,
  WorktreeOptions,
} from '@shared/types';
import { act, fireEvent, screen } from 'expo-router/testing-library';

import { blank } from '@/components/new-task';
import { RiftError } from '@/rift/client';
import { keep } from '@/rift/kept';
import { rememberPick } from '@/rift/last-pick';
import { dev, task } from '@/test-utils/fixtures';
import { later, openApp, wait } from '@/test-utils/open-app';

beforeEach(() => void jest.useFakeTimers());
afterEach(() => void jest.useRealTimers());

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

describe('a device that goes away', () => {
  const two = (home: boolean) => [
    dev('nA', '工作电脑', true),
    dev('nB', '家里的电脑', home),
  ];
  const app = (path: string): Project => ({
    ...proj(path, 'web-app'),
    repo: 'code.example.com/me/web',
  });
  const begin = async (
    prep?: NonNullable<Parameters<typeof openApp>[0]>['prep'],
  ) => {
    const f = await open(
      two(true),
      {
        nA: [proj('/w/last', 'Last', '2026-12-14T09:00:00Z'), app('/w/web')],
        nB: [app('/home/web')],
      },
      prep,
    );
    await pick('设备', '家里的电脑');
    await write('改首页');
    return f;
  };
  const button = (name: string) => screen.getByRole('button', { name });

  it('stays chosen, says so, and goes on once it is back', async () => {
    const f = await begin();
    await pick('权限', /^每次询问/);
    await f.setDevices(two(false));
    expect(says('设备')).toBe('家里的电脑，离线');
    expect(says('项目')).toBe('web-app');
    expect(screen.getByText('「家里的电脑」离线了')).toBeOnTheScreen();
    expect(button('开始')).toBeDisabled();
    await start();
    expect(f.client.createTask).not.toHaveBeenCalled();
    await f.setDevices(two(true));
    expect(screen.queryByText('「家里的电脑」离线了')).toBeNull();
    expect(says('权限')).toBe('每次询问');
    await start();
    expect(f.client.createTask).toHaveBeenCalledWith(
      'nB',
      expect.objectContaining({ workdir: '/home/web', prompt: '改首页' }),
    );
  });

  it('changes only when the user says so, to the same project', async () => {
    const f = await begin();
    await f.setDevices(two(false));
    await fireEvent.press(button('换到「工作电脑」'));
    expect(says('设备')).toBe('工作电脑');
    expect(says('项目')).toBe('web-app');
    expect(screen.getByLabelText('要做的事')).toHaveDisplayValue('改首页');
    // It stays there when the other one is back.
    await f.setDevices(two(true));
    expect(says('设备')).toBe('工作电脑');
    await start();
    expect(f.client.createTask).toHaveBeenCalledWith(
      'nA',
      expect.objectContaining({ workdir: '/w/web' }),
    );
  });

  it('still says which project it is about when the page is made anew, and goes on in that one', async () => {
    const f = await begin();
    await f.setDevices(two(false));
    await fireEvent.press(screen.getByLabelText('取消'));
    await fireEvent.press(screen.getByRole('link', { name: '新建' }));
    expect(says('设备')).toBe('家里的电脑，离线');
    expect(says('项目')).toBe('web-app');
    await fireEvent.press(button('换到「工作电脑」'));
    expect(says('项目')).toBe('web-app');
    await start();
    expect(f.client.createTask).toHaveBeenCalledWith(
      'nA',
      expect.objectContaining({ workdir: '/w/web' }),
    );
  });

  it('also stays when nobody picked it', async () => {
    const f = await open(two(true), {
      nA: [app('/w/web')],
      nB: [app('/home/web')],
    });
    const was = says('设备');
    await f.setDevices(
      two(true).map((d) => ({ ...d, online: d.info.name !== was })),
    );
    expect(says('设备')).toBe(`${was}，离线`);
  });

  it('says that nothing is there', async () => {
    const f = await begin();
    await f.setDevices(two(false).map((d) => ({ ...d, online: false })));
    expect(screen.getByText('你的设备都离线了')).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: /^换到/ })).toBeNull();
  });

  const lost = async () => {
    const f = await begin((f) =>
      f.client.createTask.mockRejectedValueOnce(
        new RiftError(504, '这台设备没有响应'),
      ),
    );
    await start();
    return f;
  };
  const ids = (f: Awaited<ReturnType<typeof open>>) =>
    f.client.createTask.mock.calls.map((c) => c[1].client_msg_id);

  it('asks for the same again under the same id when nobody heard the answer', async () => {
    const f = await lost();
    expect(screen.getByText(/再点开始也不会开出两份/)).toBeOnTheScreen();
    await f.setDevices(two(false));
    expect(
      screen.getByText('「家里的电脑」没有回应，不知道收到没有'),
    ).toBeOnTheScreen();
    expect(button('开始')).toBeDisabled();
    await f.setDevices(two(true));
    expect(f.client.createTask).toHaveBeenCalledTimes(1);
    f.client.createTask.mockRejectedValueOnce(
      new RiftError(409, '这个任务已经创建过了'),
    );
    await start();
    expect(ids(f)[1]).toBe(ids(f)[0]);
    expect(screen.getByText('「家里的电脑」已经收到过')).toBeOnTheScreen();
    expect(button('开始')).toBeDisabled();
    // Only the user has another one made.
    await fireEvent.press(button('重新开始'));
    await start();
    expect(ids(f)[2]).not.toBe(ids(f)[0]);
  });

  it('tells that it arrived, and opens it', async () => {
    const f = await lost();
    await act(async () =>
      f.emit('nB', {
        kind: 'task',
        task: task('t_new', 'running', {
          title: '改首页',
          workdir: '/home/web',
        }),
      }),
    );
    expect(
      screen.getByText('「家里的电脑」收到了，任务已经开始'),
    ).toBeOnTheScreen();
    expect(button('开始')).toBeDisabled();
    await fireEvent.press(button('打开任务'));
    expect(screen).toHavePathname('/task/nB/t_new');
    await fireEvent.press(screen.getByLabelText('返回'));
    await fireEvent.press(screen.getByRole('link', { name: '新建' }));
    expect(screen.getByLabelText('要做的事')).toHaveDisplayValue('');
  });

  it('warns before the same is begun on another device', async () => {
    const f = await lost();
    await pick('设备', '工作电脑');
    expect(screen.getByText('「家里的电脑」可能已经收到了')).toBeOnTheScreen();
    expect(button('开始')).toBeDisabled();
    await fireEvent.press(button('还是换一台'));
    await start();
    expect(f.client.createTask).toHaveBeenLastCalledWith(
      'nA',
      expect.anything(),
    );
    expect(ids(f)[1]).not.toBe(ids(f)[0]);
  });

  it('takes an answer for one: the next is a request of its own', async () => {
    const f = await begin((f) =>
      f.client.createTask.mockRejectedValueOnce(
        new RiftError(400, '这个目录不在允许的工作目录里'),
      ),
    );
    await start();
    expect(screen.getByRole('alert')).toHaveTextContent(
      '这个目录不在允许的工作目录里',
    );
    await start();
    expect(ids(f)[1]).not.toBe(ids(f)[0]);
  });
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

const withAgents = (id: string, name: string) => {
  const d = dev(id, name, true);
  d.info.agents = [
    {
      kind: 'claude-code',
      installed: true,
      logged_in: true,
      models: [
        { id: 'claude-opus-4-6', name: 'Opus' },
        { id: 'claude-haiku', name: 'Haiku' },
      ],
    },
    { kind: 'agy', installed: true, logged_in: true },
  ];
  return d;
};
const model = (name: string) =>
  fireEvent.press(screen.getByRole('radio', { name }));
const done = () => fireEvent.press(screen.getByText('好了'));

it('runs the agent on another device with a chosen model and effort', async () => {
  const f = await open([dev('nB', 'box', true), withAgents('nA', 'mbp')], {
    nB: [proj('/srv/app', 'App')],
  });
  expect(says('模型')).toBe('Claude Code · 默认模型');
  await change('模型');
  // What other devices are logged in to is folded at first.
  expect(screen.queryByRole('radio', { name: 'Opus' })).toBeNull();
  await fireEvent.press(
    screen.getByRole('button', { name: /^mbp 上登录的账号/ }),
  );
  await model('Opus');
  await model('高');
  await done();
  expect(says('模型')).toBe('Claude Code · Opus · mbp');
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
    effort: 'high',
  });
  // The next one starts the same way.
  await fireEvent.press(screen.getByLabelText('返回'));
  await fireEvent.press(screen.getByRole('link', { name: '新建' }));
  expect(says('模型')).toBe('Claude Code · Opus · mbp');
});

it('has no effort for agy, and says why it cannot run', async () => {
  await open([withAgents('nA', 'mbp'), dev('nB', 'box', true)], {
    nA: [proj('/w/rift', 'Rift')],
    nB: [proj('/srv/app', 'App')],
  });
  await pick('设备', 'mbp');
  await change('模型');
  expect(screen.getByLabelText('推理强度')).toBeOnTheScreen();
  await model('Antigravity');
  expect(screen.queryByLabelText('推理强度')).toBeNull();
  await model('默认模型');
  expect(screen.queryByLabelText('推理强度')).toBeNull();
  await done();
  expect(says('模型')).toBe('Antigravity · 默认模型');
  await pick('设备', 'box');
  await write('修复重连');
  await start();
  expect(screen.getByRole('alert')).toHaveTextContent(
    '「Antigravity · 默认模型」现在用不了：未安装，去设置里安装',
  );
});

it('follows the account: its default model, without those it hides', async () => {
  await open(
    [withAgents('nA', 'mbp')],
    { nA: [proj('/w/rift', 'Rift')] },
    (f) =>
      f.reply('GET', '/v1/account/server/agent-prefs', {
        prefs: [
          {
            agent: 'claude-code',
            default_provider_id: '',
            default_model: 'claude-opus-4-6',
            default_effort: 'low',
            hidden_models: [{ provider_id: '', model: 'claude-haiku' }],
            revision: 1,
          },
        ],
      }),
  );
  expect(says('模型')).toBe('Claude Code · Opus');
  await change('模型');
  expect(screen.queryByRole('radio', { name: 'Haiku' })).toBeNull();
  expect(screen.getByRole('radio', { name: '低' })).toBeChecked();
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
  await change('模型');
  await model('gw-opus');
  await done();
  expect(says('模型')).toBe('Claude Code · gw-opus · 公司网关');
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
  expect(screen.getByRole('radio', { name: 'gw-opus' })).toBeDisabled();
  expect(screen.getByText('借用的设备已不在你的设备里')).toBeOnTheScreen();
});

it('offers only the sign-in when the device cannot list providers', async () => {
  await open([dev('nB', 'box', true)], { nB: [proj('/srv/app', 'App')] }, (f) =>
    f.client.providers.mockRejectedValue(
      new RiftError(403, '只有设备主人能查看'),
    ),
  );
  await change('模型');
  expect(screen.queryByText('只有设备主人能查看')).toBeNull();
  expect(screen.getByText('box 上登录的账号')).toBeOnTheScreen();
});

it('waits for the device to say whether the last provider still works', async () => {
  rememberPick({
    agent: 'claude-code',
    host: '',
    provider_id: 'p_gw',
    model: 'gw-opus',
    effort: '',
  });
  const answer = later<ProvidersView>();
  const f = await open(
    [dev('nB', 'box', true)],
    { nB: [proj('/srv/app', 'App')] },
    (f) => f.client.providers.mockReturnValue(answer.answer),
  );
  await write('修复重连');
  await start();
  expect(screen.getByRole('alert')).toHaveTextContent(
    '正在读取模型供应商，请稍等',
  );
  expect(f.client.createTask).not.toHaveBeenCalled();
  await answer.done(gateway(false));
  expect(says('模型')).toBe('Claude Code · 默认模型');
  await write('修复重连。');
  await start();
  expect(f.client.createTask).toHaveBeenCalled();
});

it('plans first when asked to, and can leave out the init script', async () => {
  const f = await open([dev('nA', 'mbp', true)], {
    nA: [{ ...proj('/w/rift', 'Rift'), init_script: 'npm ci' }],
  });
  await change('权限');
  await fireEvent.press(screen.getByRole('switch', { name: '先出计划' }));
  await fireEvent.press(screen.getByLabelText('关闭弹窗'));
  expect(says('权限')).toBe('自动，先出计划');
  expect(says('初始化脚本')).toBe('先跑初始化脚本');
  await change('初始化脚本');
  await write('重构');
  await start();
  expect(f.client.createTask).toHaveBeenCalledWith(
    'nA',
    expect.objectContaining({ plan: true, skip_init_script: true }),
  );
});

it('completes a slash command with those of the agent there', async () => {
  const f = await open(
    [dev('nA', 'mbp', true)],
    { nA: [proj('/w/rift', 'Rift')] },
    (f) =>
      f.reply(
        'GET',
        '/v1/devices/nA/v1/commands?agent=claude-code&workdir=%2Fw%2Frift',
        [
          { name: 'review', description: '审查改动', argument_hint: '<pr>' },
          { name: 'init', description: '写 CLAUDE.md', argument_hint: '' },
        ],
      ),
  );
  expect(screen.queryByLabelText('斜杠命令')).toBeNull();
  await write('/re');
  expect(screen.queryByLabelText(/^\/init/)).toBeNull();
  await fireEvent.press(screen.getByLabelText('/review，审查改动'));
  expect(screen.getByLabelText('要做的事')).toHaveDisplayValue('/review ');
  expect(screen.queryByLabelText('斜杠命令')).toBeNull();
  expect(f.client.run).toHaveBeenCalled();
});

describe('worktrees', () => {
  const options = '/v1/devices/nA/v1/worktree-options?workdir=%2Fw%2Frift';
  const branches = (q: string, sort: string, dir = '%2Fw%2Frift') =>
    `/v1/devices/nA/v1/worktree-branches?workdir=${dir}&q=${q}&sort=${sort}`;
  const plain: WorktreeOptions = {
    ok: true,
    default_branch: 'rift/1224',
    current: 'dev',
    has_changes: true,
    root: '/w/.worktrees',
  };
  const setup = (opts: WorktreeOptions | Error, over: Partial<Project> = {}) =>
    open(
      [dev('nA', 'mbp', true)],
      { nA: [{ ...proj('/w/rift', 'Rift'), ...over }] },
      (f) => f.reply('GET', options, opts),
    );
  const flip = (name: string) =>
    fireEvent.press(screen.getByRole('switch', { name }));

  it('works in one on a branch from where it is told to', async () => {
    const f = await setup(plain);
    f.reply('GET', branches('', 'recent'), {
      branches: [{ name: 'dev' }, { name: 'main' }],
      more: true,
    });
    f.reply('GET', branches('mai', 'recent'), {
      branches: [{ name: 'main' }],
      more: false,
    });
    expect(says('worktree')).toBe('原目录');
    await change('worktree');
    expect(screen.getByText('直接改原目录里的文件')).toBeOnTheScreen();
    await flip('新建 worktree');
    await flip('带上未提交的改动');
    await fireEvent.changeText(screen.getByLabelText('新分支名'), ' fix/a ');
    await fireEvent.press(screen.getByLabelText('基于分支：dev'));
    await wait();
    expect(screen.getByText(/只列出一部分/)).toBeOnTheScreen();
    await fireEvent.changeText(screen.getByLabelText('搜索分支'), 'mai');
    await wait();
    expect(screen.queryByRole('radio', { name: 'dev' })).toBeNull();
    await fireEvent.press(screen.getByRole('radio', { name: 'main' }));
    // They only go onto the branch they were made on.
    expect(screen.queryByRole('switch', { name: /带上/ })).toBeNull();
    await done();
    expect(says('worktree')).toBe('新 worktree  fix/a ');
    await write('修复');
    await start();
    expect(f.client.createTask).toHaveBeenCalledWith(
      'nA',
      expect.objectContaining({ worktree: { branch: 'fix/a', base: 'main' } }),
    );
  });

  it('needs a name for the branch', async () => {
    const f = await setup(plain);
    await change('worktree');
    await flip('新建 worktree');
    await fireEvent.changeText(screen.getByLabelText('新分支名'), ' ');
    await done();
    await write('修复');
    await start();
    expect(screen.getByRole('alert')).toHaveTextContent(
      '先填写 worktree 的分支名',
    );
    expect(f.client.createTask).not.toHaveBeenCalled();
  });

  it('says why there cannot be one', async () => {
    await setup({ ok: false, reason: '不是 git 仓库', has_changes: false });
    await change('worktree');
    expect(screen.getByText('不是 git 仓库')).toBeOnTheScreen();
    expect(
      screen.getByRole('switch', { name: '新建 worktree' }),
    ).toBeDisabled();
  });

  it('is not offered on the device of somebody else', async () => {
    await open([{ ...dev('nA', 'mbp', true), mine: false }], {
      nA: [proj('/w/rift', 'Rift')],
    });
    expect(screen.queryByLabelText(/^worktree：/)).toBeNull();
  });

  it('makes one in each repository of a group that is chosen', async () => {
    const f = await setup(
      {
        ok: true,
        default_branch: 'rift/1224',
        has_changes: false,
        repos: [
          { name: 'api', current: 'dev', base: 'dev', has_changes: true },
          { name: 'web', current: 'dev', base: 'dev', has_changes: false },
          { name: 'old', reason: '还没有提交', has_changes: false },
        ],
      },
      { multi_repo: true },
    );
    f.reply('GET', branches('', 'recent', '%2Fw%2Frift%2Fapi'), {
      branches: [{ name: 'main' }],
      more: false,
    });
    // A group starts with one: there is no other way to work on several repositories at once.
    expect(says('worktree')).toBe('新 worktree rift/1224');
    await change('worktree');
    expect(screen.getByRole('switch', { name: 'old' })).toBeDisabled();
    await flip('web');
    await flip('带上 api 里未提交的改动');
    await done();
    await write('修复');
    await start();
    expect(f.client.createTask).toHaveBeenCalledWith(
      'nA',
      expect.objectContaining({
        worktree: {
          branch: 'rift/1224',
          repos: [{ name: 'api', base: 'dev', carry_changes: true }],
        },
      }),
    );
    // Which repositories it was is remembered.
    await fireEvent.press(screen.getByLabelText('返回'));
    await fireEvent.press(screen.getByRole('link', { name: '新建' }));
    await change('worktree');
    expect(screen.getByRole('switch', { name: 'web' })).not.toBeChecked();
  });
});
