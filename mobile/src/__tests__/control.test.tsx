import type { Event, ProvidersView, Task } from '@shared/types';
import { act, fireEvent, screen } from 'expo-router/testing-library';

import { RiftError } from '@/rift/client';
import { dev, task } from '@/test-utils/fixtures';
import { openInW, wait } from '@/test-utils/open-app';

beforeEach(() => void jest.useFakeTimers());
afterEach(() => void jest.useRealTimers());

const mbp = dev('nA', 'mbp', true);
mbp.info.agents = [
  {
    kind: 'claude-code',
    installed: true,
    logged_in: true,
    models: [
      { id: 'opus', name: 'Opus' },
      { id: 'haiku', name: 'Haiku' },
    ],
  },
  { kind: 'agy', installed: true, logged_in: true, models: [{ id: 'pro' }] },
];
const provider = (id: string, name: string, model: string) => ({
  provider: {
    id,
    kind: 'api_anthropic' as const,
    name,
    base_url: 'https://gw.example.com',
    models: [{ id: model }],
    home_device_id: 'nA',
    key_revision: 0,
    revision: 1,
  },
  has_key: false,
  self: {
    device_id: 'nA',
    mode: 'direct' as const,
    explicit: false,
    ready: true,
  },
  devices: [],
});
const gateways: ProvidersView = {
  synced: true,
  providers: [provider('p1', '网关一', 'm1'), provider('p2', '网关二', 'm2')],
};

const open = async (over: Partial<Task> = {}, events: Event[] = []) => {
  const f = await openInW({
    devices: [mbp],
    url: '/task/nA/t1',
    prep: (f) => {
      f.client.providers.mockResolvedValue(gateways);
      f.history('nA', 't1', events);
      f.client.run.mockResolvedValue({});
    },
  });
  await act(async () =>
    f.emit('nA', {
      kind: 'task',
      task: task('t1', 'idle', { model: 'opus', ...over }),
    }),
  );
  return f;
};
const press = (name: string | RegExp) =>
  fireEvent.press(screen.getByLabelText(name));
const button = (name: string | RegExp) =>
  fireEvent.press(screen.getByRole('button', { name }));
const pick = (name: string | RegExp) =>
  fireEvent.press(screen.getByRole('radio', { name }));
const settings = async (which: string) => {
  if (which === '模型') return press(/^模型：/);
  await press('附件和设置');
  await button(which);
};
// What was asked of the device, but for reads.
const asked = (f: Awaited<ReturnType<typeof open>>) =>
  f.client.run.mock.calls
    .map(([r]) => r)
    .filter((r) => r.method !== 'GET')
    .map((r) => [
      r.method,
      r.path.replace('/v1/devices/nA/v1/tasks/t1', ''),
      r.body,
    ]);

it('changes model and effort of a task that has begun', async () => {
  const f = await open();
  await press('模型：Opus');
  expect(screen.getByRole('radio', { name: 'Opus' })).toBeChecked();
  await pick('Haiku');
  await pick('很高');
  expect(asked(f)).toEqual([
    ['PUT', '/model', { model: 'haiku' }],
    ['PUT', '/effort', { effort: 'xhigh' }],
  ]);
});

it('shows the model and effort under the message box, and what a task cannot be switched to', async () => {
  await open({ effort: 'high' });
  await press('模型：Opus · 高');
  expect(
    screen.getByRole('button', { name: 'mbp 上登录的账号' }),
  ).toBeOnTheScreen();
  expect(
    screen.getByRole('button', { name: '网关一，要新开任务' }),
  ).toBeOnTheScreen();
});

it('says why a model was not changed', async () => {
  const f = await open();
  await settings('模型');
  f.client.run.mockRejectedValueOnce(new RiftError(409, '这一轮还没结束'));
  await pick('Haiku');
  expect(screen.getByRole('alert')).toHaveTextContent('这一轮还没结束');
});

it('moves between model providers, and says what an old device lacks', async () => {
  const f = await open({ provider_id: 'p1', model: 'm1' });
  await settings('模型');
  await pick('m2');
  expect(asked(f)).toEqual([
    ['PUT', '/provider', { provider_id: 'p2', model: 'm2' }],
  ]);
  f.client.run.mockRejectedValueOnce(new RiftError(404, 'not found'));
  await pick('m2');
  expect(screen.getByRole('alert')).toHaveTextContent(/版本太旧，更新后才能/);
});

it('starts a new task with what this one cannot be switched to, and with what was written', async () => {
  const f = await open();
  await fireEvent.changeText(screen.getByLabelText('消息'), '接着做');
  await fireEvent.changeText(
    screen.getByLabelText('消息'),
    `接着做${'长'.repeat(2000)}`,
  );
  await screen.findByLabelText('查看复制的文本，2000 字');
  await settings('模型');
  await pick('m1');
  expect(asked(f)).toEqual([]);
  expect(
    screen.getByText('登录的账号和模型供应商之间切换，要新开任务'),
  ).toBeOnTheScreen();
  await button('用「Claude Code · m1 · 网关一」新开任务');
  expect(screen).toHavePathname('/new');
  expect(screen.getByLabelText('要做的事')).toHaveDisplayValue('接着做');
  expect(screen.getByLabelText('查看复制的文本，2000 字')).toBeOnTheScreen();
  expect(
    screen.getByLabelText('模型：Claude Code · m1 · 网关一'),
  ).toBeOnTheScreen();
  expect(screen.getByLabelText('设备：mbp')).toBeOnTheScreen();
  await press('取消');
  expect(screen.queryByLabelText(/^查看复制的文本/)).toBeNull();
  expect(screen.getByLabelText('消息')).toHaveDisplayValue('');
});

it('changes when the agent asks, and whether it plans', async () => {
  const f = await open();
  await settings('权限');
  await pick(/^完全放行/);
  await fireEvent.press(screen.getByRole('switch', { name: '先出计划' }));
  expect(asked(f)).toEqual([
    ['PUT', '/permission_mode', { permission_mode: 'all' }],
    ['POST', '/plan', { plan: true }],
  ]);
});

it('says that it plans, and ends that', async () => {
  const f = await open({ plan_mode: true });
  expect(
    screen.getByText('计划中：先写计划，你确认后再动手'),
  ).toBeOnTheScreen();
  await button('不用计划');
  expect(asked(f)).toEqual([['POST', '/plan', { plan: false }]]);
});

it('lets the user decline a plan that the agent wants to write', async () => {
  const f = await open({ status: 'waiting' }, [
    {
      task_id: 't1',
      seq: 1,
      ts: '',
      type: 'permission_request',
      request_id: 'r1',
      tool: 'EnterPlanMode',
      input: {},
    },
    { task_id: 't1', seq: 2, ts: '', type: 'status', status: 'waiting' },
  ]);
  await wait();
  expect(screen.getByText('想先写个计划')).toBeOnTheScreen();
  await button('不用，直接做');
  expect(f.client.respond).toHaveBeenCalledWith('nA', 't1', 'r1', {
    decision: 'deny',
    message: expect.stringMatching(/./),
  });
  await button('先写计划');
  expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r1', {
    decision: 'allow',
  });
});

it('runs a failed init script again', async () => {
  const f = await open({ status: 'error', last_error: '初始化脚本失败' }, [
    {
      task_id: 't1',
      seq: 1,
      ts: '',
      type: 'init_script_start',
      text: '修复重连',
    },
    {
      task_id: 't1',
      seq: 2,
      ts: '',
      type: 'init_script_done',
      is_error: true,
      text: '退出码 1',
    },
  ]);
  f.client.run.mockRejectedValueOnce(new RiftError(409, '脚本正在运行'));
  await button('重新运行初始化脚本');
  expect(screen.getByText('脚本正在运行')).toBeOnTheScreen();
  await button('重新运行初始化脚本');
  expect(asked(f)).toEqual([
    ['POST', '/init-script/retry', undefined],
    ['POST', '/init-script/retry', undefined],
  ]);
});

it('completes a slash command in a task', async () => {
  const f = await open();
  f.client.run.mockResolvedValue([
    { name: 'compact', description: '压缩对话', argument_hint: '' },
  ]);
  // The one asked for ahead gave nothing to use here, as another folder would.
  await act(async () =>
    f.emit('nA', {
      kind: 'task',
      task: task('t1', 'idle', { workdir: '/w2', last_seq: 2 }),
    }),
  );
  await fireEvent.changeText(screen.getByLabelText('消息'), '/com');
  await press('/compact，压缩对话');
  expect(screen.getByLabelText('消息')).toHaveDisplayValue('/compact ');
});
