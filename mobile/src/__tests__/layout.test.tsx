import type { Event, Task } from '@shared/types';
import { router } from 'expo-router';
import { act, fireEvent, screen } from 'expo-router/testing-library';
import { BackHandler, StyleSheet } from 'react-native';

import { dev, task } from '@/test-utils/fixtures';
import { openInW } from '@/test-utils/open-app';
import { foldable, phone, resize, tablet } from '@/test-utils/pages';

type App = Awaited<ReturnType<typeof openInW>>;

let seq = 0;
beforeEach(() => {
  seq = 0;
  jest.useFakeTimers();
});
afterEach(() => void jest.useRealTimers());

const ev = (over: Partial<Event>): Event => ({
  task_id: 't1',
  seq: ++seq,
  ts: '',
  type: 'status',
  ...over,
});
const agents = (): Event[] => [
  ev({ type: 'user_message', text: '修一下重连' }),
  ev({
    type: 'tool_call',
    tool: 'Agent',
    tool_use_id: 'a1',
    input: { description: '查日志', prompt: '找出超时的原因' },
  }),
  ev({
    type: 'tool_call',
    tool: 'Task',
    tool_use_id: 'a2',
    parent_tool_use_id: 'a1',
    input: { description: '再细查', prompt: '看 dial' },
  }),
];
const tell = (f: App, ...tasks: Task[]) =>
  act(async () => {
    for (const task of tasks) f.emit('nA', { kind: 'task', task });
  });

async function open(
  size: readonly [number, number],
  url = '/task/nA/t1',
): Promise<App> {
  const f = await openInW({
    devices: [dev('nA', 'mbp', true)],
    url,
    size,
    prep: (f) => f.history('nA', 't1', agents()),
  });
  await tell(f, task('t1', 'running'), task('t2', 'idle'));
  return f;
}

const list = () => screen.queryByTestId('list-pane');
const show = () => screen.queryByLabelText(/^展开任务列表/);
const press = (label: string | RegExp) =>
  fireEvent.press(screen.getByLabelText(label));

describe('how many columns there are', () => {
  it('is one on a phone, with the way back on the page', async () => {
    await open(phone);
    expect(list()).toBeNull();
    expect(screen.getByLabelText('返回')).toBeOnTheScreen();
    expect(screen.queryByText('任务 t2')).toBeNull();
  });

  it.each([
    ['an unfolded phone', foldable],
    ['a tablet', tablet],
  ])('is two on %s: the tasks, and the one that is open', async (_, size) => {
    await open(size);
    expect(list()).toBeOnTheScreen();
    expect(screen.queryByLabelText('返回')).toBeNull();
    expect(screen.getByText('修一下重连')).toBeOnTheScreen();
    expect(screen.getByRole('link', { name: '任务 t1' })).toBeSelected();
    await fireEvent.press(screen.getByRole('link', { name: '任务 t2' }));
    expect(screen).toHavePathname('/task/nA/t2');
    expect(screen.getByRole('link', { name: '任务 t2' })).toBeSelected();
    expect(screen.queryByText('修一下重连')).toBeNull();
  });

  it('asks to pick a task while none is open', async () => {
    await open(tablet, '/');
    expect(screen.getByText('选一个任务')).toBeOnTheScreen();
    expect(screen.getByLabelText('收起任务列表')).toBeDisabled();
  });
});

describe('the list folded away', () => {
  it('gives its room to the task, and leaves the way to it and to a new task', async () => {
    await open(foldable);
    await press('收起任务列表');
    expect(list()).toBeNull();
    expect(screen.getByText('修一下重连')).toBeOnTheScreen();
    expect(screen.getByLabelText('新建任务')).toBeOnTheScreen();
    await press('展开任务列表');
    expect(list()).toBeOnTheScreen();
    expect(show()).toBeNull();
  });

  it('says when something else waits, not when it is the task on screen', async () => {
    const f = await open(foldable);
    await press('收起任务列表');
    await tell(f, task('t1', 'waiting'));
    expect(screen.getByLabelText('展开任务列表')).toBeOnTheScreen();
    await tell(f, task('t2', 'waiting'));
    expect(
      screen.getByLabelText('展开任务列表，有任务等你处理'),
    ).toBeOnTheScreen();
  });

  it('stays so after a restart, upright and on its side apart', async () => {
    await open(foldable);
    await press('收起任务列表');
    await screen.unmount();
    await open(foldable);
    expect(list()).toBeNull();
    await resize(tablet);
    expect(list()).toBeOnTheScreen();
    await resize(foldable);
    expect(list()).toBeNull();
  });

  it('is back while no task is open', async () => {
    await open(foldable);
    await press('收起任务列表');
    await act(async () => router.replace('/'));
    expect(screen).toHavePathname('/');
    expect(list()).toBeOnTheScreen();
  });
});

describe('the width of the list', () => {
  const wide = () => StyleSheet.flatten(list()!.props.style).width;
  const page = () => screen.getByTestId('page-pane');
  // What React Native keeps of one finger, in the shape its gestures read.
  const touch = (from: number, x: number, before: number, t: number) => ({
    nativeEvent: { touches: [{}], changedTouches: [{}] },
    touchHistory: {
      indexOfSingleActiveTouch: 0,
      mostRecentTimeStamp: t,
      numberActiveTouches: 1,
      touchBank: [
        {
          touchActive: true,
          startPageX: from,
          startPageY: 400,
          startTimeStamp: 0,
          currentPageX: x,
          currentPageY: 400,
          currentTimeStamp: t,
          previousPageX: before,
          previousPageY: 400,
          previousTimeStamp: t - 1,
        },
      ],
    },
  });
  const drag = async (from: number, to: number) => {
    const edge = () => screen.getByTestId('list-edge');
    await fireEvent(edge(), 'responderGrant', touch(from, from, from, 1));
    await fireEvent(edge(), 'responderMove', touch(from, to, from, 2));
    const during = wide();
    await fireEvent(edge(), 'responderRelease', touch(from, to, to, 3));
    return during;
  };

  it('follows the finger, within what both columns need', async () => {
    await open(foldable);
    expect(wide()).toBe(288);
    expect(await drag(288, 240)).toBe(240);
    expect(wide()).toBe(240);
    // The page takes what is left, with nothing of the drag staying behind.
    expect(StyleSheet.flatten(page().props.style)).toEqual({
      flex: 1,
      minWidth: 0,
      marginRight: 0,
    });
    await drag(240, 20);
    expect(wide()).toBe(220);
    await drag(220, 800);
    expect(wide()).toBe(480);
  });

  it('stays so after a restart, upright and on its side apart', async () => {
    await open(foldable);
    await drag(288, 250);
    await screen.unmount();
    await open(foldable);
    expect(wide()).toBe(250);
    await resize(tablet);
    expect(wide()).toBe(320);
  });

  it('forgets a drag that folding the device cut short', async () => {
    await open(foldable);
    const edge = () => screen.getByTestId('list-edge');
    await fireEvent(edge(), 'responderGrant', touch(288, 288, 288, 1));
    await fireEvent(edge(), 'responderMove', touch(288, 400, 288, 2));
    expect(wide()).toBe(400);
    await resize(phone);
    await resize(foldable);
    expect(wide()).toBe(288);
    expect(StyleSheet.flatten(page().props.style).marginRight).toBe(0);
  });

  it('can be changed without dragging', async () => {
    await open(foldable);
    await fireEvent(
      screen.getByLabelText('侧边栏宽度'),
      'accessibilityAction',
      {
        nativeEvent: { actionName: 'decrement' },
      },
    );
    expect(wide()).toBe(248);
  });
});

describe('a sub-agent', () => {
  it('covers the task on a phone, and Back leads out one level at a time', async () => {
    type Handler = Parameters<typeof BackHandler.addEventListener>[1];
    const back: Handler[] = [];
    jest
      .spyOn(BackHandler, 'addEventListener')
      .mockImplementation((_, handler) => {
        back.push(handler);
        return {
          remove: () => void back.splice(back.indexOf(handler), 1),
        };
      });
    const press = () => act(async () => void back.at(-1)?.({} as never));
    await open(phone);
    await fireEvent.press(screen.getByText('子 agent · 查日志'));
    await fireEvent.press(screen.getByText('子 agent · 再细查'));
    expect(screen.getByText('看 dial')).toBeOnTheScreen();
    expect(screen.queryByLabelText('消息')).toBeNull();
    await press();
    expect(screen.getByText('找出超时的原因')).toBeOnTheScreen();
    await press();
    expect(screen).toHavePathnameWithParams('/task/nA/t1');
    expect(screen.getByLabelText('消息')).toBeOnTheScreen();
    jest.restoreAllMocks();
  });

  it('is a third column on a tablet', async () => {
    await open(tablet);
    await fireEvent.press(screen.getByText('子 agent · 查日志'));
    expect(list()).toBeOnTheScreen();
    expect(screen.getByLabelText('消息')).toBeOnTheScreen();
    expect(screen.getByText('找出超时的原因')).toBeOnTheScreen();
    await press('关闭');
    expect(screen.queryByText('找出超时的原因')).toBeNull();
  });

  it('takes the place of the list where there is no room for three, until one of them is asked for', async () => {
    await open(foldable);
    await fireEvent.press(screen.getByText('子 agent · 查日志'));
    expect(list()).toBeNull();
    await press('关闭');
    expect(list()).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('子 agent · 查日志'));
    await press('展开任务列表');
    expect(list()).toBeOnTheScreen();
    expect(screen.queryByText('找出超时的原因')).toBeNull();
  });
});

describe('a whole thought', () => {
  const think = (): Event[] => [
    ev({ type: 'user_message', text: '查一下' }),
    ev({ type: 'thinking', text: '先看 Since 的条件' }),
    ev({ type: 'assistant_text', text: '改好了' }),
  ];
  it('is beside the task where there is room, in place of the list if need be', async () => {
    const f = await openInW({
      devices: [dev('nA', 'mbp', true)],
      url: '/task/nA/t1?think=2',
      size: foldable,
      prep: (f) => f.history('nA', 't1', think()),
    });
    await tell(f, task('t1', 'idle'));
    expect(screen.getByTestId('thought-panel')).toHaveTextContent(
      '先看 Since 的条件',
    );
    expect(screen.getByText('改好了')).toBeOnTheScreen();
    expect(list()).toBeNull();
    await press('关闭');
    expect(screen.queryByTestId('thought-panel')).toBeNull();
    expect(list()).toBeOnTheScreen();
  });
});

describe('folding, unfolding and turning', () => {
  it('keeps the task, what was written to it and the open sub-agent', async () => {
    await open(phone);
    await fireEvent.changeText(screen.getByLabelText('消息'), '先别跑测试');
    await fireEvent.press(screen.getByText('子 agent · 查日志'));
    for (const size of [foldable, tablet, phone]) {
      await resize(size);
      expect(screen).toHavePathnameWithParams('/task/nA/t1?agent=2');
      expect(screen.getByText('找出超时的原因')).toBeOnTheScreen();
    }
    await press('返回');
    expect(screen.getByLabelText('消息')).toHaveDisplayValue('先别跑测试');
  });

  it('keeps a new task that is being written', async () => {
    await open(phone, '/');
    await fireEvent.press(screen.getByRole('link', { name: '新建' }));
    await fireEvent.changeText(screen.getByLabelText('要做的事'), '修复重连');
    const field = screen.getByLabelText('要做的事');
    await resize(foldable);
    expect(screen).toHavePathname('/new');
    expect(screen.getByLabelText('要做的事')).toHaveDisplayValue('修复重连');
    // The very same field, so the keyboard stays up.
    expect(screen.getByLabelText('要做的事')).toBe(field);
  });
});

it('marks nothing in the list that comes to its end beside it', async () => {
  const f = await open(tablet);
  await act(async () => jest.advanceTimersByTime(60_000));
  const end = (id: string) =>
    tell(f, task(id, 'idle', { updated_at: new Date().toISOString() }));
  await end('t1');
  expect(screen.queryByLabelText('还没看过')).toBeNull();
  await end('t2');
  expect(screen.getAllByLabelText('还没看过')).toHaveLength(1);
});

it('shows four of the recent ones beside a page, the others in the same place', async () => {
  const f = await openInW({ size: tablet, group: undefined });
  await tell(
    f,
    ...[1, 2, 3, 4, 5].map((n) =>
      task(`t${n}`, 'idle', {
        updated_at: new Date(Date.now() - n * 60_000).toISOString(),
      }),
    ),
  );
  expect(screen.queryByText('任务 t5')).toBeNull();
  await press('更多，还有 1 个');
  expect(screen.getByText('任务 t5')).toBeOnTheScreen();
  expect(list()).toBeOnTheScreen();
  await press('返回全部项目');
  expect(screen.queryByText('任务 t5')).toBeNull();
});

it('keeps a draft per task', async () => {
  await open(tablet);
  await fireEvent.changeText(screen.getByLabelText('消息'), '先别跑测试');
  await fireEvent.press(screen.getByRole('link', { name: '任务 t2' }));
  expect(screen.getByLabelText('消息')).toHaveDisplayValue('');
  await fireEvent.press(screen.getByRole('link', { name: '任务 t1' }));
  expect(screen.getByLabelText('消息')).toHaveDisplayValue('先别跑测试');
});

it('returns to where the user was when the system builds the screens anew', async () => {
  await open(phone);
  await fireEvent.press(screen.getByLabelText('返回'));
  await fireEvent.press(screen.getByRole('link', { name: '任务 t2' }));
  expect(screen).toHavePathname('/task/nA/t2');
  await fireEvent.changeText(screen.getByLabelText('消息'), '再试一次');
  await screen.unmount();
  // The same process: nothing kept in memory is lost, and the app starts at its first page.
  await open(phone, '/');
  expect(screen).toHavePathname('/task/nA/t2');
  expect(screen.getByLabelText('消息')).toHaveDisplayValue('再试一次');
});

it('says that a step waits for the user, with no way to stop what has not begun', async () => {
  const f = await open(phone);
  await act(async () => {
    for (const event of [
      ev({
        type: 'tool_call',
        tool: 'Bash',
        tool_use_id: 'b1',
        input: { command: 'rm -rf build' },
      }),
      ev({
        type: 'permission_request',
        request_id: 'r1',
        tool: 'Bash',
        tool_use_id: 'b1',
        input: { command: 'rm -rf build' },
      }),
      ev({ status: 'waiting' }),
    ])
      f.emit('nA', { kind: 'event', event });
  });
  expect(screen.getByText('等你批准')).toBeOnTheScreen();
  // The one there is belongs to the sub-agent.
  expect(screen.getAllByText('终止')).toHaveLength(1);
});
