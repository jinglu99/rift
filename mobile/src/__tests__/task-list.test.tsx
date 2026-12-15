import type { Device, Event, Task } from '@shared/types';
import { act, fireEvent, render, screen } from '@testing-library/react-native';

import { TaskList } from '@/components/task-list';
import { RiftError } from '@/rift/client';
import { RiftContext } from '@/rift/context';
import { fakeClient } from '@/test-utils/fake-client';

function dev(id: string, name: string, online: boolean): Device {
  return {
    online,
    local: false,
    info: {
      device_id: id,
      name,
      owner: 'u',
      platform: 'darwin/arm64',
      riftd_version: '0.1.1',
      protocol: 1,
      agents: [],
      workdirs: [],
      load: { cpu: 0, mem_used: 0, mem_total: 0, disk: 0, running_tasks: 0 },
    },
  };
}

function task(
  id: string,
  status: Task['status'],
  over: Partial<Task> = {},
): Task {
  const now = new Date().toISOString();
  return {
    id,
    title: `任务 ${id}`,
    agent: 'claude-code',
    workdir: '/w',
    permission_mode: 'ask',
    status,
    agent_session_id: '',
    model: '',
    created_at: now,
    updated_at: now,
    last_seq: 1,
    last_error: '',
    ...over,
  };
}

const ask: Event = {
  task_id: 't1',
  seq: 1,
  ts: '',
  type: 'permission_request',
  request_id: 'r1',
  tool: 'Bash',
  input: { command: 'go test ./...' },
};

beforeEach(() => jest.useFakeTimers());
afterEach(() => jest.useRealTimers());

async function show() {
  const devices = jest
    .fn<Promise<Device[]>, []>()
    .mockResolvedValue([dev('nA', 'mbp', true), dev('nB', 'box', false)]);
  const f = fakeClient(devices);
  await render(
    <RiftContext.Provider value={f.client}>
      <TaskList />
    </RiftContext.Provider>,
  );
  await screen.findByText(/台设备在线/);
  return { ...f, devices };
}

it('follows online devices only and groups their tasks', async () => {
  const f = await show();
  expect(f.client.events).toHaveBeenCalledTimes(1);
  expect(f.stream('nA')?.running).toBe(true);
  expect(f.stream('nB')).toBeUndefined();
  expect(screen.getByText(/还没有任务/)).toBeOnTheScreen();

  await act(async () => {
    f.emit('nA', { kind: 'task', task: task('t1', 'waiting') });
    f.emit('nA', { kind: 'event', event: ask });
    f.emit('nA', { kind: 'task', task: task('t2', 'running') });
    f.emit('nA', {
      kind: 'task',
      task: task('t3', 'error', { last_error: 'OAuth token 已过期' }),
    });
    f.emit('nA', { kind: 'task', task: task('t4', 'idle') });
  });
  expect(screen.getByText('1 台设备在线 · 1 个任务在等你')).toBeOnTheScreen();
  for (const h of ['等你处理 1', '运行中 1', '出错 1', '今天完成 1']) {
    expect(screen.getByText(h)).toBeOnTheScreen();
  }
  expect(screen.getByText('想执行命令')).toBeOnTheScreen();
  expect(screen.getByText('运行 go test ./...')).toBeOnTheScreen();
  expect(screen.getByText('OAuth token 已过期')).toBeOnTheScreen();
  expect(screen.getAllByText('mbp')).toHaveLength(4);
});

it('answers a permission request from the list', async () => {
  const f = await show();
  await act(async () => {
    f.emit('nA', { kind: 'task', task: task('t1', 'waiting') });
    f.emit('nA', { kind: 'event', event: ask });
  });
  await fireEvent.press(screen.getByText('拒绝'));
  expect(f.client.respond).toHaveBeenCalledWith('nA', 't1', 'r1', {
    decision: 'deny',
  });
});

it('shows why an answer was not accepted', async () => {
  const f = await show();
  f.client.respond.mockRejectedValueOnce(
    new RiftError(409, '这个请求已经在其他设备上处理过了'),
  );
  await act(async () => {
    f.emit('nA', { kind: 'task', task: task('t1', 'waiting') });
    f.emit('nA', { kind: 'event', event: ask });
  });
  await fireEvent.press(screen.getByText('批准'));
  expect(screen.getByRole('alert')).toHaveTextContent(
    '这个请求已经在其他设备上处理过了',
  );
});

it('keeps tasks of a device that went offline and stops its stream', async () => {
  const f = await show();
  await act(async () => {
    f.emit('nA', { kind: 'task', task: task('t2', 'running') });
  });
  f.devices.mockResolvedValue([dev('nA', 'mbp', false)]);
  await act(async () => {
    jest.advanceTimersByTime(5_000);
  });
  expect(f.stream('nA')?.running).toBe(false);
  expect(screen.getByText('任务 t2')).toBeOnTheScreen();
  expect(screen.getByText('设备离线')).toBeOnTheScreen();
});
