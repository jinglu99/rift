import type { Device, Event } from '@shared/types';
import { router } from 'expo-router';
import { act, fireEvent, screen, within } from 'expo-router/testing-library';

import { ScrollView, StyleSheet } from 'react-native';

import { tail } from '@/components/feed-row';
import { RiftError } from '@/rift/client';
import { dev, task } from '@/test-utils/fixtures';
import { openInW } from '@/test-utils/open-app';

let seq = 0;
const ev = (over: Partial<Event>): Event => ({
  task_id: 't1',
  seq: ++seq,
  ts: '',
  type: 'status',
  ...over,
});

beforeEach(() => {
  seq = 0;
});

const open = (
  devices: Device[] = [dev('nA', 'mbp', true)],
  url = '/',
  prep?: NonNullable<Parameters<typeof openInW>[0]>['prep'],
) => openInW({ devices, url, prep });

it('opens a task from the list and goes back', async () => {
  const f = await open();
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
  );
  await fireEvent.press(screen.getByText('任务 t1'));
  expect(screen).toHavePathname('/task/nA/t1');
  expect(screen.getByText('任务 t1')).toBeOnTheScreen();
  expect(screen.getByText('w，在 mbp 上，Claude Code')).toBeOnTheScreen();
  await fireEvent.press(screen.getByLabelText('返回'));
  expect(screen).toHavePathname('/');
});

it('loads the conversation of a task when it is opened', async () => {
  const f = await open(undefined, '/task/nA/t1', (f) =>
    f.history('nA', 't1', [
      ev({ type: 'user_message', text: '修一下重连' }),
      ev({ type: 'assistant_text', text: '改好了。' }),
    ]),
  );
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'idle', { last_seq: 2 }) }),
  );
  expect(f.stream('nA')?.loads).toEqual(['t1']);
  expect(screen.getByText('修一下重连')).toBeOnTheScreen();
  expect(screen.getByText('改好了。')).toBeOnTheScreen();
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'idle', { last_seq: 3 }) }),
  );
  expect(f.stream('nA')?.loads).toEqual(['t1']);
});

it('says why the conversation did not load and loads it again on retry', async () => {
  const f = await open(undefined, '/task/nA/t1', (f) =>
    f.history('nA', 't1', new RiftError(502, '设备暂时连不上')),
  );
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
  );
  expect(
    screen.getByText('没能加载对话记录：设备暂时连不上'),
  ).toBeOnTheScreen();
  expect(screen.queryByText('还没有内容。')).toBeNull();
  f.history('nA', 't1', [ev({ type: 'user_message', text: '在吗' })]);
  await fireEvent.press(screen.getByRole('button', { name: '重试' }));
  expect(screen.getByText('在吗')).toBeOnTheScreen();
  expect(screen.queryByText(/没能加载对话记录/)).toBeNull();
  expect(f.stream('nA')?.loads).toEqual(['t1', 't1']);
});

it('loads the conversation by itself once the device answers again', async () => {
  const f = await open(undefined, '/task/nA/t1', (f) =>
    f.history('nA', 't1', new RiftError(502, '设备暂时连不上')),
  );
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
  );
  expect(screen.getByText(/没能加载对话记录/)).toBeOnTheScreen();
  f.history('nA', 't1', [ev({ type: 'user_message', text: '在吗' })]);
  await act(async () => f.connection('nA', 'up'));
  expect(screen.getByText('在吗')).toBeOnTheScreen();
  expect(screen.queryByText(/没能加载对话记录/)).toBeNull();
});

it('loads the conversation when a sub-agent is opened directly', async () => {
  const f = await open(undefined, '/task/nA/t1?agent=1', (f) =>
    f.history('nA', 't1', [
      ev({
        type: 'tool_call',
        tool: 'Agent',
        tool_use_id: 'a1',
        input: { description: '查日志', prompt: '找出超时的原因' },
      }),
    ]),
  );
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'running') }),
  );
  expect(f.stream('nA')?.loads).toEqual(['t1']);
  expect(screen.getByLabelText('指令')).toHaveTextContent('找出超时的原因');
});

it('streams the reply and replaces it with the final text', async () => {
  const f = await open(undefined, '/task/nA/t1');
  await act(async () => {
    f.emit('nA', { kind: 'task', task: task('t1', 'running') });
    f.emit('nA', {
      kind: 'event',
      event: ev({ type: 'user_message', text: '修一下重连' }),
    });
    f.emit('nA', {
      kind: 'event',
      event: ev({ type: 'text_delta', text: '我先' }),
    });
    f.emit('nA', {
      kind: 'event',
      event: ev({ type: 'text_delta', text: '看看' }),
    });
  });
  expect(screen.getByText('修一下重连')).toBeOnTheScreen();
  expect(screen.getByText('我先看看 ▍')).toBeOnTheScreen();
  await act(async () => {
    f.emit('nA', {
      kind: 'event',
      event: ev({ type: 'assistant_text', text: '我先看看代码。' }),
    });
  });
  expect(screen.getByText('我先看看代码。')).toBeOnTheScreen();
  expect(screen.queryByText(/▍/)).toBeNull();
});

it('folds tool calls and shows an edit as a diff', async () => {
  const f = await open(undefined, '/task/nA/t1');
  await act(async () => {
    f.emit('nA', { kind: 'task', task: task('t1', 'running') });
    f.emit('nA', {
      kind: 'event',
      event: ev({
        type: 'tool_call',
        tool: 'Edit',
        tool_use_id: 'u1',
        input: {
          file_path: '/w/replay.go',
          old_string: 'since(last)',
          new_string: 'since(last+1)',
        },
      }),
    });
    f.emit('nA', {
      kind: 'event',
      event: ev({
        type: 'tool_call',
        tool: 'Bash',
        tool_use_id: 'u2',
        input: { command: 'go test' },
      }),
    });
    f.emit('nA', {
      kind: 'event',
      event: ev({
        type: 'tool_result',
        tool_use_id: 'u2',
        text: 'FAIL TestReplay',
        is_error: true,
      }),
    });
  });
  expect(screen.queryByText('编辑 replay.go')).toBeNull();
  await fireEvent.press(screen.getByText('运行了 1 条命令，编辑 1 处'));
  expect(screen.getByText('编辑 replay.go')).toBeOnTheScreen();
  expect(screen.queryByText('− since(last)')).toBeNull();
  await fireEvent.press(screen.getByText('编辑 replay.go'));
  expect(screen.getByText('− since(last)')).toBeOnTheScreen();
  expect(screen.getByText('+ since(last+1)')).toBeOnTheScreen();

  expect(screen.queryByText('FAIL TestReplay')).toBeNull();
  await fireEvent.press(screen.getByText('运行 go test'));
  expect(screen.getByText('FAIL TestReplay')).toBeOnTheScreen();
  await fireEvent.press(screen.getByText('运行 go test'));
  expect(screen.queryByText('FAIL TestReplay')).toBeNull();
});

it('shows the model retry progress until output arrives', async () => {
  const f = await open(undefined, '/task/nA/t1');
  await act(async () => {
    f.emit('nA', { kind: 'task', task: task('t1', 'running') });
    f.emit('nA', {
      kind: 'event',
      event: ev({ type: 'user_message', text: '你好' }),
    });
    f.emit('nA', {
      kind: 'event',
      event: ev({
        type: 'api_retry',
        retry_attempt: 3,
        retry_max: 10,
        retry_delay_ms: 2000,
        http_status: 503,
      }),
    });
  });
  expect(
    screen.getByText(
      '模型服务暂时出错（模型服务出错，503），正在第 3/10 次重试…',
    ),
  ).toBeOnTheScreen();
  await act(async () => {
    f.emit('nA', {
      kind: 'event',
      event: ev({ type: 'text_delta', text: '好了' }),
    });
  });
  expect(screen.queryByText(/正在第 3\/10 次重试/)).toBeNull();
});

it('marks a denied tool call and a task error', async () => {
  const f = await open(undefined, '/task/nA/t1');
  await act(async () => {
    f.emit('nA', {
      kind: 'task',
      task: task('t1', 'error', { last_error: 'Claude Code 没有登录' }),
    });
    f.emit('nA', {
      kind: 'event',
      event: ev({
        type: 'tool_call',
        tool: 'Bash',
        tool_use_id: 'u1',
        input: { command: 'rm -rf x' },
      }),
    });
    f.emit('nA', {
      kind: 'event',
      event: ev({
        type: 'permission_request',
        request_id: 'r1',
        tool_use_id: 'u1',
        tool: 'Bash',
      }),
    });
    f.emit('nA', {
      kind: 'event',
      event: ev({
        type: 'permission_resolved',
        request_id: 'r1',
        decision: 'deny',
        reason: 'user',
      }),
    });
  });
  expect(screen.getByText('你拒绝了')).toBeOnTheScreen();
  expect(screen.getByRole('alert')).toHaveTextContent('Claude Code 没有登录');
});

it('says when the device is offline or gone', async () => {
  const f = await open([dev('nA', 'mbp', false)], '/task/nA/t1');
  expect(
    await screen.findByText('mbp 离线了，等它重新上线后才能看到这个任务。'),
  ).toBeOnTheScreen();
  expect(f.client.events).not.toHaveBeenCalled();

  await open([], '/task/nB/t9');
  expect(await screen.findByText(/找不到这个任务/)).toBeOnTheScreen();

  // Nothing is known to be gone before the devices are.
  await open(undefined, '/task/nB/t9', (f) =>
    f.client.devices.mockReturnValue(new Promise(() => {})),
  );
  expect(screen.getByText('正在读取任务…')).toBeOnTheScreen();
});

it('shows no sign of work on a device that is offline', async () => {
  const f = await open(undefined, '/task/nA/t1', (f) =>
    f.history('nA', 't1', [ev({ type: 'user_message', text: '修一下重连' })]),
  );
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'running') }),
  );
  expect(screen.getByText('思考中')).toBeOnTheScreen();
  f.client.devices.mockResolvedValue([dev('nA', 'mbp', false)]);
  await act(async () => jest.advanceTimersByTime(5_000));
  expect(screen.queryByText('思考中')).toBeNull();
  expect(
    screen.getByText('设备离线，显示的是离线前收到的内容'),
  ).toBeOnTheScreen();
});

it('says that a task was deleted while its sub-agent is open', async () => {
  const f = await open(undefined, '/task/nA/t1?agent=1');
  expect(screen.getByText('正在读取任务…')).toBeOnTheScreen();
  await act(async () => f.emit('nA', { kind: 'removed', task_id: 't1' }));
  expect(screen.getByText('这个任务已经删除。')).toBeOnTheScreen();
});

it('says it is catching up only while its own device reconnects', async () => {
  const f = await open(
    [dev('nA', 'mbp', true), dev('nB', 'box', true)],
    '/task/nA/t1',
  );
  await act(async () => {
    f.emit('nA', { kind: 'task', task: task('t1', 'idle') });
    f.connection('nA', 'up');
    f.connection('nB', 'down');
  });
  expect(screen.queryByText('正在同步…')).toBeNull();
  await act(async () => f.connection('nA', 'connecting'));
  expect(screen.getByText('正在同步…')).toBeOnTheScreen();
  await act(async () => f.connection('nA', 'up'));
  expect(screen.queryByText('正在同步…')).toBeNull();
});

it('keeps the tail of long tool output', () => {
  const long = Array.from({ length: 50 }, (_, i) => `line ${i + 1}`).join('\n');
  const t = tail(long);
  expect(t.cut).toBe(10);
  expect(t.text.startsWith('line 11\n')).toBe(true);
  expect(t.text.endsWith('line 50')).toBe(true);
  expect(tail('short')).toEqual({ text: 'short', cut: 0 });
});

describe('conversation', () => {
  it('sends a message and clears the input', async () => {
    const f = await open(undefined, '/task/nA/t1');
    await act(async () =>
      f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
    );
    expect(screen.getByPlaceholderText('继续说')).toBeOnTheScreen();
    expect(screen.queryByLabelText('中断')).toBeNull();
    expect(screen.queryByLabelText('发送')).toBeNull();
    await fireEvent.changeText(
      screen.getByLabelText('消息'),
      '  再跑一遍测试 ',
    );
    await fireEvent.press(screen.getByLabelText('发送'));
    expect(f.client.send).toHaveBeenCalledWith('nA', 't1', {
      text: '再跑一遍测试',
      client_msg_id: expect.any(String),
    });
    expect(screen.getByLabelText('消息')).toHaveDisplayValue('');
  });

  it('sends once when the reader comes back before it has gone', async () => {
    const f = await open(undefined, '/task/nA/t1');
    await act(async () =>
      f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
    );
    f.client.send.mockReturnValueOnce(new Promise(() => {}));
    await fireEvent.changeText(screen.getByLabelText('消息'), '只发一次');
    await fireEvent.press(screen.getByLabelText('发送'));
    await act(async () => router.replace('/'));
    await act(async () => router.replace('/task/nA/t1'));
    expect(screen.getByLabelText('消息')).toHaveDisplayValue('只发一次');
    const again = screen.queryByLabelText('发送');
    if (again) await fireEvent.press(again);
    expect(f.client.send).toHaveBeenCalledTimes(1);
  });

  it('keeps the text and says why when sending fails', async () => {
    const f = await open(undefined, '/task/nA/t1');
    f.client.send.mockRejectedValueOnce(new RiftError(502, '连不上 mbp'));
    await act(async () =>
      f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
    );
    await fireEvent.changeText(screen.getByLabelText('消息'), '继续');
    await fireEvent.press(screen.getByLabelText('发送'));
    expect(screen.getByRole('alert')).toHaveTextContent('连不上 mbp');
    expect(screen.getByLabelText('消息')).toHaveDisplayValue('继续');
  });

  it('interjects and interrupts while the agent is running', async () => {
    const f = await open(undefined, '/task/nA/t1');
    await act(async () =>
      f.emit('nA', { kind: 'task', task: task('t1', 'running') }),
    );
    expect(screen.getByPlaceholderText('插话或排队')).toBeOnTheScreen();
    await fireEvent.press(screen.getByLabelText('中断'));
    expect(f.client.interrupt).toHaveBeenCalledWith('nA', 't1');
  });

  it('locks the input when the device goes offline', async () => {
    jest.useFakeTimers();
    try {
      const g = await open(undefined, '/task/nA/t2');
      await act(async () =>
        g.emit('nA', { kind: 'task', task: task('t2', 'running') }),
      );
      g.client.devices.mockResolvedValue([dev('nA', 'mbp', false)]);
      await act(async () => {
        jest.advanceTimersByTime(5_000);
      });
      expect(screen.getByPlaceholderText('设备离线')).toBeOnTheScreen();
      expect(screen.getByLabelText('中断')).toBeDisabled();
    } finally {
      jest.useRealTimers();
    }
  });
});

describe('approval card', () => {
  async function waiting(
    input: Record<string, unknown>,
    over: Partial<Event> = {},
    devices?: Device[],
  ) {
    const f = await open(devices, '/task/nA/t1');
    await act(async () => {
      f.emit('nA', {
        kind: 'task',
        task: task('t1', 'waiting', { workdir: '/w/rift' }),
      });
      f.emit('nA', {
        kind: 'event',
        event: ev({
          type: 'permission_request',
          request_id: 'r1',
          tool: 'Bash',
          input,
          ...over,
        }),
      });
      f.emit('nA', {
        kind: 'event',
        event: ev({ status: 'waiting' }),
      });
    });
    return f;
  }

  it('shows what the agent wants to run and where, instead of the message box', async () => {
    const f = await waiting(
      { command: 'go test ./...' },
      { suggested_prefix: 'go test' },
    );
    expect(screen.getByText('想执行命令')).toBeOnTheScreen();
    expect(screen.getByText('任务暂停中')).toBeOnTheScreen();
    expect(screen.getByText('go test ./...')).toBeOnTheScreen();
    expect(screen.getByText('rift，在 mbp 上，Claude Code')).toBeOnTheScreen();
    expect(screen.queryByLabelText('消息')).toBeNull();

    await fireEvent.press(screen.getByText('批准'));
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r1', {
      decision: 'allow',
    });
    await fireEvent.press(screen.getByText('本任务总是允许 go test'));
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r1', {
      decision: 'allow',
      always_prefix: 'go test',
    });
  });

  it('offers to keep reading a folder outside the projects', async () => {
    const f = await waiting(
      { file_path: '/Users/me/.hotspot_doc/repos/a.md' },
      { tool: 'Read', suggested_read_dir: '/Users/me/.hotspot_doc' },
    );
    expect(screen.getByText('想读取项目以外的文件')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('以后都允许读 .hotspot_doc'));
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r1', {
      decision: 'allow',
      always_read_dir: '/Users/me/.hotspot_doc',
    });
  });

  it('lets the agent operate Rift once or for the rest of the task', async () => {
    const f = await waiting(
      { what: '修改任务', method: 'PUT', path: '/v1/tasks/t2/title' },
      { tool: 'rift_api' },
    );
    expect(screen.getByText('想直接操作 Rift')).toBeOnTheScreen();
    expect(
      screen.getByText('修改任务\nPUT /v1/tasks/t2/title'),
    ).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('批准'));
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r1', {
      decision: 'allow',
    });
    await fireEvent.press(screen.getByText('这个任务以后都允许'));
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r1', {
      decision: 'allow',
      always_rift_api: true,
    });
  });

  it('shows where a new project goes before it is made', async () => {
    const f = await waiting(
      { name: '读书笔记', folder: 'reading-notes' },
      {
        tool: 'mcp__rift__create_project',
        new_project: {
          name: '读书笔记',
          path: '/Users/me/Rift/projects/reading-notes',
          place: '~/Rift/projects/reading-notes',
          device: '书房电脑',
          boss: '小北',
        },
      },
    );
    expect(screen.getByText('要新建这个项目吗？')).toBeOnTheScreen();
    for (const s of ['读书笔记', '书房电脑', '小北', '不传'])
      expect(screen.getByText(s)).toBeOnTheScreen();
    expect(screen.getByText('~/Rift/projects/reading-notes')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('建好它'));
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r1', {
      decision: 'allow',
    });
  });

  it('denies with or without a reason', async () => {
    const f = await waiting({ command: 'rm -rf build' });
    expect(screen.queryByText(/总是允许|以后都允许读/)).toBeNull();
    await fireEvent.press(screen.getByText('拒绝'));
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r1', {
      decision: 'deny',
    });
    await fireEvent.press(screen.getByText('拒绝并说明'));
    expect(screen.getByRole('button', { name: '拒绝并告诉它' })).toBeDisabled();
    await fireEvent.changeText(
      screen.getByLabelText('拒绝理由'),
      ' 别删构建目录 ',
    );
    await fireEvent.press(screen.getByText('拒绝并告诉它'));
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r1', {
      decision: 'deny',
      message: '别删构建目录',
    });
  });

  it('names the variables a command uses and saves', async () => {
    await waiting(
      { command: 'rift-env TOKEN AWAY -- sh x | rift-env --set NEW' },
      {
        env_vars: [
          { name: 'TOKEN', note: '查数用', has_value: true },
          { name: 'AWAY', note: '部署', has_value: false },
        ],
        env_saves: [
          { name: 'NEW', has_value: false },
          { name: 'OLD', note: '旧的', has_value: true, sends_to: ['Astra'] },
        ],
      },
    );
    expect(
      screen.getByText('会用到这些环境变量，批准后本任务内不再单独询问'),
    ).toBeOnTheScreen();
    expect(screen.getByText('查数用')).toBeOnTheScreen();
    expect(screen.getAllByText('这台设备没有值')).toHaveLength(1);
    expect(
      screen.getByText('会把结果保存成环境变量，值不会进入对话'),
    ).toBeOnTheScreen();
    expect(screen.getByText('新变量，只保存在这台设备')).toBeOnTheScreen();
    expect(screen.getAllByText('会替换现有的值，并送到 Astra')).toHaveLength(1);
  });

  it('says nothing of variables for other commands', async () => {
    await waiting({ command: 'go test' });
    expect(screen.queryByText(/环境变量/)).toBeNull();
  });

  it('sends the user to a computer to type in a variable', async () => {
    const f = await waiting(
      { name: 'BLOG_KEY', note: '部署博客' },
      {
        tool: 'mcp__rift__request_env',
        env_vars: [{ name: 'BLOG_KEY', note: '部署博客', has_value: false }],
      },
    );
    expect(screen.getByText('Agent 需要一个环境变量')).toBeOnTheScreen();
    expect(screen.getByText('BLOG_KEY')).toBeOnTheScreen();
    expect(screen.getByText('部署博客')).toBeOnTheScreen();
    expect(screen.getByText(/值只能在电脑上填写/)).toBeOnTheScreen();
    expect(screen.queryByText('批准')).toBeNull();
    await fireEvent.press(screen.getByText('拒绝'));
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r1', {
      decision: 'deny',
    });
  });

  it('shows the edit it asks to make', async () => {
    await waiting(
      { file_path: '/w/rift/replay.go', old_string: 'a', new_string: 'b' },
      { tool: 'Edit' },
    );
    expect(screen.getByText('想修改文件')).toBeOnTheScreen();
    expect(screen.getByText('replay.go')).toBeOnTheScreen();
    expect(screen.getByText('− a')).toBeOnTheScreen();
    expect(screen.getByText('+ b')).toBeOnTheScreen();
  });

  it('tells how a request settled elsewhere was decided, after the card closes', async () => {
    const f = await waiting({ command: 'go test' });
    f.client.respond.mockRejectedValueOnce(
      new RiftError(409, '这个审批已经处理过了', {
        decision: 'deny',
        reason: 'user',
        error: '这个审批已经处理过了',
      }),
    );
    await fireEvent.press(screen.getByText('批准'));
    await act(async () => {
      f.emit('nA', {
        kind: 'event',
        event: ev({
          type: 'permission_resolved',
          request_id: 'r1',
          decision: 'deny',
          reason: 'user',
        }),
      });
      f.emit('nA', {
        kind: 'task',
        task: task('t1', 'running', { last_seq: 9 }),
      });
    });
    expect(screen.queryByText('批准')).toBeNull();
    expect(screen.getByRole('alert')).toHaveTextContent(
      '这个请求已经在别处拒绝了',
    );
    expect(screen.getByLabelText('消息')).toBeOnTheScreen();
  });

  it('cannot be answered while the device is offline', async () => {
    jest.useFakeTimers();
    try {
      const f = await waiting({ command: 'go test' });
      f.client.devices.mockResolvedValue([dev('nA', 'mbp', false)]);
      await act(async () => {
        jest.advanceTimersByTime(5_000);
      });
      expect(
        screen.getByText('设备离线，重新上线后才能处理'),
      ).toBeOnTheScreen();
      expect(screen.getByRole('button', { name: '批准' })).toBeDisabled();
      await fireEvent.press(screen.getByText('批准'));
      expect(f.client.respond).not.toHaveBeenCalled();
    } finally {
      jest.useRealTimers();
    }
  });
});

describe('folded conversation', () => {
  async function running(events: Partial<Event>[]) {
    const f = await open(undefined, '/task/nA/t1');
    await act(async () => {
      f.emit('nA', { kind: 'task', task: task('t1', 'running') });
      for (const e of events) f.emit('nA', { kind: 'event', event: ev(e) });
    });
    return f;
  }

  it('says it is thinking, and folds the thinking it streams until opened', async () => {
    const f = await running([{ type: 'user_message', text: '查一下' }]);
    expect(screen.getByLabelText('Agent 正在思考')).toBeOnTheScreen();
    await act(async () => {
      f.emit('nA', {
        kind: 'event',
        event: ev({ type: 'thinking_delta', text: '先看 Since\n再看' }),
      });
    });
    expect(screen.queryByLabelText('Agent 正在思考')).toBeNull();
    expect(screen.getByText('思考中')).toBeOnTheScreen();
    expect(screen.queryByText(/再看/)).toBeNull();
    await fireEvent.press(screen.getByText('思考中'));
    expect(screen.getByText(/再看/)).toBeOnTheScreen();
    await act(async () => {
      f.emit('nA', {
        kind: 'event',
        event: ev({ type: 'thinking', text: '先看 Since 的条件' }),
      });
      f.emit('nA', {
        kind: 'event',
        event: ev({ type: 'assistant_text', text: '改好了' }),
      });
      f.emit('nA', { kind: 'event', event: ev({ type: 'turn_done' }) });
      f.emit('nA', { kind: 'task', task: task('t1', 'idle') });
    });
    expect(screen.getByText('思考过程')).toBeOnTheScreen();
    expect(screen.getByText('先看 Since 的条件')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('思考过程'));
    expect(screen.queryByText('先看 Since 的条件')).toBeNull();
    expect(screen.queryByLabelText('Agent 正在思考')).toBeNull();
  });

  it('keeps a long thought a few lines high, with all of it in a panel only', async () => {
    const text = Array.from({ length: 300 }, (_, i) => `第 ${i + 1} 行想法`);
    const f = await running([
      { type: 'user_message', text: '查一下' },
      { type: 'thinking_delta', text: text.join('\n') },
    ]);
    await fireEvent.press(screen.getByText('思考中'));
    const box = () => screen.getByTestId('thought');
    const high = (height: number) =>
      fireEvent(box(), 'contentSizeChange', 300, height);
    await high(54);
    expect(screen.queryByText('看全文')).toBeNull();
    await high(5400);
    const most = StyleSheet.flatten(box().props.style).maxHeight;
    expect(most).toBe(90);
    expect(box()).toHaveTextContent(/第 300 行想法$/);
    await act(async () => {
      f.emit('nA', {
        kind: 'event',
        event: ev({ type: 'thinking', text: text.join('\n') }),
      });
      f.emit('nA', {
        kind: 'event',
        event: ev({ type: 'assistant_text', text: '改好了' }),
      });
    });
    // Over, it is no higher, and still at the end it was read at.
    expect(StyleSheet.flatten(box().props.style).maxHeight).toBe(most);
    expect(box()).toHaveTextContent(/第 300 行想法$/);

    await fireEvent.press(screen.getByText('看全文'));
    expect(screen).toHavePathnameWithParams('/task/nA/t1?think=2');
    const whole = within(screen.getByTestId('thought-panel'));
    expect(whole.getByText(/^第 1 行想法/)).toBeOnTheScreen();
    expect(whole.getByText(/第 300 行想法$/)).toBeOnTheScreen();
    await fireEvent.press(screen.getAllByLabelText('返回').at(-1)!);
    expect(screen).toHavePathnameWithParams('/task/nA/t1');
    expect(screen.queryByTestId('thought-panel')).toBeNull();
  });

  it('keeps the newest three steps in sight while it works, and those opened, until the turn ends', async () => {
    const cmd = (n: number): Partial<Event>[] => [
      {
        type: 'tool_call',
        tool: 'Bash',
        tool_use_id: `u${n}`,
        input: { command: `cmd${n}` },
      },
      { type: 'tool_result', tool_use_id: `u${n}`, text: `out${n}` },
    ];
    const f = await running([
      { type: 'user_message', text: '查一下' },
      ...cmd(1),
    ]);
    const send = (events: Partial<Event>[]) =>
      act(async () => {
        for (const e of events) f.emit('nA', { kind: 'event', event: ev(e) });
      });
    // The line that sums them up is there from the first step on.
    expect(screen.getByText('运行了 1 条命令')).toBeOnTheScreen();
    expect(screen.getByText('运行 cmd1')).toBeOnTheScreen();
    expect(screen.queryByText(/展开前/)).toBeNull();

    await send([2, 3, 4, 5, 6, 7].flatMap(cmd));
    expect(screen.getByText('运行了 7 条命令')).toBeOnTheScreen();
    // The third is what it is at.
    expect(screen.getByLabelText('Agent 正在思考')).toBeOnTheScreen();
    expect(screen.getByText('展开前 5 步')).toBeOnTheScreen();
    expect(screen.queryByText('运行 cmd5')).toBeNull();
    expect(screen.getByText('运行 cmd6')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('运行了 7 条命令'));
    expect(screen.getByText('运行 cmd5')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('收起前 5 步'));
    expect(screen.queryByText('运行 cmd5')).toBeNull();

    await fireEvent.press(screen.getByText('运行 cmd6'));
    await send(cmd(8));
    expect(screen.getByText('out6')).toBeOnTheScreen();
    expect(screen.queryByText('运行 cmd5')).toBeNull();

    await send([{ type: 'turn_done' }]);
    expect(screen.getByText('运行了 8 条命令')).toBeOnTheScreen();
    expect(screen.queryByText(/^运行 cmd/)).toBeNull();
    expect(screen.queryByText('out6')).toBeNull();
  });

  it('folds thinking between steps into their one line', async () => {
    await running([
      { type: 'thinking', text: '先看目录' },
      {
        type: 'tool_call',
        tool: 'Bash',
        tool_use_id: 'u1',
        input: { command: 'ls' },
      },
      { type: 'tool_result', tool_use_id: 'u1', text: 'a.go' },
      { type: 'thinking', text: '够了' },
      { type: 'assistant_text', text: '看完了' },
    ]);
    expect(screen.queryByText('思考过程')).toBeNull();
    expect(screen.getByText('思考 2 次')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('运行 ls'));
    expect(screen.getAllByText('运行 ls')).toHaveLength(2);
    expect(screen.getAllByText('思考过程')).toHaveLength(2);
    await fireEvent.press(screen.getAllByText('思考过程')[0]);
    expect(screen.getByText('先看目录')).toBeOnTheScreen();
  });

  it('renders replies as Markdown', async () => {
    await running([{ type: 'assistant_text', text: '## 结论\n\n- **一**' }]);
    expect(screen.getByRole('header', { name: '结论' })).toBeOnTheScreen();
    expect(screen.getByText('一')).toBeOnTheScreen();
  });

  it('shows each step state and stops or backgrounds a running command', async () => {
    const f = await running([
      {
        type: 'tool_call',
        tool: 'Bash',
        tool_use_id: 'u1',
        input: { command: 'npm test' },
      },
    ]);
    expect(screen.queryByText('转到后台')).toBeNull();
    await fireEvent.press(screen.getByText('运行 npm test'));
    await fireEvent.press(screen.getByText('转到后台'));
    expect(f.client.stepAction).toHaveBeenLastCalledWith(
      'nA',
      't1',
      'u1',
      'background',
    );
    await act(async () =>
      f.emit('nA', {
        kind: 'event',
        event: ev({
          type: 'task_started',
          tool_use_id: 'u1',
          agent_task_id: 'k1',
          background: true,
        }),
      }),
    );
    expect(screen.getByText('后台运行中')).toBeOnTheScreen();
    expect(screen.queryByText('转到后台')).toBeNull();
    f.client.stepAction.mockRejectedValueOnce(
      new RiftError(409, '这一步已经结束了'),
    );
    // Also over the message box, where what runs in the background stays in sight.
    await fireEvent.press(screen.getAllByText('终止')[0]);
    expect(f.client.stepAction).toHaveBeenLastCalledWith(
      'nA',
      't1',
      'u1',
      'stop',
    );
    expect(screen.getByRole('alert')).toHaveTextContent(
      '没能终止：这一步已经结束了',
    );
    await act(async () =>
      f.emit('nA', {
        kind: 'event',
        event: ev({
          type: 'task_finished',
          tool_use_id: 'u1',
          step_status: 'stopped',
        }),
      }),
    );
    expect(screen.getByText('已终止')).toBeOnTheScreen();
    expect(screen.queryByText('终止')).toBeNull();
  });

  it('counts running steps on a folded group', async () => {
    await running([
      {
        type: 'tool_call',
        tool: 'Read',
        tool_use_id: 'u1',
        input: { file_path: '/w/a.go' },
      },
      { type: 'tool_result', tool_use_id: 'u1', text: 'x' },
      {
        type: 'tool_call',
        tool: 'Bash',
        tool_use_id: 'u2',
        input: { command: 'go vet' },
      },
    ]);
    expect(screen.getByText('运行 go vet')).toBeOnTheScreen();
    expect(screen.getByText('1 个运行中')).toBeOnTheScreen();
  });

  it('folds the steps opened during a turn once it ends, and keeps what is opened after', async () => {
    const f = await running([
      { type: 'user_message', text: '查一下' },
      {
        type: 'tool_call',
        tool: 'Read',
        tool_use_id: 'u1',
        input: { file_path: '/w/a.go' },
      },
      { type: 'tool_result', tool_use_id: 'u1', text: 'package a' },
      {
        type: 'tool_call',
        tool: 'Bash',
        tool_use_id: 'u2',
        input: { command: 'go test' },
      },
    ]);
    const send = (events: Partial<Event>[]) =>
      act(async () => {
        for (const e of events) f.emit('nA', { kind: 'event', event: ev(e) });
      });
    // While the turn runs, the group shows the step it is on.
    expect(screen.getByText('运行 go test')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('运行 go test'));
    await fireEvent.press(screen.getByText('读取 a.go'));
    expect(screen.getByText('package a')).toBeOnTheScreen();

    await send([
      { type: 'tool_result', tool_use_id: 'u2', text: 'ok' },
      { type: 'assistant_text', text: '都通过了' },
      { type: 'turn_done' },
    ]);
    expect(screen.getByText('都通过了')).toBeOnTheScreen();
    expect(screen.queryByText('package a')).toBeNull();
    expect(screen.queryByText('读取 a.go')).toBeNull();
    expect(
      screen.getByText('运行了 1 条命令，读取 1 个文件'),
    ).toBeOnTheScreen();

    // Opened after the turn, it stays open through the next one.
    await fireEvent.press(screen.getByText('运行了 1 条命令，读取 1 个文件'));
    await fireEvent.press(screen.getByText('读取 a.go'));
    expect(screen.getByText('package a')).toBeOnTheScreen();
    await send([
      { type: 'user_message', text: '再跑一遍' },
      { type: 'assistant_text', text: '这就跑' },
      { type: 'turn_done' },
    ]);
    expect(screen.getByText('这就跑')).toBeOnTheScreen();
    expect(screen.getByText('package a')).toBeOnTheScreen();
  });

  it('folds a single step that was opened during the turn', async () => {
    const f = await running([
      { type: 'user_message', text: '查一下' },
      {
        type: 'tool_call',
        tool: 'Bash',
        tool_use_id: 'u1',
        input: { command: 'go test ./...\n  -count=1' },
      },
    ]);
    await fireEvent.press(screen.getByText('运行 go test ./...'));
    expect(screen.getByText(/-count=1/)).toBeOnTheScreen();
    await act(async () =>
      f.emit('nA', { kind: 'event', event: ev({ type: 'turn_done' }) }),
    );
    expect(screen.queryByText(/-count=1/)).toBeNull();
    expect(screen.getByText('运行 go test ./...')).toBeOnTheScreen();
  });

  it('folds the steps of a sub-agent when it hands back its result', async () => {
    const f = await running([
      {
        type: 'tool_call',
        tool: 'Agent',
        tool_use_id: 'a1',
        input: { description: '查日志', prompt: '找出超时的原因' },
      },
      {
        type: 'tool_call',
        tool: 'Grep',
        tool_use_id: 'g1',
        parent_tool_use_id: 'a1',
        input: { pattern: 'timeout' },
      },
    ]);
    await fireEvent.press(screen.getByText('子 agent · 查日志'));
    expect(screen).toHavePathnameWithParams('/task/nA/t1?agent=1');
    await act(async () =>
      f.emit('nA', {
        kind: 'event',
        event: ev({
          type: 'tool_result',
          tool_use_id: 'g1',
          text: 'hub.go:12',
        }),
      }),
    );
    await fireEvent.press(screen.getByText('搜索 timeout'));
    expect(screen.getByText('hub.go:12')).toBeOnTheScreen();
    await act(async () =>
      f.emit('nA', {
        kind: 'event',
        event: ev({ type: 'tool_result', tool_use_id: 'a1', text: '是 DNS' }),
      }),
    );
    expect(screen.getByLabelText('结果')).toBeOnTheScreen();
    expect(screen.queryByText('hub.go:12')).toBeNull();
  });

  it('opens a sub-agent with its instructions, steps and result, and nested ones below it', async () => {
    const f = await running([
      {
        type: 'tool_call',
        tool: 'Agent',
        tool_use_id: 'a1',
        input: { description: '查日志', prompt: '找出**超时**的原因' },
      },
      {
        type: 'tool_call',
        tool: 'Grep',
        tool_use_id: 'g1',
        parent_tool_use_id: 'a1',
        input: { pattern: 'timeout' },
      },
      {
        type: 'tool_call',
        tool: 'Task',
        tool_use_id: 'a2',
        parent_tool_use_id: 'a1',
        input: { description: '再细查', prompt: '看 dial' },
      },
    ]);
    // Steps of the sub-agent stay inside its card.
    expect(screen.queryByText('搜索 timeout')).toBeNull();
    expect(screen.getByText('2 步')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('子 agent · 查日志'));
    expect(screen).toHavePathnameWithParams('/task/nA/t1?agent=1');
    expect(screen.getByLabelText('指令')).toHaveTextContent('找出超时的原因');
    expect(screen.getByText('搜索 timeout')).toBeOnTheScreen();

    await fireEvent.press(screen.getByText('子 agent · 再细查'));
    expect(screen.getByText('看 dial')).toBeOnTheScreen();
    expect(screen.getByLabelText('返回上一层')).toBeOnTheScreen();
    await fireEvent.press(screen.getByLabelText('返回上一层'));
    expect(screen.getByText('搜索 timeout')).toBeOnTheScreen();

    await act(async () =>
      f.emit('nA', {
        kind: 'event',
        event: ev({
          type: 'tool_result',
          tool_use_id: 'a1',
          text: '是 **DNS**',
          is_error: true,
        }),
      }),
    );
    expect(screen.getByText('出错，交回主 agent')).toBeOnTheScreen();
    expect(screen.getByLabelText('结果')).toHaveTextContent(/是 DNS/);
  });

  it('shows the init script run before the first message', async () => {
    await running([
      { type: 'init_script_start' },
      { type: 'init_script_output', text: 'npm ci\n' },
      {
        type: 'init_script_done',
        is_error: true,
        text: '初始化脚本失败（退出码 1）',
      },
    ]);
    expect(screen.getByText('初始化脚本失败（退出码 1）')).toBeOnTheScreen();
    expect(screen.getByText(/npm ci/)).toBeOnTheScreen();
  });
});

describe('queue and steer', () => {
  it('queues or steers a message during a turn', async () => {
    const f = await open(undefined, '/task/nA/t1');
    await act(async () =>
      f.emit('nA', { kind: 'task', task: task('t1', 'running') }),
    );
    expect(screen.getByLabelText('中断')).toBeOnTheScreen();
    expect(screen.queryByLabelText('排队')).toBeNull();
    await fireEvent.changeText(screen.getByLabelText('消息'), '顺便改文档');
    expect(screen.queryByLabelText('中断')).toBeNull();
    expect(screen.queryByLabelText('发送')).toBeNull();
    await fireEvent.press(screen.getByLabelText('排队'));
    expect(f.client.send).toHaveBeenLastCalledWith('nA', 't1', {
      text: '顺便改文档',
      client_msg_id: expect.any(String),
      mode: 'queue',
    });
    await fireEvent.changeText(screen.getByLabelText('消息'), '先别跑测试');
    await fireEvent.press(screen.getByLabelText('插话'));
    expect(f.client.send).toHaveBeenLastCalledWith('nA', 't1', {
      text: '先别跑测试',
      client_msg_id: expect.any(String),
      mode: 'steer',
    });
  });

  it('only queues while the first message waits for the init script', async () => {
    const f = await open(undefined, '/task/nA/t1');
    await act(async () => {
      f.emit('nA', { kind: 'task', task: task('t1', 'error') });
      f.emit('nA', { kind: 'event', event: ev({ type: 'init_script_start' }) });
    });
    await fireEvent.changeText(screen.getByLabelText('消息'), '再加一条');
    expect(screen.queryByLabelText('插话')).toBeNull();
    expect(screen.getByLabelText('排队')).toBeOnTheScreen();
  });

  it('edits, withdraws, steers and resumes queued messages', async () => {
    const f = await open(undefined, '/task/nA/t1');
    await act(async () => {
      f.emit('nA', { kind: 'task', task: task('t1', 'running') });
      f.emit('nA', {
        kind: 'event',
        event: ev({
          type: 'queue',
          queue: [{ id: 'q1', text: '改文档', created_at: '' }],
          queue_paused: true,
        }),
      });
    });
    expect(screen.getByText('排队的消息已暂停')).toBeOnTheScreen();
    expect(screen.getByText('排队 1 条：改文档')).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('button', { name: '继续' }));
    expect(f.client.resumeQueue).toHaveBeenCalledWith('nA', 't1');
    await fireEvent.press(screen.getByText('现在就说'));
    expect(f.client.queued).toHaveBeenLastCalledWith('nA', 't1', 'q1', 'steer');
    f.client.queued.mockRejectedValueOnce(
      new RiftError(409, '这条消息已经发出了'),
    );
    await fireEvent.press(screen.getByText('排队 1 条：改文档'));
    await fireEvent.press(screen.getByLabelText('撤回'));
    expect(f.client.queued).toHaveBeenLastCalledWith(
      'nA',
      't1',
      'q1',
      'withdraw',
    );
    expect(screen.getByRole('alert')).toHaveTextContent('这条消息已经发出了');

    await fireEvent.press(screen.getByText('排队 1 条：改文档'));
    await fireEvent.press(screen.getByLabelText('编辑'));
    await fireEvent.changeText(screen.getByLabelText('消息内容'), '  ');
    await fireEvent.press(screen.getByText('保存'));
    expect(screen.getByText('消息不能为空')).toBeOnTheScreen();
    await fireEvent.changeText(
      screen.getByLabelText('消息内容'),
      ' 改 README ',
    );
    await fireEvent.press(screen.getByText('保存'));
    expect(f.client.queued).toHaveBeenLastCalledWith('nA', 't1', 'q1', {
      edit: '改 README',
    });
    expect(screen.queryByLabelText('消息内容')).toBeNull();
  });
});

describe('questions and plans', () => {
  const questions = {
    questions: [
      {
        question: '用哪个库？',
        header: '库',
        multiSelect: false,
        options: [
          { label: 'zod', description: '运行时校验' },
          { label: 'yup', description: '' },
        ],
      },
      {
        question: '要哪些平台？',
        header: '',
        multiSelect: true,
        options: [{ label: 'Android' }, { label: 'iOS' }],
      },
    ],
  };

  async function asking(tool: string, input: Record<string, unknown>) {
    const f = await open(undefined, '/task/nA/t1');
    await act(async () => {
      f.emit('nA', { kind: 'task', task: task('t1', 'waiting') });
      f.emit('nA', {
        kind: 'event',
        event: ev({ type: 'tool_call', tool, tool_use_id: 'u1', input }),
      });
      f.emit('nA', {
        kind: 'event',
        event: ev({
          type: 'permission_request',
          request_id: 'r1',
          tool_use_id: 'u1',
          tool,
          input,
        }),
      });
      f.emit('nA', {
        kind: 'event',
        event: ev({ status: 'waiting' }),
      });
    });
    return f;
  }

  it('answers single, multiple and own-words questions', async () => {
    const f = await asking('AskUserQuestion', questions);
    expect(screen.getByText('有问题想问你')).toBeOnTheScreen();
    expect(screen.getByText('第 1 题，共 2 题')).toBeOnTheScreen();
    expect(screen.queryByText('批准')).toBeNull();
    expect(screen.queryByText(/要哪些平台/)).toBeNull();
    const next = screen.getByRole('button', { name: '下一题' });
    expect(next).toBeDisabled();
    await fireEvent.press(screen.getByLabelText('yup'));
    await fireEvent.press(screen.getByLabelText('zod'));
    expect(screen.getByLabelText('zod')).toBeChecked();
    expect(screen.getByLabelText('yup')).not.toBeChecked();
    await fireEvent.press(next);
    expect(screen.getByText('第 2 题，共 2 题')).toBeOnTheScreen();
    const submit = screen.getByRole('button', { name: '提交回答' });
    expect(submit).toBeDisabled();
    await fireEvent.press(screen.getByLabelText('Android'));
    await fireEvent.press(screen.getByLabelText('其他'));
    expect(submit).toBeDisabled();
    // Going back shows what was picked.
    await fireEvent.press(screen.getByText('上一题'));
    expect(screen.getByLabelText('zod')).toBeChecked();
    await fireEvent.press(screen.getByText('下一题'));
    await fireEvent.changeText(
      screen.getByLabelText('其他：要哪些平台？'),
      ' 网页 ',
    );
    await fireEvent.press(screen.getByText('提交回答'));
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r1', {
      decision: 'allow',
      answers: { '用哪个库？': 'zod', '要哪些平台？': ['Android', '网页'] },
    });
  });

  it('skips the questions, with a note when given', async () => {
    const f = await asking('AskUserQuestion', questions);
    await fireEvent.press(screen.getByText('全部跳过'));
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r1', {
      decision: 'deny',
      message: expect.stringMatching(/用户跳过了这些问题[^：]*$/),
    });
    await fireEvent.press(screen.getByText('跳过并说明'));
    await fireEvent.changeText(
      screen.getByLabelText('跳过时的补充说明'),
      '你定',
    );
    await fireEvent.press(screen.getByText('跳过并告诉它'));
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r1', {
      decision: 'deny',
      message: expect.stringMatching(/用户跳过了这些问题.*用户补充：你定$/),
    });
  });

  it('shows the question step and what was answered in the conversation', async () => {
    const f = await asking('AskUserQuestion', questions);
    expect(screen.getByText('等你回答')).toBeOnTheScreen();
    await act(async () =>
      f.emit('nA', {
        kind: 'event',
        event: ev({
          type: 'permission_resolved',
          request_id: 'r1',
          decision: 'allow',
          reason: 'user',
          answers: { '用哪个库？': 'zod', '要哪些平台？': ['iOS'] },
        }),
      }),
    );
    expect(screen.getByText('已回答')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('提问'));
    expect(screen.getByText('zod')).toBeOnTheScreen();
  });

  it('approves a plan or sends it back with what to change', async () => {
    const f = await asking('ExitPlanMode', { plan: '## 计划\n\n1. 改重连' });
    expect(screen.getByText('计划写好了')).toBeOnTheScreen();
    expect(screen.getByLabelText('计划')).toHaveTextContent(/改重连/);
    await fireEvent.press(screen.getByText('让它改'));
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r1', {
      decision: 'deny',
      message: '用户希望继续完善这个计划，请改进后再提交。',
    });
    await fireEvent.changeText(screen.getByLabelText('修改意见'), '先写测试');
    await fireEvent.press(screen.getByText('让它改'));
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r1', {
      decision: 'deny',
      message: '先写测试',
    });
    await fireEvent.press(screen.getByText('批准并开始'));
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r1', {
      decision: 'allow',
    });
  });

  it('leads from the task list to the card instead of approving blindly', async () => {
    const f = await openInW({ group: undefined });
    await act(async () => {
      f.emit('nA', { kind: 'task', task: task('t1', 'waiting') });
      f.emit('nA', {
        kind: 'event',
        event: ev({
          type: 'permission_request',
          request_id: 'r1',
          tool: 'ExitPlanMode',
          input: { plan: 'x' },
        }),
      });
      f.emit('nA', {
        kind: 'event',
        event: ev({ status: 'waiting' }),
      });
    });
    expect(screen.queryByText('批准')).toBeNull();
    await fireEvent.press(screen.getByText('去确认'));
    expect(screen).toHavePathname('/task/nA/t1');
    expect(screen.getByText('批准并开始')).toBeOnTheScreen();
    expect(f.client.respond).not.toHaveBeenCalled();
  });
});

it('renames the task by long-pressing its title and shows the new name from the event', async () => {
  const f = await open(undefined, '/task/nA/t1');
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
  );
  await fireEvent(screen.getByText('任务 t1'), 'longPress');
  await fireEvent.changeText(screen.getByLabelText('任务名称'), '修登录');
  await fireEvent.press(screen.getByRole('button', { name: '保存' }));
  expect(f.client.setTitle).toHaveBeenCalledWith('nA', 't1', '修登录');
  await act(async () =>
    f.emit('nA', {
      kind: 'event',
      event: ev({ type: 'title', text: '修登录' }),
    }),
  );
  expect(screen.getByText('修登录')).toBeOnTheScreen();
});

it('shows the project name of the task', async () => {
  const f = await open(undefined, '/task/nA/t1', (g) =>
    g.client.projects.mockResolvedValue([
      { path: '/w', name: 'Rift 仓库', default_name: false, init_script: '' },
    ]),
  );
  await act(async () => {
    f.emit('nA', { kind: 'task', task: task('t1', 'waiting') });
    f.emit('nA', {
      kind: 'event',
      event: ev({
        type: 'permission_request',
        request_id: 'r1',
        tool: 'Bash',
        input: { command: 'ls' },
      }),
    });
    f.emit('nA', {
      kind: 'event',
      event: ev({ status: 'waiting' }),
    });
  });
  expect(
    screen.getByText('Rift 仓库，在 mbp 上，Claude Code'),
  ).toBeOnTheScreen();
});

it('calls a project what its own device calls it, whatever the others do', async () => {
  const repo = 'github.com/x/rift';
  const listed = (path: string, name: string) => [
    { path, name, default_name: false, init_script: '', repo },
  ];
  const f = await open(
    [dev('nA', 'mbp', true), dev('nB', 'box', true)],
    '/task/nA/t1',
    (g) =>
      g.client.projects.mockImplementation(async (d) =>
        d === 'nA' ? listed('/w', 'Rift 仓库') : listed('/srv/rift', 'rift'),
      ),
  );
  await act(async () => {
    f.emit('nA', { kind: 'task', task: task('t1', 'waiting') });
    f.emit('nA', {
      kind: 'event',
      event: ev({
        type: 'permission_request',
        request_id: 'r1',
        tool: 'Bash',
        input: { command: 'ls' },
      }),
    });
    f.emit('nA', {
      kind: 'event',
      event: ev({ status: 'waiting' }),
    });
  });
  expect(
    screen.getByText('Rift 仓库，在 mbp 上，Claude Code'),
  ).toBeOnTheScreen();
});

it('names the project of a task that works in a worktree', async () => {
  const f = await open(undefined, '/task/nA/t1', (g) =>
    g.client.projects.mockResolvedValue([
      { path: '/w', name: 'Rift 仓库', default_name: false, init_script: '' },
    ]),
  );
  await act(async () =>
    f.emit('nA', {
      kind: 'task',
      task: task('t1', 'idle', { workdir: '/w/.rift/t1', worktree_of: '/w' }),
    }),
  );
  expect(
    screen.getByText('Rift 仓库，在 mbp 上，Claude Code'),
  ).toBeOnTheScreen();
});

it('shows an archived chat read-only, without the message box', async () => {
  const f = await open(undefined, '/task/nA/t1');
  await act(async () =>
    f.emit('nA', {
      kind: 'task',
      task: task('t1', 'idle', {
        chat: true,
        archived: true,
        workdir: '/u/Rift/对话/x',
      }),
    }),
  );
  expect(
    screen.getByText('这个对话已归档，文件夹已删除，只能查看'),
  ).toBeOnTheScreen();
  expect(screen.queryByLabelText('消息')).toBeNull();
  expect(screen.getByText('对话，在 mbp 上，Claude Code')).toBeOnTheScreen();
});

it('keeps the message box for a chat that is not archived', async () => {
  const f = await open(undefined, '/task/nA/t1');
  await act(async () =>
    f.emit('nA', {
      kind: 'task',
      task: task('t1', 'idle', { chat: true, workdir: '/u/Rift/对话/x' }),
    }),
  );
  expect(screen.getByLabelText('消息')).toBeOnTheScreen();
  expect(screen.queryByText(/只能查看/)).toBeNull();
});

describe('following the newest output', () => {
  const size = (height: number) => [300, height] as const;
  const at = (y: number, height: number) => ({
    nativeEvent: {
      contentOffset: { x: 0, y },
      contentSize: { width: 300, height },
      layoutMeasurement: { width: 300, height: 600 },
    },
  });
  async function opened() {
    const end = jest
      .spyOn(ScrollView.prototype, 'scrollToEnd')
      .mockImplementation(() => {});
    const f = await open(undefined, '/task/nA/t1');
    await act(async () =>
      f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
    );
    return { end, feed: screen.getByTestId('feed') };
  }
  afterEach(() => jest.restoreAllMocks());

  it('goes to the end of a long conversation that arrives after the page opened', async () => {
    const { end, feed } = await opened();
    await fireEvent(feed, 'contentSizeChange', ...size(5000));
    end.mockClear();
    // Android reports the old offset with the new size before it has scrolled; nobody touched the screen.
    await fireEvent.scroll(feed, at(0, 5000));
    expect(end).toHaveBeenCalled();
    end.mockClear();
    await fireEvent(feed, 'contentSizeChange', ...size(9000));
    expect(end).toHaveBeenCalled();
  });

  it('goes to the end once the new height is laid out, even when nothing reports a scroll', async () => {
    const { end, feed } = await opened();
    await fireEvent(feed, 'contentSizeChange', ...size(5000));
    end.mockClear();
    await act(async () => jest.advanceTimersByTime(50));
    expect(end).toHaveBeenCalled();
  });

  it('stays at the end when the keyboard leaves less room, unless the reader has gone up', async () => {
    const { end, feed } = await opened();
    await fireEvent(feed, 'contentSizeChange', ...size(5000));
    await act(async () => jest.advanceTimersByTime(50));
    end.mockClear();
    // iOS reports no scroll for this.
    await fireEvent(feed, 'layout', {
      nativeEvent: { layout: { x: 0, y: 0, width: 300, height: 260 } },
    });
    expect(end).toHaveBeenCalled();
    await act(async () => jest.advanceTimersByTime(50));
    end.mockClear();
    await act(async () => jest.advanceTimersByTime(300));
    expect(end).toHaveBeenCalled();
    await fireEvent(feed, 'scrollBeginDrag', at(4400, 5000));
    await fireEvent.scroll(feed, at(1000, 5000));
    await fireEvent(feed, 'scrollEndDrag', at(1000, 5000));
    end.mockClear();
    await fireEvent(feed, 'layout', {
      nativeEvent: { layout: { x: 0, y: 0, width: 300, height: 600 } },
    });
    await act(async () => jest.advanceTimersByTime(400));
    expect(end).not.toHaveBeenCalled();
  });

  it('lets go of the bottom however slowly it is dragged up', async () => {
    const { end, feed } = await opened();
    await fireEvent(feed, 'contentSizeChange', ...size(5000));
    await fireEvent.scroll(feed, at(4400, 5000));
    await act(async () => jest.advanceTimersByTime(50));
    end.mockClear();
    await fireEvent(feed, 'scrollBeginDrag', at(4400, 5000));
    for (const y of [4390, 4370]) await fireEvent.scroll(feed, at(y, 5000));
    // What arrives meanwhile does not pull it out from under the finger.
    await fireEvent(feed, 'contentSizeChange', ...size(5020));
    await fireEvent.scroll(feed, at(4340, 5020));
    await fireEvent(feed, 'scrollEndDrag', at(4330, 5020));
    await fireEvent.scroll(feed, at(4300, 5020));
    await fireEvent(feed, 'contentSizeChange', ...size(5200));
    await act(async () => jest.advanceTimersByTime(50));
    expect(end).not.toHaveBeenCalled();
  });

  it('lets go when it is flicked away from close to the bottom', async () => {
    const { end, feed } = await opened();
    await fireEvent(feed, 'contentSizeChange', ...size(5000));
    await act(async () => jest.advanceTimersByTime(50));
    end.mockClear();
    await fireEvent(feed, 'scrollBeginDrag', at(4400, 5000));
    await fireEvent.scroll(feed, at(4380, 5000));
    await fireEvent(feed, 'scrollEndDrag', at(4380, 5000));
    for (const y of [4365, 4200, 3900])
      await fireEvent.scroll(feed, at(y, 5000));
    expect(end).not.toHaveBeenCalled();
  });

  it('stays put once the reader has dragged up, and follows again at the bottom', async () => {
    const { end, feed } = await opened();
    await fireEvent(feed, 'contentSizeChange', ...size(5000));
    await fireEvent(feed, 'scrollBeginDrag', at(4400, 5000));
    await fireEvent.scroll(feed, at(1000, 5000));
    end.mockClear();
    await fireEvent(feed, 'contentSizeChange', ...size(5200));
    expect(end).not.toHaveBeenCalled();
    await fireEvent.scroll(feed, at(4600, 5200));
    await fireEvent(feed, 'scrollEndDrag', at(4600, 5200));
    await fireEvent(feed, 'contentSizeChange', ...size(5400));
    expect(end).toHaveBeenCalled();
  });
});
