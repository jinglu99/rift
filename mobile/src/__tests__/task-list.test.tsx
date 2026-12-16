import type { Device, Event } from '@shared/types';
import { act, fireEvent, render, screen } from '@testing-library/react-native';

import { TaskList } from '@/components/task-list';
import { RiftError } from '@/rift/client';
import { RiftContext } from '@/rift/context';
import { TasksProvider } from '@/rift/tasks';
import { fakeAppState } from '@/test-utils/app-state';
import { fakeClient } from '@/test-utils/fake-client';
import { dev, task } from '@/test-utils/fixtures';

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

async function show(prep?: (f: ReturnType<typeof fakeClient>) => void) {
  const devices = jest
    .fn<Promise<Device[]>, []>()
    .mockResolvedValue([dev('nA', 'mbp', true), dev('nB', 'box', false)]);
  const f = fakeClient(devices);
  prep?.(f);
  await render(
    <RiftContext.Provider value={f.client}>
      <TasksProvider>
        <TaskList />
      </TasksProvider>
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
  expect(screen.getByRole('button', { name: 'mbp' })).toBeOnTheScreen();
  expect(screen.getByRole('button', { name: 'w，/w' })).toBeOnTheScreen();
  expect(screen.getByText('想执行命令')).toBeOnTheScreen();
  expect(screen.getByText('运行 go test ./...')).toBeOnTheScreen();
  expect(screen.getByText('OAuth token 已过期')).toBeOnTheScreen();
  expect(screen.queryByText(/等你处理/)).toBeNull();
});

it('loads the history of tasks waiting for you, so their request shows', async () => {
  const f = await show((f) => f.history('nA', 't1', [ask]));
  await act(async () => {
    f.emit('nA', { kind: 'task', task: task('t1', 'waiting') });
    f.emit('nA', { kind: 'task', task: task('t2', 'running') });
  });
  expect(f.stream('nA')?.loads).toEqual(['t1']);
  expect(screen.getByText('运行 go test ./...')).toBeOnTheScreen();
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t2', 'waiting') }),
  );
  expect(f.stream('nA')?.loads).toEqual(['t1', 't2']);
});

it('groups by device and working directory, newest first', async () => {
  const f = await show();
  await act(async () => {
    f.emit('nA', {
      kind: 'task',
      task: task('t1', 'idle', {
        workdir: '/src/rift',
        updated_at: '2026-12-14T08:00:00Z',
      }),
    });
    f.emit('nA', {
      kind: 'task',
      task: task('t2', 'idle', {
        workdir: '/src/web',
        updated_at: '2026-12-14T09:00:00Z',
      }),
    });
  });
  const heads = screen
    .getAllByRole('button')
    .map((b) => b.props.accessibilityLabel)
    .filter(Boolean);
  expect(heads).toEqual(['mbp', 'web，/src/web', 'rift，/src/rift']);
});

it('folds a device or directory and still shows tasks waiting for you', async () => {
  const f = await show();
  await act(async () => {
    f.emit('nA', { kind: 'task', task: task('t1', 'waiting') });
    f.emit('nA', { kind: 'event', event: ask });
    f.emit('nA', { kind: 'task', task: task('t2', 'running') });
  });
  await fireEvent.press(screen.getByRole('button', { name: 'w，/w' }));
  expect(screen.queryByText('任务 t1')).toBeNull();
  expect(screen.getByText('等你处理 1')).toBeOnTheScreen();

  await fireEvent.press(screen.getByRole('button', { name: 'mbp' }));
  expect(screen.queryByRole('button', { name: 'w，/w' })).toBeNull();
  expect(screen.getByText('等你处理 1')).toBeOnTheScreen();

  await fireEvent.press(screen.getByRole('button', { name: 'mbp' }));
  await fireEvent.press(screen.getByRole('button', { name: 'w，/w' }));
  expect(screen.getByText('任务 t1')).toBeOnTheScreen();
  expect(screen.queryByText('等你处理 1')).toBeNull();
});

it('keeps folded groups folded after the app restarts', async () => {
  const f = await show();
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t2', 'running') }),
  );
  await fireEvent.press(screen.getByLabelText('mbp'));
  expect(screen.queryByText('任务 t2')).toBeNull();
  await screen.unmount();

  const g = await show();
  await act(async () =>
    g.emit('nA', { kind: 'task', task: task('t2', 'running') }),
  );
  expect(screen.getByLabelText('mbp')).not.toBeExpanded();
  expect(screen.queryByText('任务 t2')).toBeNull();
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

it('closes streams in the background and catches up when back, saying so meanwhile', async () => {
  const app = fakeAppState();
  const f = await show();
  await act(async () => f.connection('nA', 'up'));
  expect(screen.getByText('1 台设备在线')).toBeOnTheScreen();

  await app.set('background');
  expect(f.stream('nA')?.running).toBe(false);
  await app.set('active');
  expect(f.stream('nA')?.resumed).toBe(1);
  expect(f.client.events).toHaveBeenCalledTimes(1);

  await act(async () => f.connection('nA', 'connecting'));
  expect(screen.getByText('1 台设备在线 · 正在同步…')).toBeOnTheScreen();
  await act(async () => f.connection('nA', 'up'));
  expect(screen.getByText('1 台设备在线')).toBeOnTheScreen();
  app.restore();
});

it('catches up from the last seq when a device comes back online', async () => {
  const f = await show();
  f.devices.mockResolvedValue([dev('nA', 'mbp', false)]);
  await act(async () => jest.advanceTimersByTime(5_000));
  expect(screen.getByText('0 台设备在线')).toBeOnTheScreen();
  expect(f.stream('nA')?.running).toBe(false);

  f.devices.mockResolvedValue([dev('nA', 'mbp', true)]);
  await act(async () => jest.advanceTimersByTime(5_000));
  expect(f.stream('nA')?.running).toBe(true);
  expect(f.stream('nA')?.resumed).toBe(1);
  expect(f.client.events).toHaveBeenCalledTimes(1);
});

it('keeps devices online for a moment after returning while the network reconnects', async () => {
  const app = fakeAppState();
  const f = await show();
  await act(async () => f.connection('nA', 'up'));

  // The next refresh, 5 s after the first, lands 2 s after the app returns.
  await act(async () => jest.advanceTimersByTime(3_000));
  await app.set('background');
  f.devices.mockResolvedValue([dev('nA', 'mbp', false)]);
  await app.set('active');
  await act(async () => f.connection('nA', 'connecting'));
  await act(async () => jest.advanceTimersByTime(4_000));
  expect(f.devices).toHaveBeenCalledTimes(2);
  expect(screen.getByText('1 台设备在线 · 正在同步…')).toBeOnTheScreen();
  expect(f.stream('nA')?.running).toBe(true);

  await act(async () => jest.advanceTimersByTime(1_000));
  expect(screen.getByText('0 台设备在线')).toBeOnTheScreen();
  app.restore();
});

it('renames a task from its long-press menu', async () => {
  const f = await show();
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
  );
  await fireEvent(screen.getByText('任务 t1'), 'longPress');
  await fireEvent.press(screen.getByRole('button', { name: '重命名' }));
  const input = screen.getByLabelText('任务名称');
  expect(input).toHaveDisplayValue('任务 t1');

  await fireEvent.changeText(input, '   ');
  await fireEvent.press(screen.getByRole('button', { name: '保存' }));
  expect(screen.getByText('任务名称不能为空')).toBeOnTheScreen();
  await fireEvent.changeText(input, '长'.repeat(101));
  await fireEvent.press(screen.getByRole('button', { name: '保存' }));
  expect(screen.getByText('任务名称最长 100 个字')).toBeOnTheScreen();
  expect(f.client.setTitle).not.toHaveBeenCalled();

  await fireEvent.changeText(input, '  修登录  ');
  await fireEvent.press(screen.getByRole('button', { name: '保存' }));
  expect(f.client.setTitle).toHaveBeenCalledWith('nA', 't1', '修登录');
  expect(screen.queryByLabelText('任务名称')).toBeNull();
});

it('keeps the rename dialog open with the reason when renaming fails', async () => {
  const f = await show();
  f.client.setTitle.mockRejectedValueOnce(
    new RiftError(403, '你没有这个任务的权限'),
  );
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
  );
  await fireEvent(screen.getByText('任务 t1'), 'longPress');
  await fireEvent.press(screen.getByRole('button', { name: '重命名' }));
  await fireEvent.changeText(screen.getByLabelText('任务名称'), '修登录');
  await fireEvent.press(screen.getByRole('button', { name: '保存' }));
  expect(screen.getByText('你没有这个任务的权限')).toBeOnTheScreen();
  expect(screen.getByLabelText('任务名称')).toBeOnTheScreen();

  await fireEvent.press(screen.getByRole('button', { name: '取消' }));
  expect(screen.queryByLabelText('任务名称')).toBeNull();
});

it('names directory groups after their projects', async () => {
  const f = await show((g) =>
    g.client.projects.mockResolvedValue([
      {
        path: '/src/rift',
        name: 'Rift 仓库',
        default_name: false,
        init_script: '',
      },
    ]),
  );
  await act(async () => {
    f.emit('nA', {
      kind: 'task',
      task: task('t1', 'idle', { workdir: '/src/rift' }),
    });
    f.emit('nA', {
      kind: 'task',
      task: task('t2', 'idle', { workdir: '/src/web' }),
    });
  });
  expect(
    screen.getByRole('button', { name: 'Rift 仓库，/src/rift' }),
  ).toBeOnTheScreen();
  expect(
    screen.getByRole('button', { name: 'web，/src/web' }),
  ).toBeOnTheScreen();
  expect(f.client.projects).toHaveBeenCalledWith('nA');
  expect(f.client.projects).not.toHaveBeenCalledWith('nB');
});

describe('chats', () => {
  const chat = (id: string, status: Parameters<typeof task>[1], over = {}) =>
    task(id, status, {
      chat: true,
      workdir: `/u/Rift/对话/${id}`,
      ...over,
    });

  it('gathers chats in a top group with their device, out of the project groups', async () => {
    const f = await show();
    await act(async () => {
      f.emit('nA', { kind: 'task', task: task('t1', 'idle') });
      f.emit('nA', { kind: 'task', task: chat('c1', 'idle') });
    });
    const heads = screen
      .getAllByRole('button')
      .map((b) => b.props.accessibilityLabel)
      .filter(Boolean);
    expect(heads).toEqual(['对话', 'mbp', 'w，/w']);
    expect(screen.getByText('任务 c1')).toBeOnTheScreen();
    expect(screen.getAllByText('mbp')).toHaveLength(3);
  });

  it('archives a chat from its long-press menu only after confirming', async () => {
    const f = await show();
    await act(async () =>
      f.emit('nA', { kind: 'task', task: chat('c1', 'idle') }),
    );
    await fireEvent(screen.getByText('任务 c1'), 'longPress');
    await fireEvent.press(screen.getByRole('button', { name: '归档' }));
    expect(
      screen.getByText(
        '归档会删除这个对话的文件夹（/u/Rift/对话/c1），Agent 做出来的文件会一起删掉。归档后只能查看聊天记录，不能再发消息。',
      ),
    ).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('button', { name: '取消' }));
    expect(f.client.archive).not.toHaveBeenCalled();

    await fireEvent(screen.getByText('任务 c1'), 'longPress');
    await fireEvent.press(screen.getByRole('button', { name: '归档' }));
    await fireEvent.press(screen.getByRole('button', { name: '归档并删除' }));
    expect(f.client.archive).toHaveBeenCalledWith('nA', 'c1');
    expect(screen.queryByText(/归档会删除/)).toBeNull();
  });

  it('keeps the confirmation open with the reason when the device refuses', async () => {
    const f = await show((g) =>
      g.client.archive.mockRejectedValue(
        new RiftError(409, '任务正在运行，不能归档'),
      ),
    );
    await act(async () =>
      f.emit('nA', { kind: 'task', task: chat('c1', 'idle') }),
    );
    await fireEvent(screen.getByText('任务 c1'), 'longPress');
    await fireEvent.press(screen.getByRole('button', { name: '归档' }));
    await fireEvent.press(screen.getByRole('button', { name: '归档并删除' }));
    expect(screen.getByRole('alert')).toHaveTextContent(
      '任务正在运行，不能归档',
    );
  });

  it('offers no archive for a running chat, an archived chat or a project task', async () => {
    const f = await show();
    await act(async () => {
      f.emit('nA', { kind: 'task', task: chat('c1', 'running') });
      f.emit('nA', {
        kind: 'task',
        task: chat('c2', 'idle', { archived: true }),
      });
      f.emit('nA', { kind: 'task', task: task('t1', 'idle') });
    });
    await fireEvent(screen.getByText('任务 c1'), 'longPress');
    expect(screen.getByRole('button', { name: '归档' })).toBeDisabled();
    expect(screen.getByText('归档（正在运行，不能归档）')).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('button', { name: '取消' }));
    await fireEvent(screen.getByText('任务 c2'), 'longPress');
    expect(screen.queryByRole('button', { name: '归档' })).toBeNull();
    await fireEvent.press(screen.getByRole('button', { name: '取消' }));
    await fireEvent(screen.getByText('任务 t1'), 'longPress');
    expect(screen.queryByRole('button', { name: '归档' })).toBeNull();
  });
});
