import type {
  AdminUser,
  Device,
  DeviceAgentEnv,
  Extension,
  LegacyProject,
  Memory,
  MemoryScopeView,
  Project,
  ProjectRules,
  ProvidersView,
  ProviderView,
  Share,
  UpdateStatus,
} from '@shared/types';
import { act, fireEvent, screen } from 'expo-router/testing-library';

import { RiftError } from '@/rift/client';
import { local } from '@/rift/local';
import { hiddenProjects, mutedProjects } from '@/rift/marks';
import { dev, task } from '@/test-utils/fixtures';
import { listed, openApp, wait } from '@/test-utils/open-app';
import { tablet } from '@/test-utils/pages';

const mockCopied = jest.fn();
jest.mock('expo-clipboard', () => ({
  setStringAsync: (t: string) => mockCopied(t),
}));

beforeEach(() => {
  mockCopied.mockReset().mockResolvedValue(true);
  jest.useFakeTimers({ now: new Date('2026-12-24T10:30:00') });
});
afterEach(() => void jest.useRealTimers());

const own = (id: string, name: string, over: Partial<Device> = {}): Device => ({
  ...dev(id, name, true),
  mine: true,
  kind: 'computer',
  ...over,
});
const mbp = own('nA', 'mbp');
const box = own('nB', 'box', { kind: 'server' });
const project = (path: string, over: Partial<Project> = {}): Project => ({
  path,
  name: path.split('/').pop()!,
  default_name: true,
  init_script: '',
  group: { mode: 'auto' },
  ...over,
});
type App = Awaited<ReturnType<typeof openApp>>;
type Prep = NonNullable<Parameters<typeof openApp>[0]>['prep'];

const press = (name: string | RegExp) =>
  fireEvent.press(screen.getByLabelText(name));
const button = (name: string | RegExp) =>
  fireEvent.press(screen.getByRole('button', { name }));
const text = (name: string) => fireEvent.press(screen.getByText(name));
const type = (label: string, value: string) =>
  fireEvent.changeText(screen.getByLabelText(label), value);
const alert = () => screen.getByRole('alert');
const at = (d: string, rest: string) => `/v1/devices/${d}/v1${rest}`;
const server = (rest: string) => `/v1/account/server/${rest}`;

describe('the list of settings', () => {
  const names = () =>
    screen
      .getAllByRole('link')
      .map((l) => String(l.props.accessibilityLabel).split('，')[0]);

  it('has what the desktop has, users only for admins', async () => {
    await openApp({ url: '/settings' });
    expect(names()).toEqual([
      '账号',
      '通用',
      '界面',
      '项目',
      '任务和对话',
      '设备',
      'Agent 配置',
      '总管',
      '模型供应商',
      '记忆',
      '关于',
    ]);
  });

  it('finds settings, projects and devices by the words people use', async () => {
    await openApp({
      devices: [mbp],
      url: '/settings',
      prep: (f) =>
        f.client.projects.mockResolvedValue([project('/code/billing')]),
    });
    await type('搜索设置', '密码');
    expect(names()).toEqual(['修改密码']);
    await type('搜索设置', '开机');
    expect(screen.getByText(/没有找到/)).toBeOnTheScreen();
    await type('搜索设置', 'mbp');
    expect(names()).toEqual(['mbp']);
    await type('搜索设置', 'bill');
    await press('billing，项目 · mbp');
    expect(screen).toHavePathname('/settings/project');
    await press('返回');
    expect(screen).toHavePathname('/settings');
  });

  it('keeps the setting marked while one of its pages is open beside it', async () => {
    await openApp({
      devices: [mbp],
      url: '/settings/projects',
      size: tablet,
      prep: (f) => {
        f.client.projects.mockResolvedValue([project('/code/billing')]);
        f.reply('GET', at('nA', '/projects'), [project('/code/billing')]);
      },
    });
    await button('billing');
    expect(screen).toHavePathname('/settings/project');
    expect(screen.getByRole('link', { name: '项目' })).toBeSelected();
    await fireEvent.press(screen.getByRole('link', { name: '通用' }));
    expect(screen).toHavePathname('/settings/general');
    await press('返回');
    expect(screen).toHavePathname('/');
  });
});

describe('what only this phone keeps', () => {
  it('is the permission new tasks start with', async () => {
    await openApp({ url: '/settings/general' });
    expect(screen.getByRole('radio', { name: /^自动/ })).toBeChecked();
    await fireEvent.press(screen.getByRole('radio', { name: /^每次询问/ }));
    expect(screen.getByRole('radio', { name: /^每次询问/ })).toBeChecked();
    expect(local.getItem('rift.permission_mode')).toBe('ask');
  });

  it('is the size of messages and the background, shown at once', async () => {
    await openApp({ url: '/settings/appearance' });
    const said = () =>
      Object.assign(
        {},
        ...[screen.getByText('登录偶尔会失败，查一下原因').props.style].flat(9),
      ) as { fontSize: number };
    expect(said().fontSize).toBe(16);
    expect(screen.queryByText('恢复默认')).toBeNull();
    for (let i = 0; i < 9; i++) await button('大一点');
    expect(said().fontSize).toBe(22);
    expect(screen.getByRole('button', { name: '大一点' })).toBeDisabled();
    await fireEvent.press(screen.getByLabelText('浅色模式，米黄'));
    expect(screen.getByLabelText('浅色模式，米黄')).toBeChecked();
    expect(JSON.parse(local.getItem('rift.look')!)).toEqual({
      size: 22,
      light: '#f7f0e1',
      dark: '',
    });
    await text('恢复默认');
    expect(said().fontSize).toBe(16);
    expect(screen.getByLabelText('浅色模式，默认')).toBeChecked();
  });
});

describe('the account', () => {
  const change = async (f: App, old: string, next: string, again: string) => {
    await button('修改密码');
    await type('现在的密码', old);
    await type('新密码', next);
    await type('再输一次新密码', again);
    await button('保存新密码');
    return f.sent(`PUT ${server('password')}`);
  };

  it('has its password changed, and says what is wrong with a new one', async () => {
    const f = await openApp({
      url: '/settings/account',
      prep: (f) => f.reply('PUT', server('password'), {}),
    });
    expect(await change(f, 'old', 'short', 'short')).toHaveLength(0);
    expect(alert()).toHaveTextContent('新密码至少 8 位');
    await type('新密码', 'long enough');
    await button('保存新密码');
    expect(alert()).toHaveTextContent('两次输入的新密码不一样');
    await type('再输一次新密码', 'long enough');
    await button('保存新密码');
    expect(f.sent(`PUT ${server('password')}`)).toEqual([
      { old_password: 'old', new_password: 'long enough' },
    ]);
    expect(alert()).toHaveTextContent(/密码已修改/);
  });

  it('keeps nothing typed when the server refuses', async () => {
    const f = await openApp({
      url: '/settings/account',
      prep: (f) =>
        f.reply(
          'PUT',
          server('password'),
          new RiftError(403, '现在的密码不对', { error: '现在的密码不对' }),
        ),
    });
    await change(f, 'wrong', 'long enough', 'long enough');
    expect(alert()).toHaveTextContent('现在的密码不对');
    expect(screen.getByLabelText('现在的密码')).toHaveDisplayValue('');
  });

  it('offers a direct connection only when there is a choice', async () => {
    const f = await openApp({
      url: '/settings/account',
      account: { server_tailnet: true, server_relay: true, try_direct: true },
      prep: (f) => f.reply('PUT', '/v1/account/direct', {}),
    });
    const sw = screen.getByRole('switch', { name: '尝试直连' });
    expect(sw).toBeChecked();
    await fireEvent.press(sw);
    expect(
      f.client.run.mock.calls.map(([r]) => r).filter((r) => r.method !== 'GET'),
    ).toEqual([expect.objectContaining({ body: { try_direct: false } })]);
  });

  it('comes before anything else when an admin has reset the password', async () => {
    await openApp({
      account: { account: { must_change_password: true } as never },
    });
    expect(screen.getByText('设置新密码')).toBeOnTheScreen();
    expect(screen.queryByText('任务')).toBeNull();
  });
});

describe('users', () => {
  const user = (login: string, over: Partial<AdminUser> = {}): AdminUser => ({
    user_id: `u-${login}`,
    login,
    display_name: '',
    is_admin: false,
    disabled: false,
    devices: 1,
    must_change_password: false,
    created_at: '',
    ...over,
  });
  const admin = { account: { is_admin: true } as never };
  const prep: Prep = (f) => {
    f.reply('GET', server('admin/users'), [
      user('jinglu', { user_id: 'u1', is_admin: true }),
      user('chen'),
    ]);
    f.reply('POST', server('admin/users/u-chen/reset-password'), {
      temporary_password: 'tmp-1',
    });
    f.reply('POST', server('admin/users/u-chen/disable'), {});
    f.reply('POST', server('admin/invites'), {
      link: 'https://r/invite/x',
    });
  };

  it('are not for others than admins', async () => {
    const f = await openApp({ url: '/settings/users', prep });
    expect(screen.getByText('只有管理员能管理用户。')).toBeOnTheScreen();
    expect(screen.queryByText('邀请用户')).toBeNull();
    expect(f).toBeTruthy();
  });

  it('get a new password that is shown once, after confirming', async () => {
    const f = await openApp({ url: '/settings/users', account: admin, prep });
    expect(screen.getByRole('button', { name: 'jinglu' })).toBeDisabled();
    await button('chen');
    await button('重置密码');
    expect(
      f.sent(`POST ${server('admin/users/u-chen/reset-password')}`),
    ).toHaveLength(0);
    await button('重置');
    expect(screen.getByText('tmp-1')).toBeOnTheScreen();
    await button('复制');
    expect(mockCopied).toHaveBeenLastCalledWith('tmp-1');
  });

  it('are disabled after confirming, and invited by a link', async () => {
    const f = await openApp({ url: '/settings/users', account: admin, prep });
    await button('chen');
    await button('停用');
    await button('取消');
    expect(f.sent(`POST ${server('admin/users/u-chen/disable')}`)).toHaveLength(
      0,
    );
    await button('chen');
    await button('停用');
    await button('停用');
    expect(f.sent(`POST ${server('admin/users/u-chen/disable')}`)).toHaveLength(
      1,
    );
    expect(screen.getByRole('button', { name: '生成邀请链接' })).toBeDisabled();
    await type('对方的名字', ' 小陈 ');
    await button('生成邀请链接');
    expect(f.sent(`POST ${server('admin/invites')}`)).toEqual([
      { display_name: '小陈' },
    ]);
    expect(screen.getByText('https://r/invite/x')).toBeOnTheScreen();
  });
});

describe('projects', () => {
  const folders = {
    path: '/home/me',
    parent: '/home',
    dirs: [{ name: 'code', path: '/home/me/code' }],
  };
  const prep: Prep = (f) => {
    f.client.projects.mockImplementation(async (d: string) =>
      d === 'nA' ? [project('/code/web')] : [],
    );
    f.reply('GET', at('nA', '/projects'), [
      project('/code/web', { init_script: 'npm ci' }),
    ]);
    f.reply('GET', at('nA', '/agent-env'), {
      agents: { 'claude-code': 'export A=1\nexport B=2' },
    } satisfies DeviceAgentEnv);
    f.reply('GET', at('nA', '/folders'), folders);
    f.reply('GET', at('nA', '/folders?path=%2Fhome%2Fme%2Fcode'), {
      path: '/home/me/code',
      parent: '/home/me',
      dirs: [],
    });
    f.reply('POST', at('nA', '/workdirs'), {});
  };
  const open = (url: string, more: Prep = () => {}) =>
    openApp({
      devices: [mbp, own('nC', 'nas', { online: false })],
      url,
      prep: (f) => {
        prep(f);
        more(f);
      },
    });
  const web = '/settings/project?device=nA&path=%2Fcode%2Fweb';

  it('are listed per device, and one is added by its folder', async () => {
    const f = await open('/settings/projects');
    expect(screen.getByText('/code/web')).toBeOnTheScreen();
    expect(screen.getByText('nas，离线')).toBeOnTheScreen();
    await button('添加项目');
    await button('code');
    expect(screen.getByText('/home/me/code')).toBeOnTheScreen();
    await button('添加这个文件夹');
    expect(f.sent(`POST ${at('nA', '/workdirs')}`)).toEqual([
      { path: '/home/me/code' },
    ]);
    expect(screen.queryByText('添加这个文件夹')).toBeNull();
  });

  it('stay in the folder with the reason when one cannot be added', async () => {
    await open('/settings/projects', (f) =>
      f.reply(
        'POST',
        at('nA', '/workdirs'),
        new RiftError(400, '这个文件夹不能写', { error: '这个文件夹不能写' }),
      ),
    );
    await button('添加项目');
    await button('添加这个文件夹');
    expect(alert()).toHaveTextContent('这个文件夹不能写');
  });

  it('are changed as a whole', async () => {
    const f = await open(web, (f) =>
      f.reply('PUT', at('nA', '/projects'), () =>
        project('/code/web', { name: '官网', default_name: false }),
      ),
    );
    await type('名称', '官网');
    await type('初始化脚本', 'npm ci && npm run gen');
    expect(screen.getByText('mbp 给 Claude Code 设了 2 行')).toBeOnTheScreen();
    await fireEvent.press(
      screen.getByRole('switch', { name: '先用设备默认的' }),
    );
    await type('Claude Code 在这个项目里的启动环境', 'export C=3');
    await button('保存');
    expect(f.sent(`PUT ${at('nA', '/projects')}`)).toEqual([
      {
        path: '/code/web',
        name: '官网',
        name_was: '',
        init_script: 'npm ci && npm run gen',
        agent_startup_env: {
          'claude-code': { script: 'export C=3', no_inherit: true },
        },
      },
    ]);
    expect(alert()).toHaveTextContent('已保存');
  });

  it('say what a startup script changed, not to what', async () => {
    const f = await open(web, (f) =>
      f.reply('POST', at('nA', '/agent-env/test'), {
        ok: true,
        exit_code: 0,
        added: ['HTTPS_PROXY'],
        elapsed_ms: 120,
      }),
    );
    await button('测试');
    expect(screen.getByText('+ HTTPS_PROXY')).toBeOnTheScreen();
    expect(screen.getByText('通过，0.12s')).toBeOnTheScreen();
    expect(f.sent(`POST ${at('nA', '/agent-env/test')}`)).toEqual([
      expect.objectContaining({ scope: 'project', project_path: '/code/web' }),
    ]);
    // It is of what was tested.
    await type('Claude Code 在这个项目里的启动环境', 'x');
    expect(screen.queryByText('+ HTTPS_PROXY')).toBeNull();
  });

  it('are removed after confirming', async () => {
    const f = await open(web, (f) => {
      f.reply('DELETE', at('nA', '/workdirs'), {});
    });
    await button('移除项目');
    expect(screen.getByText(/都不会删除/)).toBeOnTheScreen();
    await button('移除');
    expect(
      f.client.run.mock.calls.filter(([r]) => r.method === 'DELETE'),
    ).toHaveLength(1);
    expect(screen).not.toHavePathname('/settings/project');
  });

  it('cannot be changed while the device is away', async () => {
    await open('/settings/project?device=nC&path=%2Fx');
    expect(screen.getByText(/设备离线/)).toBeOnTheScreen();
    expect(screen.queryByText('保存')).toBeNull();
  });
});

describe('the rules of a project group', () => {
  const url = '/settings/project-rules?device=nA&path=%2Fcode%2Fteam';
  const newer = own('nA', 'mbp', {
    info: { ...mbp.info, edits_rules: true },
  });
  const team = project('/code/team', { multi_repo: true, repos: [] });
  const rules = (over: Partial<ProjectRules> = {}): ProjectRules => ({
    path: '/code/team',
    agents: { name: 'AGENTS.md', state: 'ready', text: '# 规范\n一\n' },
    claude: { name: 'CLAUDE.md', state: 'missing' },
    ...over,
  });
  const show = (
    device: Device,
    to: string,
    r: ProjectRules | RiftError = rules(),
  ) =>
    openApp({
      devices: [device],
      url: to,
      prep: (f) => {
        f.client.projects.mockResolvedValue([team]);
        f.reply('GET', at('nA', '/projects'), [team]);
        f.reply('GET', at('nA', '/project-rules?path=%2Fcode%2Fteam'), r);
      },
    });

  it('are found on its page and can only be read', async () => {
    const f = await show(
      newer,
      '/settings/project?device=nA&path=%2Fcode%2Fteam',
    );
    expect(screen.getByText('AGENTS.md 2 行')).toBeOnTheScreen();
    await button('规范');
    expect(screen).toHavePathname('/settings/project-rules');
    expect(screen.getByText('# 规范\n一')).toBeOnTheScreen();
    expect(
      screen.getByText(/Claude Code 和 Antigravity 都会读/),
    ).toBeOnTheScreen();
    expect(screen.getByText(/要改请到电脑上/)).toBeOnTheScreen();
    expect(screen.queryByText('保存')).toBeNull();
    expect(
      f.client.run.mock.calls.filter(([r]) => r.method !== 'GET'),
    ).toHaveLength(0);
  });

  it('say who reads each when there are two', async () => {
    await show(
      newer,
      url,
      rules({ claude: { name: 'CLAUDE.md', state: 'ready', text: '# Mine' } }),
    );
    expect(screen.getByText(/只有 Antigravity 读/)).toBeOnTheScreen();
    expect(screen.getByText(/只有 Claude Code 读/)).toBeOnTheScreen();
    expect(screen.getByText('# Mine')).toBeOnTheScreen();
  });

  it('say why there is nothing to see', async () => {
    await show(
      newer,
      url,
      rules({
        agents: {
          name: 'AGENTS.md',
          state: 'blocked',
          problem: 'AGENTS.md 是符号链接',
        },
      }),
    );
    expect(screen.getByText('AGENTS.md 是符号链接。')).toBeOnTheScreen();
    expect(screen.queryByText(/要改请到电脑上/)).toBeNull();
    expect(screen.queryByText(/都会读/)).toBeNull();
  });

  it('are not asked for on a device that does not know them', async () => {
    const f = await show(mbp, url);
    expect(screen.getByText(/版本太旧/)).toBeOnTheScreen();
    expect(
      f.client.run.mock.calls.filter(([r]) => r.path.includes('project-rules')),
    ).toHaveLength(0);
  });

  it('wait for a device that is away', async () => {
    await show({ ...newer, online: false }, url);
    expect(screen.getByText(/设备离线/)).toBeOnTheScreen();
  });
});

describe('the menu of a project', () => {
  const open = async () => {
    const f = await openApp({
      devices: [mbp],
      prep: (f) => {
        f.client.projects.mockResolvedValue([project('/code/web')]);
        f.reply('POST', at('nA', '/tasks/t1/archive'), {});
      },
    });
    await act(async () => {
      f.emit('nA', {
        kind: 'task',
        task: task('t1', 'idle', { workdir: '/code/web' }),
      });
      f.emit('nA', {
        kind: 'task',
        task: task('t2', 'running', { workdir: '/code/web' }),
      });
    });
    await fireEvent(screen.getByTestId('group'), 'longPress');
    return f;
  };

  it('silences and hides it, which settings take back', async () => {
    const f = await open();
    await button('消息免打扰');
    expect([...mutedProjects.get()]).toHaveLength(1);
    // All other devices are to know.
    expect(f.sent('PUT /v1/project-marks')).toEqual([
      { projects: ['dir:nA:/code/web'], muted: true },
    ]);
    expect(screen.getByTestId('group')).toHaveAccessibleName(/免打扰/);
    await fireEvent(screen.getByTestId('group'), 'longPress');
    await button('取消免打扰');
    expect([...mutedProjects.get()]).toHaveLength(0);
    await fireEvent(screen.getByTestId('group'), 'longPress');
    await button('隐藏项目');
    expect(screen.queryByTestId('group')).toBeNull();
    expect([...hiddenProjects.get()]).toHaveLength(1);
  });

  it('archives what has ended, and says what stays', async () => {
    const f = await open();
    await button('归档所有任务');
    expect(screen.getByText(/里 1 个没在运行的任务/)).toBeOnTheScreen();
    expect(screen.getByText(/不会归档的：1 个运行中/)).toBeOnTheScreen();
    await button('归档');
    const sent = f.client.run.mock.calls
      .map(([r]) => r)
      .filter((r) => r.method !== 'GET');
    expect(sent).toHaveLength(1);
    expect(sent[0].path).toContain('/tasks/t1');
  });

  it('comes back from being hidden on the page of projects', async () => {
    hiddenProjects.set(['nA:/code/web'], false);
    await open();
    await button('隐藏项目');
    expect(listed()).not.toContain('> web');
  });
});

describe('all tasks and chats', () => {
  const open = async () => {
    const f = await openApp({
      devices: [mbp, own('nC', 'nas', { online: false })],
      url: '/settings/sessions',
      prep: (f) => {
        for (const id of ['t1', 't2']) {
          f.reply('POST', at('nA', `/tasks/${id}/archive`), {});
          f.reply('POST', at('nA', `/tasks/${id}/unarchive`), {});
          f.reply('DELETE', at('nA', `/tasks/${id}?keep_dirty=1`), {});
        }
      },
    });
    await act(async () => {
      for (const t of [
        task('t1', 'idle', { title: '登录页' }),
        task('t2', 'idle', { title: '支付页' }),
        task('t3', 'running', { title: '在跑' }),
      ])
        f.emit('nA', { kind: 'task', task: t });
    });
    return f;
  };
  const box = (name: string) =>
    screen.getByRole('checkbox', { name: `选中 ${name}` });
  const changes = (f: App) =>
    f.client.run.mock.calls
      .map(([r]) => r)
      .filter((r) => r.method !== 'GET')
      .map((r) => `${r.method} ${r.path.split('/v1/')[2]}`);

  it('drop from the picked ones what is filtered out', async () => {
    await open();
    await text('全选');
    expect(screen.getByText('已选 3 个')).toBeOnTheScreen();
    await type('按标题筛选', '登录');
    expect(screen.getByText('已选 1 个')).toBeOnTheScreen();
    await type('按标题筛选', '没有这个');
    expect(screen.queryByText(/^已选/)).toBeNull();
    await text('清除筛选');
    expect(box('支付页')).not.toBeChecked();
  });

  it('are deleted only after being told what goes', async () => {
    const f = await open();
    await text('全选');
    await button('删除 2 个');
    expect(screen.getByText('删除 2 个任务？')).toBeOnTheScreen();
    expect(screen.getByText(/另外选中的 1 个/)).toBeOnTheScreen();
    expect(changes(f)).toEqual([]);
    await fireEvent.press(
      screen.getAllByRole('button', { name: '删除 2 个' }).at(-1)!,
    );
    await wait();
    expect(changes(f).sort()).toEqual([
      expect.stringMatching(/^DELETE tasks\/t1/),
      expect.stringMatching(/^DELETE tasks\/t2/),
    ]);
    expect(alert()).toHaveTextContent(/删掉了 2 个/);
  });

  it('keep picked what failed, with the reason', async () => {
    const f = await open();
    f.client.run.mockImplementation(async ({ path }) => {
      if (path.includes('t2')) throw new RiftError(409, '磁盘满了', {});
      return {};
    });
    await fireEvent.press(box('登录页'));
    await fireEvent.press(box('支付页'));
    await button('归档 2 个');
    await wait();
    expect(alert()).toHaveTextContent(/归档了 1 个，1 个没归档：磁盘满了/);
    expect(box('登录页')).not.toBeChecked();
    expect(box('支付页')).toBeChecked();
    await button('知道了');
    expect(screen.queryByText(/没归档/)).toBeNull();
  });

  it('open from here', async () => {
    await open();
    await fireEvent.press(screen.getByRole('link', { name: '登录页' }));
    expect(screen).toHavePathname('/task/nA/t1');
  });
});

describe('a device', () => {
  const agent = (
    kind: 'claude-code' | 'agy',
    installed: boolean,
    on: boolean,
  ) => ({
    kind,
    installed,
    logged_in: on,
    ...(installed ? { version: '2' } : {}),
  });
  const full = own('nA', 'mbp', {
    path: 'direct',
    info: {
      ...mbp.info,
      agents: [agent('claude-code', true, true), agent('agy', false, false)],
      addresses: [{ kind: 'tailnet', ip: '100.64.0.2' }],
    } as Device['info'],
  });
  const share: Share = {
    user_id: 'u2',
    login: 'chen',
    display_name: '小陈',
    workdirs: ['~/Rift/chen'],
    created_at: '',
  };
  const prep: Prep = (f) => {
    f.client.projects.mockResolvedValue([project('/code/web')]);
    f.reply('GET', at('nA', '/device-settings'), {});
    f.reply('GET', at('nA', '/providers'), { providers: [], synced: true });
    f.reply('GET', at('nA', '/chat-root'), {
      path: '~/Rift/chats',
      default: true,
    });
    f.reply('GET', at('nA', '/worktree-root'), { path: '/wt', default: false });
    f.reply('GET', at('nA', '/read-dirs'), { dirs: ['/etc/nginx'] });
    f.reply('GET', server('devices'), [
      {
        device_id: 'nA',
        name: 'mbp',
        kind: 'computer',
        platform: '',
        node_id: '',
        created_at: '',
        last_seen_at: '',
        current: false,
      },
    ]);
    f.reply('GET', server('devices/nA/shares'), [share]);
    f.reply('GET', server('users'), [
      { user_id: 'u1', login: 'jinglu', display_name: '' },
      { user_id: 'u2', login: 'chen', display_name: '小陈' },
      { user_id: 'u3', login: 'lin', display_name: '小林' },
    ]);
  };
  const open = (more: Prep = () => {}, d = full) =>
    openApp({
      devices: [d],
      url: '/devices/nA',
      prep: (f) => {
        prep(f);
        more(f);
      },
    });

  it('is renamed, and says when a name will not do', async () => {
    const f = await open((f) => f.reply('PATCH', server('devices/nA'), {}));
    await press('改名');
    await type('设备名', ' ');
    await button('保存');
    expect(alert()).toBeOnTheScreen();
    await type('设备名', ' 书房 ');
    await button('保存');
    expect(f.sent(`PATCH ${server('devices/nA')}`)).toEqual([{ name: '书房' }]);
  });

  it('has its terminal closed to other devices', async () => {
    const f = await open((f) =>
      f.reply('PUT', at('nA', '/device-settings'), {
        remote_terminal: false,
      }),
    );
    const sw = () =>
      screen.getByRole('switch', { name: '允许从其他设备打开终端' });
    expect(sw()).toBeChecked();
    await fireEvent.press(sw());
    expect(sw()).not.toBeChecked();
    expect(f.sent(`PUT ${at('nA', '/device-settings')}`)).toEqual([
      { remote_terminal: false },
    ]);
  });

  describe('its background service', () => {
    const served = (
      managed_by: 'script' | 'desktop',
      version = '0.1.4',
      online = true,
    ) => ({
      ...full,
      online,
      info: {
        ...full.info,
        riftd_version: version,
        service: { installed: true, managed_by },
      },
    });
    const update =
      (over: Partial<UpdateStatus>) => (f: Parameters<NonNullable<Prep>>[0]) =>
        f.reply('GET', at('nA', '/update'), { latest: '0.1.5', ...over });

    it('says what is new and can be told to update by hand', async () => {
      const f = await open((f) => {
        update({ state: 'waiting', busy: { tasks: 1 } })(f);
        f.reply('PUT', at('nA', '/device-settings'), { auto_update: false });
      }, served('script'));
      expect(
        screen.getByText('0.1.4，0.1.5 已准备好，等手上的事做完'),
      ).toBeOnTheScreen();
      await button('更新方式，空闲时自动更新');
      await fireEvent.press(screen.getByRole('radio', { name: '手动更新' }));
      expect(f.sent(`PUT ${at('nA', '/device-settings')}`)).toEqual([
        { auto_update: false },
      ]);
      expect(
        screen.getByRole('button', { name: '更新方式，手动更新' }),
      ).toBeOnTheScreen();
    });

    it('asks before cutting something off, and does not call it offline then', async () => {
      const f = await open((f) => {
        update({ state: 'ready', busy: { tasks: 2, terminals: 1 } })(f);
        f.reply('POST', at('nA', '/update/install'), {
          state: 'installing',
          latest: '0.1.5',
        });
      }, served('script'));
      await button('立即更新');
      expect(
        screen.getByText('2 个任务没做完，1 个终端开着。'),
      ).toBeOnTheScreen();
      expect(f.sent(`POST ${at('nA', '/update/install')}`)).toHaveLength(0);
      await button('仍然更新');
      expect(f.sent(`POST ${at('nA', '/update/install')}`)).toHaveLength(1);
      expect(screen.getByText('0.1.4，正在更新到 0.1.5')).toBeOnTheScreen();
      expect(screen.queryByRole('button', { name: '立即更新' })).toBeNull();

      await f.setDevices([served('script', '0.1.4', false)]);
      expect(
        screen.getByText('正在更新到 0.1.5，马上回来。'),
      ).toBeOnTheScreen();
      update({ state: 'current' })(f);
      await f.setDevices([served('script', '0.1.5')]);
      expect(screen.getByText('0.1.5，已是最新')).toBeOnTheScreen();
    });

    it('looks again before it decides whether to ask', async () => {
      const f = await open((f) => {
        update({ state: 'waiting' })(f);
        f.reply('POST', at('nA', '/update/install'), {
          state: 'installing',
          latest: '0.1.5',
        });
      }, served('script'));
      // A task has begun since the page last read.
      update({ state: 'waiting', busy: { tasks: 1 } })(f);
      await button('立即更新');
      expect(screen.getByText('1 个任务没做完。')).toBeOnTheScreen();
      expect(f.sent(`POST ${at('nA', '/update/install')}`)).toHaveLength(0);
    });

    it('knows of an update that was started elsewhere, and believes the device about its version', async () => {
      const f = await open(
        update({ state: 'installing', version: '0.1.4' }),
        served('script'),
      );
      expect(screen.getByText('0.1.4，正在更新到 0.1.5')).toBeOnTheScreen();
      await f.setDevices([served('script', '0.1.4', false)]);
      expect(
        screen.getByText('正在更新到 0.1.5，马上回来。'),
      ).toBeOnTheScreen();
      // Back, while the list of devices still has the version it had.
      update({ state: 'current', version: '0.1.5' })(f);
      await f.setDevices([served('script', '0.1.4')]);
      expect(screen.getByText('0.1.5，已是最新')).toBeOnTheScreen();
    });

    it('updates right away when there is nothing to cut off, and says why it could not', async () => {
      const f = await open((f) => {
        update({ state: 'waiting' })(f);
        f.reply(
          'POST',
          at('nA', '/update/install'),
          new Error('没能替换程序：没有写入权限'),
        );
      }, served('script'));
      await button('立即更新');
      expect(f.sent(`POST ${at('nA', '/update/install')}`)).toHaveLength(1);
      expect(alert()).toHaveTextContent('没能替换程序：没有写入权限');
    });

    it('checks again when asked', async () => {
      const f = await open((f) => {
        update({ state: 'failed', error: '连不上 GitHub，稍后会再试' })(f);
        f.reply('POST', at('nA', '/update/check'), { state: 'checking' });
      }, served('script'));
      expect(
        screen.getByText('0.1.4，连不上 GitHub，稍后会再试'),
      ).toBeOnTheScreen();
      await button('重试');
      expect(f.sent(`POST ${at('nA', '/update/check')}`)).toHaveLength(1);
      expect(screen.getByText('0.1.4，正在检查')).toBeOnTheScreen();
    });

    it('is left alone where the desktop app or nobody looks after it', async () => {
      const f = await open(update({ state: 'ready' }), served('desktop'));
      expect(screen.getByText('0.1.4，随桌面端更新')).toBeOnTheScreen();
      expect(screen.queryByText(/更新方式/)).toBeNull();
      expect(f.sent(`GET ${at('nA', '/update')}`)).toHaveLength(0);
    });

    it('shows only the version of a riftd too old to say', async () => {
      await open(() => {}, served('script'));
      expect(screen.getByText('0.1.4')).toBeOnTheScreen();
      expect(screen.queryByText(/更新方式/)).toBeNull();
      expect(screen.queryByRole('button', { name: /更新/ })).toBeNull();
    });
  });

  it('is kept awake while plugged in', async () => {
    const f = await open((f) => {
      f.reply('GET', at('nA', '/device-settings'), { keep_awake: false });
      f.reply('PUT', at('nA', '/device-settings'), { keep_awake: true });
    });
    const sw = () => screen.getByRole('switch', { name: '插着电源时保持唤醒' });
    expect(sw()).not.toBeChecked();
    await fireEvent.press(sw());
    expect(sw()).toBeChecked();
    expect(f.sent(`PUT ${at('nA', '/device-settings')}`)).toEqual([
      { keep_awake: true },
    ]);
  });

  it('offers no staying awake where the device cannot', async () => {
    await open();
    expect(
      screen.getByRole('switch', { name: '允许从其他设备打开网页' }),
    ).toBeOnTheScreen();
    expect(
      screen.queryByRole('switch', { name: '插着电源时保持唤醒' }),
    ).toBeNull();
  });

  it('has its pages closed to other devices', async () => {
    const f = await open((f) =>
      f.reply('PUT', at('nA', '/device-settings'), { remote_ports: false }),
    );
    const sw = () =>
      screen.getByRole('switch', { name: '允许从其他设备打开网页' });
    expect(sw()).toBeChecked();
    await fireEvent.press(sw());
    expect(sw()).not.toBeChecked();
    expect(f.sent(`PUT ${at('nA', '/device-settings')}`)).toEqual([
      { remote_ports: false },
    ]);
  });

  it('says what it has, and takes what the user adds', async () => {
    const f = await open((f) => {
      f.reply('GET', at('nA', '/capabilities'), {
        tools: [
          { kind: 'system', name: 'macos' },
          { kind: 'mcp', name: 'docs' },
        ],
      });
      f.reply('GET', at('nA', '/device-settings'), {
        tools: [{ name: '公司内网' }],
      });
      f.reply('PUT', at('nA', '/device-settings'), {
        tools: [{ name: '公司内网' }, { name: '安卓真机' }],
      });
    });
    expect(screen.getByText('macOS')).toBeOnTheScreen();
    expect(screen.getByText('公司内网')).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('button', { name: '加一个' }));
    await fireEvent.changeText(
      screen.getByLabelText('名字，例如：公司内网'),
      '安卓真机',
    );
    await fireEvent.press(screen.getByText('保存'));
    expect(screen.getByText('安卓真机')).toBeOnTheScreen();
    expect(f.sent(`PUT ${at('nA', '/device-settings')}`)).toEqual([
      { tools: [{ name: '公司内网' }, { name: '安卓真机' }] },
    ]);
  });

  it('opens a page to someone it is shared with, and takes it back', async () => {
    const people = [
      { user_id: 'u_a', name: '小林' },
      { user_id: 'u_b', name: '阿明' },
    ];
    const f = await open((f) => {
      f.reply('GET', at('nA', '/port-grants'), { grants: [], people });
      f.reply('PUT', at('nA', '/port-grants'), {
        grants: [
          {
            port: 3000,
            user_id: 'u_b',
            user_name: '阿明',
            expires_at: '2026-12-25T10:30:00',
          },
        ],
        people,
      });
      f.reply('DELETE', at('nA', '/port-grants/3000/u_b'), {
        grants: [],
        people,
      });
    });
    await button('开放一个网页');
    await type('端口', '70000');
    await button('开放');
    expect(alert()).toHaveTextContent('端口是 1 到 65535 之间的数字');
    await type('端口', '3000');
    await press('阿明');
    await button('开放');
    expect(f.sent(`PUT ${at('nA', '/port-grants')}`)).toEqual([
      { port: 3000, user_id: 'u_b' },
    ]);
    expect(screen.getByText('localhost:3000 开放给 阿明')).toBeOnTheScreen();
    expect(screen.getByText('还有 24 小时自动收回')).toBeOnTheScreen();
    await button('收回');
    expect(screen.queryByText('localhost:3000 开放给 阿明')).toBeNull();
  });

  it('is shared with somebody by folders, and taken back after confirming', async () => {
    const f = await open((f) => {
      f.reply('PUT', server('devices/nA/shares'), {});
      f.reply('DELETE', server('devices/nA/shares?user_id=u2'), {});
    });
    await button('分享给别人');
    expect(screen.queryByText('jinglu')).toBeNull();
    await fireEvent.press(screen.getByRole('radio', { name: /^小林/ }));
    expect(screen.getByLabelText('可以访问的目录')).toHaveDisplayValue(
      '~/Rift/lin',
    );
    await type('可以访问的目录', '/code/web\n\n/code/web\n/docs');
    await button('保存');
    expect(f.sent(`PUT ${server('devices/nA/shares')}`)).toEqual([
      { user_id: 'u3', workdirs: ['/code/web', '/docs'] },
    ]);
    await text('撤销');
    expect(
      f.sent(`DELETE ${server('devices/nA/shares?user_id=u2')}`),
    ).toHaveLength(0);
    await fireEvent.press(
      screen.getAllByRole('button', { name: '撤销' }).at(-1)!,
    );
    expect(
      f.sent(`DELETE ${server('devices/nA/shares?user_id=u2')}`),
    ).toHaveLength(1);
  });

  it('leads to the settings of its agents, without saying whether they are signed in', async () => {
    await open();
    expect(screen.queryByText(/未安装|已登录/)).toBeNull();
    expect(screen.queryByText('Antigravity')).toBeNull();
    await button('模型、启动环境、技能和 MCP');
    expect(screen).toHavePathname('/settings/agents');
  });

  it('lets nobody but its owner see or change what is on it', async () => {
    await open(() => {}, { ...full, mine: false, owner_name: '小林' });
    expect(screen.getByText(/只有设备主人能看到和修改/)).toBeOnTheScreen();
    for (const t of ['改名', '分享', '移除设备', '对话文件夹'])
      expect(screen.queryByLabelText(t)).toBeNull();
    expect(screen.queryByText('模型、启动环境、技能和 MCP')).toBeNull();
  });

  it('can only be shared or removed while it is away', async () => {
    const f = await open((f) => f.reply('DELETE', server('devices/nA'), {}), {
      ...full,
      online: false,
    });
    expect(screen.getByText(/不在线，上线后才能修改/)).toBeOnTheScreen();
    expect(screen.queryByText('对话文件夹')).toBeNull();
    await button('移除设备');
    await button('确定移除');
    expect(f.sent(`DELETE ${server('devices/nA')}`)).toHaveLength(1);
  });

  it('says when its Rift is too old for a setting', async () => {
    await open((f) =>
      f.reply(
        'GET',
        at('nA', '/worktree-root'),
        new RiftError(404, '404 page not found'),
      ),
    );
    expect(alert()).toHaveTextContent(/版本太旧/);
  });
});

describe('agents', () => {
  const skill = (id: string, on: boolean): Extension =>
    ({
      id,
      kind: 'skill',
      name: id,
      description: '说明',
      status: 'ok',
      agents: ['claude-code', 'agy'],
      enabled_agents: on ? ['claude-code'] : [],
      source: 'claude',
      origin: 'link',
    }) as unknown as Extension;
  const withModels = own('nA', 'mbp', {
    info: {
      ...mbp.info,
      agents: [
        {
          kind: 'claude-code',
          installed: true,
          logged_in: true,
          models: [
            { id: 'opus', name: 'Opus' },
            { id: 'sonnet', name: 'Sonnet' },
          ],
        },
      ],
    } as unknown as Device['info'],
  });
  const prep: Prep = (f) => {
    f.reply('GET', server('agent-prefs'), { prefs: [] });
    f.reply('PUT', server('agent-prefs/claude-code'), {});
    f.reply('GET', at('nA', '/projects'), []);
    f.reply('GET', at('nA', '/device-settings'), {});
    f.reply('GET', at('nA', '/agent-env'), {
      agents: { agy: 'export KEEP=1' },
    });
    f.reply('PUT', at('nA', '/agent-env'), (() => ({
      agents: { agy: 'export KEEP=1', 'claude-code': 'export P=1' },
    })) as never);
    f.reply('GET', at('nA', '/extensions'), {
      items: [skill('review', false)],
    });
  };
  const open = (more: Prep = () => {}) =>
    openApp({
      devices: [withModels, box],
      url: '/settings/agents?device=nA',
      prep: (f) => {
        prep(f);
        more(f);
      },
    });

  it('get a default model and hide others, for the whole account', async () => {
    const f = await open();
    await button(/^默认模型/);
    await fireEvent.press(screen.getByRole('radio', { name: /^Sonnet/ }));
    await button(/^菜单里显示哪些模型/);
    await fireEvent.press(screen.getByRole('switch', { name: 'Opus' }));
    await button('保存模型设置');
    expect(f.sent(`PUT ${server('agent-prefs/claude-code')}`)).toEqual([
      expect.objectContaining({
        default_model: 'sonnet',
        hidden_models: [{ provider_id: '', model: 'opus' }],
      }),
    ]);
  });

  it('cannot have their models changed while the server is away', async () => {
    await open((f) =>
      f.reply('GET', server('agent-prefs'), new RiftError(502, '连不上', {})),
    );
    expect(screen.getByRole('button', { name: '保存模型设置' })).toBeDisabled();
    expect(screen.getByRole('button', { name: /^默认模型/ })).toBeDisabled();
  });

  it('have their startup script saved without touching that of another', async () => {
    const f = await open();
    await type('脚本', 'export P=1');
    await button('保存启动环境');
    expect(f.sent(`PUT ${at('nA', '/agent-env')}`)).toEqual([
      { agents: { agy: 'export KEEP=1', 'claude-code': 'export P=1' } },
    ]);
  });

  it('use a skill or not, and lose one after confirming', async () => {
    const f = await open((f) => {
      f.reply('PATCH', at('nA', '/extensions/review'), skill('review', true));
      f.reply('DELETE', at('nA', '/extensions/review'), {});
    });
    await button('review，没启用');
    await button('启用');
    expect(f.sent(`PATCH ${at('nA', '/extensions/review')}`)).toEqual([
      { enabled_agents: ['claude-code'] },
    ]);
    await button('review，已启用');
    await button('移除');
    await button('移除');
    expect(f.sent(`DELETE ${at('nA', '/extensions/review')}`)).toHaveLength(1);
    expect(screen.queryByText('review')).toBeNull();
  });

  it('import what the device has of its own', async () => {
    const f = await open((f) => {
      f.reply('GET', at('nA', '/extensions/scan'), {
        found: [
          { ...skill('deploy', false), imported: false },
          { ...skill('old', false), imported: true },
        ],
      });
      f.reply('POST', at('nA', '/extensions/import'), {
        items: [skill('deploy', true)],
      });
    });
    await button('扫描这台设备');
    expect(screen.getByRole('radio', { name: /^old/ })).toBeDisabled();
    await fireEvent.press(screen.getByRole('radio', { name: /^deploy/ }));
    await button(/^导入 1/);
    expect(f.sent(`POST ${at('nA', '/extensions/import')}`)).toEqual([
      { ids: ['deploy'] },
    ]);
    expect(screen.getByText('deploy')).toBeOnTheScreen();
  });
});

describe('model providers', () => {
  const view = (over: Partial<ProviderView> = {}): ProviderView => ({
    provider: {
      id: 'p1',
      kind: 'api_anthropic',
      name: '智谱',
      base_url: 'https://a.example',
      models: [{ id: 'glm-5', name: '' }],
      home_device_id: 'nA',
      revision: 3,
    } as unknown as ProviderView['provider'],
    has_key: true,
    self: { device_id: 'nA', mode: 'direct', explicit: false, ready: true },
    devices: [
      { device_id: 'nA', mode: 'direct', explicit: false, ready: true },
      {
        device_id: 'nB',
        mode: 'via',
        via_device_id: 'nA',
        explicit: false,
        ready: true,
      },
    ],
    ...over,
  });
  const prep: Prep = (f) => {
    f.reply('GET', server('providers'), { providers: [view().provider] });
    f.reply('GET', at('nA', '/providers'), {
      providers: [view()],
      synced: true,
      self_device_id: 'nA',
    } satisfies ProvidersView);
    f.reply('POST', at('nA', '/providers/models'), {
      models: [
        { id: 'glm-5', name: '' },
        { id: 'glm-5-air', name: '' },
      ],
    });
  };
  const open = (url: string, more: Prep = () => {}, devices = [mbp, box]) =>
    openApp({
      devices,
      url,
      prep: (f) => {
        prep(f);
        more(f);
      },
    });

  describe('and the accounts agents are signed in with', () => {
    const agent = (
      kind: 'claude-code' | 'agy',
      installed: boolean,
      logged_in: boolean,
    ) => ({
      kind,
      installed,
      logged_in,
      ...(installed ? { version: '2' } : {}),
    });
    const having = (d: Device, ...agents: ReturnType<typeof agent>[]) => ({
      ...d,
      info: { ...d.info, agents },
    });
    const idle: Prep = (f) => {
      for (const d of ['nA', 'nB'])
        for (const a of ['claude-code', 'agy'])
          f.reply('GET', at(d, `/agents/${a}/install`), {
            agent: a,
            status: 'idle',
          });
    };

    it('say how each is on the own devices that are online', async () => {
      await open('/settings/providers', idle, [
        having(mbp, agent('claude-code', true, true)),
        having(box, agent('claude-code', true, false)),
        own('nC', 'air', { online: false }),
        having(own('nD', 'mei', { mine: false }), agent('agy', true, false)),
      ]);
      expect(screen.getByText('Claude Code 账号')).toBeOnTheScreen();
      expect(screen.queryByText('Antigravity 账号')).toBeNull();
      expect(screen.getByText('已登录，2')).toBeOnTheScreen();
      expect(screen.getByText('未登录，2')).toBeOnTheScreen();
      expect(screen.getByText('登录')).toBeOnTheScreen();
      expect(screen.getByText(/^air 不在线/)).toBeOnTheScreen();
      expect(screen.queryByText('mei')).toBeNull();
    });

    it('open the sign-in of the one that was asked for', async () => {
      const devices = [
        having(mbp, agent('claude-code', true, false)),
        having(box, agent('claude-code', true, false)),
      ];
      await open(
        '/settings/agents?device=nB',
        (f) => {
          idle(f);
          f.reply('GET', server('agent-prefs'), { prefs: [] });
          f.reply('GET', at('nB', '/providers'), {
            providers: [],
            synced: true,
          });
          f.reply('GET', at('nB', '/projects'), []);
          f.reply('GET', at('nB', '/device-settings'), {});
          f.reply('GET', at('nB', '/agent-env'), { agents: {} });
          f.reply('GET', at('nB', '/extensions'), { items: [] });
        },
        devices,
      );
      await button(/^Claude Code 在这台设备上/);
      expect(screen).toHavePathname('/settings/providers');
      expect(screen.getByText('在 box 上登录 Claude Code')).toBeOnTheScreen();
      expect(screen.queryByText('在 mbp 上登录 Claude Code')).toBeNull();
    });

    it('have a missing agent installed, following how far that is', async () => {
      let state: object = { agent: 'agy', status: 'idle' };
      const f = await open(
        '/settings/providers',
        (f) => {
          f.reply('GET', at('nA', '/agents/agy/install'), () => state);
          f.reply('GET', at('nA', '/agents/claude-code/install'), () => state);
          f.reply('POST', at('nA', '/agents/agy/install'), () => {
            state = { agent: 'agy', status: 'running', output: '下载中' };
            return state;
          });
        },
        [
          having(
            mbp,
            agent('claude-code', true, true),
            agent('agy', false, false),
          ),
        ],
      );
      await text('安装');
      expect(screen.getByText('正在安装…')).toBeOnTheScreen();
      state = {
        agent: 'agy',
        status: 'failed',
        error: '没有网络',
        manual_command: 'curl x | sh',
      };
      await wait(1500);
      expect(alert()).toHaveTextContent('没有网络');
      expect(screen.getByText('curl x | sh')).toBeOnTheScreen();
      expect(f.sent(`POST ${at('nA', '/agents/agy/install')}`)).toHaveLength(1);
      await text('重试');
      expect(f.sent(`POST ${at('nA', '/agents/agy/install')}`)).toHaveLength(2);
    });
  });

  describe('and the proxies they are reached through', () => {
    const withClaude = (d: Device) => ({
      ...d,
      info: {
        ...d.info,
        agents: [
          { kind: 'claude-code' as const, installed: true, logged_in: true },
        ],
      },
    });
    const prepared: Prep = (f) => {
      for (const d of ['nA', 'nB'])
        f.reply('GET', at(d, '/agents/claude-code/install'), {
          agent: 'claude-code',
          status: 'idle',
        });
      f.reply('GET', at('nA', '/device-settings'), {
        proxies: {
          'agent:claude-code': {
            mode: 'custom',
            url: 'http://me@h:1',
            has_password: true,
          },
        },
      });
      f.reply('GET', at('nB', '/device-settings'), { proxies: {} });
    };

    it('are changed for the account of an agent, on several devices at once', async () => {
      const f = await open(
        '/settings/providers',
        (f) => {
          prepared(f);
          for (const d of ['nA', 'nB'])
            f.reply('PUT', at(d, '/device-settings'), { proxies: {} });
        },
        [withClaude(mbp), withClaude(box)],
      );
      await fireEvent.press(screen.getByText('mbp 经 h:1；其他跟随启动环境'));
      expect(screen).toHavePathname('/settings/proxy');
      expect(screen.getByLabelText('代理地址')).toHaveDisplayValue(
        'http://me@h:1',
      );
      expect(screen.getByText(/密码已保存/)).toBeOnTheScreen();
      await type('代理地址', 'http://h');
      await button('保存');
      expect(alert()).toHaveTextContent(/端口/);
      await type('代理地址', 'http://h:2');
      await fireEvent.press(screen.getByRole('switch', { name: 'box' }));
      await button('保存');
      const change = {
        proxies: { 'agent:claude-code': { mode: 'custom', url: 'http://h:2' } },
      };
      expect(f.sent(`PUT ${at('nA', '/device-settings')}`)).toEqual([change]);
      expect(f.sent(`PUT ${at('nB', '/device-settings')}`)).toEqual([change]);
      expect(screen).toHavePathname('/settings/providers');
    });

    it('are tried before they are saved, and a failure stays on the page', async () => {
      const f = await open(
        '/settings/proxy?source=p1',
        (f) => {
          prepared(f);
          f.reply('POST', at('nA', '/providers/test'), {
            ok: false,
            message: '连不上设置的代理',
          });
          f.reply(
            'PUT',
            at('nA', '/device-settings'),
            new RiftError(502, '这台设备现在离线', {}),
          );
        },
        [mbp, box],
      );
      // Only the device that reaches the provider itself has a say.
      expect(screen.queryByText('同时用到')).toBeNull();
      await fireEvent.press(screen.getByRole('radio', { name: /^用这个代理/ }));
      await type('代理地址', 'socks5://h:3');
      await button('测试');
      expect(alert()).toHaveTextContent('连不上设置的代理');
      expect(f.sent(`POST ${at('nA', '/providers/test')}`)).toEqual([
        expect.objectContaining({
          provider_id: 'p1',
          proxy: { mode: 'custom', url: 'socks5://h:3' },
        }),
      ]);
      await button('保存');
      expect(alert()).toHaveTextContent('这台设备现在离线');
      expect(screen).toHavePathname('/settings/proxy');
    });

    it('cannot be set where Rift is from before them', async () => {
      await open(
        '/settings/providers',
        (f) => {
          prepared(f);
          for (const d of ['nA', 'nB'])
            f.reply('GET', at(d, '/device-settings'), {});
        },
        [withClaude(mbp), withClaude(box)],
      );
      expect(screen.getAllByText(/版本太旧/).length).toBeGreaterThan(0);
      for (const b of screen.getAllByRole('button', { name: '代理' }))
        expect(b).toBeDisabled();
    });
  });

  it('have the way each device uses them changed', async () => {
    const f = await open('/settings/providers', (f) =>
      f.reply('PUT', at('nA', '/providers/p1/route'), view()),
    );
    await button('box');
    await fireEvent.press(screen.getByRole('radio', { name: '本机直连' }));
    expect(f.sent(`PUT ${at('nA', '/providers/p1/route')}`)).toEqual([
      { provider_id: 'p1', device_id: 'nB', mode: 'direct' },
    ]);
  });

  it('are opened to the other devices, or kept from them, in one choice', async () => {
    const mine = view();
    mine.provider.sharing = 'private';
    const opened = view();
    opened.provider = { ...mine.provider, sharing: 'relay', revision: 4 };
    const f = await open('/settings/providers', (f) => {
      f.reply('GET', at('nA', '/providers'), {
        providers: [mine],
        synced: true,
        self_device_id: 'nA',
      } satisfies ProvidersView);
      f.reply('PUT', at('nA', '/providers/p1'), opened);
    });
    expect(screen.getByText(/密钥不同步到其他设备/)).toBeOnTheScreen();
    // Devices are not set one by one now.
    expect(screen.queryByRole('button', { name: /box/ })).toBeNull();
    await button(/谁能用/);
    await fireEvent.press(screen.getByRole('radio', { name: '转发' }));
    expect(f.sent(`PUT ${at('nA', '/providers/p1')}`)).toEqual([
      expect.objectContaining({ sharing: 'relay', revision: 3 }),
    ]);
    expect(screen.getByText(/其他设备经 .* 转发/)).toBeOnTheScreen();
  });

  it('are tested without anything being saved', async () => {
    const f = await open('/settings/providers', (f) => {
      const v = view();
      v.provider.key_header = 'authorization';
      f.reply('GET', at('nA', '/providers'), {
        providers: [v],
        synced: true,
        self_device_id: 'nA',
      } satisfies ProvidersView);
      f.reply('POST', at('nA', '/providers/test'), {
        ok: false,
        message: '密钥不对',
      });
    });
    await text('测试');
    expect(alert()).toHaveTextContent(/密钥不对/);
    expect(f.sent(`POST ${at('nA', '/providers/test')}`)).toEqual([
      expect.objectContaining({ key_header: 'authorization' }),
    ]);
    expect(
      f.client.run.mock.calls.filter(([r]) => r.method === 'PUT'),
    ).toHaveLength(0);
  });

  it('are changed without a key ever being sent or asked for', async () => {
    const f = await open('/settings/provider?id=p1', (f) =>
      f.reply('PUT', at('nA', '/providers/p1'), {}),
    );
    expect(screen.queryByLabelText('密钥')).toBeNull();
    expect(screen.getByText('已有，在电脑上才能改')).toBeOnTheScreen();
    await type('名称', '智谱 GLM');
    await fireEvent.press(screen.getByRole('radio', { name: 'glm-5-air' }));
    await button('保存');
    const [sent] = f.sent(`PUT ${at('nA', '/providers/p1')}`) as Record<
      string,
      unknown
    >[];
    expect(sent).toMatchObject({ name: '智谱 GLM', revision: 3 });
    expect((sent.models as { id: string }[]).map((m) => m.id)).toEqual([
      'glm-5',
      'glm-5-air',
    ]);
    expect(sent).not.toHaveProperty('api_key');
  });

  it('have the way their key is sent changed, and the models read again that way', async () => {
    const f = await open('/settings/provider?id=p1', (f) =>
      f.reply('PUT', at('nA', '/providers/p1'), {}),
    );
    await button(/^密钥发送方式/);
    await fireEvent.press(screen.getByRole('radio', { name: /^仅 x-api-key/ }));
    const asked = f.sent(`POST ${at('nA', '/providers/models')}`) as Record<
      string,
      unknown
    >[];
    expect(asked).toHaveLength(2);
    expect(asked[0]).not.toHaveProperty('key_header');
    expect(asked[1]).toMatchObject({ key_header: 'x_api_key' });
    await button('保存');
    expect(f.sent(`PUT ${at('nA', '/providers/p1')}`)).toEqual([
      expect.objectContaining({ key_header: 'x_api_key' }),
    ]);
  });

  it('show what the provider said when a test fails', async () => {
    const f = await open('/settings/provider?id=p1', (f) =>
      f.reply('POST', at('nA', '/providers/test'), {
        ok: false,
        message: '供应商拒绝了这个请求（状态码 400）\n供应商原话：no tenant。',
      }),
    );
    await button('测试');
    expect(f.sent(`POST ${at('nA', '/providers/test')}`)).toHaveLength(1);
    expect(screen.getByText('供应商原话：no tenant。')).toBeOnTheScreen();
  });

  it('are not tried at another address with the saved key', async () => {
    const f = await open('/settings/provider?id=p1');
    const asked = f.sent(`POST ${at('nA', '/providers/models')}`).length;
    await type('服务地址', 'https://evil.example');
    expect(screen.getByText(/不会发到新地址/)).toBeOnTheScreen();
    expect(screen.queryByText('重新获取')).toBeNull();
    expect(screen.getByRole('button', { name: '测试' })).toBeDisabled();
    expect(f.sent(`POST ${at('nA', '/providers/models')}`)).toHaveLength(asked);
  });

  it('can only be looked at while no device is there', async () => {
    await open('/settings/providers', () => {}, [
      own('nA', 'mbp', { online: false }),
    ]);
    expect(screen.getByText(/都不在线/)).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: '编辑' })).toBeDisabled();
  });

  it('are deleted after confirming', async () => {
    const f = await open('/settings/provider?id=p1', (f) =>
      f.reply('DELETE', at('nA', '/providers/p1?revision=3'), {}),
    );
    await button('删除供应商');
    await button('删除');
    expect(
      f.sent(`DELETE ${at('nA', '/providers/p1?revision=3')}`),
    ).toHaveLength(1);
  });
});

describe('what agents remember', () => {
  const scope = 'repo:example.com/a/app#';
  const listPath = (sc: string, deleted = false) =>
    at(
      'nA',
      `/memories?scope=${encodeURIComponent(sc)}${deleted ? '&deleted=1' : ''}`,
    );
  const memory = (over: Partial<Memory> = {}): Memory => ({
    id: 'm_1',
    scope,
    title: '发布流程',
    summary: '先跑 CI',
    body: '细节',
    clock: { nA: 1 },
    n: 1,
    by: 'nA',
    updated_at: new Date('2026-12-23T21:14:00').toISOString(),
    version: '1.nA',
    ...over,
  });
  const views: MemoryScopeView[] = [
    {
      scope: 'user',
      count: 12,
      conflicts: 0,
      shareable: true,
      devices: [{ device_id: 'nA', state: 'self' }],
    },
    {
      scope,
      name: 'app',
      count: 1,
      conflicts: 0,
      shareable: true,
      devices: [
        { device_id: 'nA', state: 'self' },
        { device_id: 'nB', state: 'waiting' },
      ],
    },
  ];
  const prep =
    (list: Memory[], legacy: LegacyProject[] = []): NonNullable<Prep> =>
    (f) => {
      f.reply('GET', at('nA', '/memory-scopes'), views);
      f.reply('GET', at('nA', '/device-settings'), {});
      f.reply('GET', at('nA', '/legacy-memories'), legacy);
      f.reply('GET', at('nA', '/memory-plan'), { begun: true, projects: [] });
      f.reply('GET', listPath(scope), list);
      f.reply('GET', listPath(scope, true), []);
      f.reply('GET', at('nA', '/memories/m_1/versions'), []);
    };
  const open = (list: Memory[], more: NonNullable<Prep> = () => {}) =>
    openApp({
      devices: [mbp, { ...box, online: false }],
      url: '/settings/memory',
      prep: (f) => {
        prep(list)(f);
        more(f);
      },
    });

  it('lists the projects of a device and leaves picking devices to a computer', async () => {
    await open([memory()]);
    expect(screen.getByText(/box（上线后送达）/)).toBeOnTheScreen();
    expect(screen.getByText(/请在电脑上设置/)).toBeOnTheScreen();
    await button('app，1 条');
    expect(screen).toHavePathname('/settings/memory-in');
    expect(screen.getByText(/昨天 21:14 · mbp/)).toBeOnTheScreen();
  });

  it('shows where the memories of projects go, which is begun on a computer', async () => {
    await open([memory()], (f) =>
      f.reply('GET', at('nA', '/memory-plan'), {
        begun: false,
        projects: [
          {
            scope,
            name: 'app',
            devices: [
              { device_id: 'nA', count: 8 },
              { device_id: 'nB', count: 5 },
            ],
          },
        ],
      }),
    );
    await button('项目的记忆还没开始共用');
    expect(screen.getByText(/请在电脑上点“开始共用”/)).toBeOnTheScreen();
    expect(screen.getByText('现在 5 条')).toBeOnTheScreen();
    expect(screen.getByText(/合到一起最多 13 条/)).toBeOnTheScreen();
    expect(screen.getByText(/在一台电脑上点一次就行/)).toBeOnTheScreen();
    expect(screen.queryByText(/在这台点/)).toBeNull();
    // Large letters need more lines than usual.
    expect(screen.getByText('现在 5 条').props.numberOfLines).toBeUndefined();
  });

  it('says on which devices a project’s memories are, and why not on others', async () => {
    await open([memory(), memory({ id: 'm_2' })], (f) =>
      f.reply('GET', at('nA', '/memory-scopes'), [
        {
          scope,
          name: 'app',
          count: 2,
          conflicts: 0,
          same_titles: 2,
          shareable: true,
          auto: true,
          bosses: ['小北'],
          limited: true,
          devices: [{ device_id: 'nA', state: 'self' }],
          elsewhere: [{ device_id: 'nB', state: 'absent', why: 'unseen' }],
        },
      ]),
    );
    expect(
      screen.getByText('2 条标题一样 · mbp（只在这台）').props.numberOfLines,
    ).toBeUndefined();
    expect(screen.getByText(/在有这个项目的设备上自动共用/)).toBeOnTheScreen();
    await button('app，2 条');
    expect(screen.getByText('在哪几台上')).toBeOnTheScreen();
    expect(screen.getByText('有这个项目')).toBeOnTheScreen();
    expect(
      screen.getByText('离线，还不知道那台有没有这个项目').props.numberOfLines,
    ).toBeUndefined();
    expect(
      screen.getByText(/归「小北」管，只放在它能用的设备上/),
    ).toBeOnTheScreen();
    expect(screen.getAllByText(/^标题一样 · /)).toHaveLength(2);
  });

  it('changes a memory as of the version read', async () => {
    const f = await open([memory()], (f) =>
      f.reply('POST', at('nA', '/memories'), memory({ version: '2.nA' })),
    );
    await button('app，1 条');
    await button('发布流程');
    await button('编辑');
    await type('标题', ' ');
    await button('保存');
    expect(alert()).toHaveTextContent('请填写标题');
    await type('标题', '怎么发布');
    await button('保存');
    expect(f.sent(`POST ${at('nA', '/memories')}`)).toEqual([
      {
        id: 'm_1',
        version: '1.nA',
        scope,
        title: '怎么发布',
        summary: '先跑 CI',
        body: '细节',
      },
    ]);
  });

  it('asks before keeping what looks like a password', async () => {
    const f = await open([memory()], (f) =>
      f.reply(
        'POST',
        at('nA', '/memories'),
        new RiftError(422, '没有保存：里面有像密码的内容', {
          error: '没有保存：里面有像密码的内容',
        }),
      ),
    );
    await button('app，1 条');
    await button('添加记忆');
    await type('标题', '测试库');
    await button('保存');
    expect(screen.getByText('里面有像密码的内容')).toBeOnTheScreen();
    await button('不是凭证，仍要保存');
    expect(f.sent(`POST ${at('nA', '/memories')}`)).toEqual([
      { scope, title: '测试库', summary: '', body: '' },
      { scope, title: '测试库', summary: '', body: '', not_a_secret: true },
    ]);
  });

  it('has the user choose where two devices changed the same', async () => {
    const f = await open([memory({ conflict: true })], (f) => {
      f.reply('GET', at('nA', '/memories/m_1/versions'), [
        {
          saved_at: '',
          conflict: true,
          memory: memory({ body: '另外的细节', by: 'nB', version: '1.nB' }),
        },
      ]);
      f.reply('POST', at('nA', '/memories/m_1/restore'), memory());
    });
    await button('app，1 条');
    await button('发布流程');
    expect(screen.getByText('另外的细节')).toBeOnTheScreen();
    await button('改用这份');
    expect(f.sent(`POST ${at('nA', '/memories/m_1/restore')}`)).toEqual([
      { version: '1.nB' },
    ]);
  });

  it('imports what Claude Code remembered, but nothing that cannot be', async () => {
    const old: LegacyProject = {
      path: '/code/app',
      name: 'app',
      done: false,
      memories: [
        { file: 'a.md', title: '旧的一条', summary: '', scope: 'project' },
        {
          file: 'b.md',
          title: '测试库',
          summary: '',
          scope: 'project',
          problem: '里面有像密码的内容',
        },
      ],
    };
    const f = await open([], (f) => {
      f.reply('GET', at('nA', '/legacy-memories'), [old]);
      f.reply('POST', at('nA', '/legacy-memories'), {
        imported: 1,
        refused: [],
      });
    });
    await button('Claude Code 以前的记忆');
    expect(screen.getByText('里面有像密码的内容')).toBeOnTheScreen();
    await button('导入选中的 1 条');
    expect(f.sent(`POST ${at('nA', '/legacy-memories')}`)).toEqual([
      { path: '/code/app', files: ['a.md'] },
    ]);
  });
});

it('says of a folder’s memories that they wait on their computer', async () => {
  await openApp({
    devices: [mbp],
    url: '/settings/memory',
    prep: (f) => {
      f.reply('GET', at('nA', '/device-settings'), {});
      f.reply('GET', at('nA', '/legacy-memories'), []);
      f.reply('GET', at('nA', '/memory-scopes'), [
        {
          scope: 'dir:/code/app',
          name: 'app',
          count: 1,
          conflicts: 0,
          shareable: false,
          join_scope: 'repo:example.com/a/app#',
          devices: [{ device_id: 'nA', state: 'self' }],
        },
      ]);
    },
  });
  expect(screen.getByText(/还没放进项目/)).toBeOnTheScreen();
});
