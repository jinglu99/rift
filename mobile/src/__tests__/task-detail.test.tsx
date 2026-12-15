import type { Device, Event } from '@shared/types';
import { Stack } from 'expo-router';
import {
  act,
  fireEvent,
  renderRouter,
  screen,
} from 'expo-router/testing-library';

import TaskScreen from '@/app/task/[device]/[id]';
import { TaskList } from '@/components/task-list';
import { tail } from '@/components/feed-row';
import { RiftContext } from '@/rift/context';
import { TasksProvider } from '@/rift/tasks';
import { fakeClient } from '@/test-utils/fake-client';
import { dev, task } from '@/test-utils/fixtures';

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

async function open(
  devices: Device[] = [dev('nA', 'mbp', true)],
  initialUrl = '/',
) {
  const f = fakeClient(() => Promise.resolve(devices));
  const Layout = () => (
    <RiftContext.Provider value={f.client}>
      <TasksProvider>
        <Stack screenOptions={{ headerShown: false }} />
      </TasksProvider>
    </RiftContext.Provider>
  );
  await renderRouter(
    { _layout: Layout, index: TaskList, 'task/[device]/[id]': TaskScreen },
    { initialUrl },
  );
  return f;
}

it('opens a task from the list and goes back', async () => {
  const f = await open();
  await screen.findByText(/台设备在线/);
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
  );
  await fireEvent.press(screen.getByText('任务 t1'));
  expect(screen).toHavePathname('/task/nA/t1');
  expect(screen.getByText('任务 t1')).toBeOnTheScreen();
  expect(screen.getByText('mbp · /w')).toBeOnTheScreen();
  expect(screen.getByText('已完成')).toBeOnTheScreen();
  await fireEvent.press(screen.getByLabelText('返回'));
  expect(screen).toHavePathname('/');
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
});

it('keeps the tail of long tool output', () => {
  const long = Array.from({ length: 50 }, (_, i) => `line ${i + 1}`).join('\n');
  const t = tail(long);
  expect(t.cut).toBe(10);
  expect(t.text.startsWith('line 11\n')).toBe(true);
  expect(t.text.endsWith('line 50')).toBe(true);
  expect(tail('short')).toEqual({ text: 'short', cut: 0 });
});
