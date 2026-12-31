import AsyncStorage from '@react-native-async-storage/async-storage';
import type { Event, Task } from '@shared/types';
import { router } from 'expo-router';
import { act, fireEvent, screen, within } from 'expo-router/testing-library';
import { BackHandler, StyleSheet } from 'react-native';

import { dev, task } from '@/test-utils/fixtures';
import { enter, openInW } from '@/test-utils/open-app';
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

describe('the head of a narrow list', () => {
  // As an unfolded phone shows it with the edge as far left as it goes.
  async function narrow(f?: Parameters<typeof openInW>[0]) {
    await AsyncStorage.setItem(
      'rift.layout.width',
      JSON.stringify({ tall: 220 }),
    );
    return openInW({
      devices: [dev('nA', 'mbp', true), dev('nB', 'mini', true)],
      group: undefined,
      url: '/task/nA/t1',
      size: foldable,
      ...f,
    });
  }
  const style = (e: { props: { style?: unknown } }) =>
    StyleSheet.flatten(e.props.style as never) as Record<string, unknown>;
  const buttons = ['收起任务列表', '搜索', '设备', '设置'];
  const job = (id: string, title: string, over: Partial<Task> = {}) =>
    task(id, 'idle', { title, ...over });
  const name = '折叠屏左右分栏时标题被挤坏';
  const row = () => screen.getByRole('link', { name });
  const lines = () => row().props.numberOfLines;

  it('keeps its title whole and in one line: the buttons give way, and it grows only so far', async () => {
    const f = await narrow();
    await tell(f, task('t1', 'idle'));
    const title = screen.getByRole('header', { name: '任务' });
    expect(title.props.numberOfLines).toBe(1);
    expect(style(title).flexShrink).toBe(0);
    const least = buttons.map((b) => {
      const s = style(screen.getByLabelText(b));
      expect(s.flexShrink).toBeGreaterThan(0);
      return s.minWidth as number;
    });
    // Two characters at their largest, the buttons at their narrowest and the edges fit in the narrowest list.
    const most = 2 * 22 * title.props.maxFontSizeMultiplier;
    expect(most + least.reduce((a, b) => a + b) + 2 * 8).toBeLessThanOrEqual(
      220,
    );
  });

  it('puts the two pages below the buttons, which have no room beside them', async () => {
    await AsyncStorage.setItem('rift.tasklist.page', '"bosses"');
    const f = await narrow();
    await tell(
      f,
      task('b1', 'idle', { title: '小北', role: 'boss', category_id: 'work' }),
    );
    // Both names together, and what they stand in.
    const names = () => screen.getByRole('tab', { name: /^任务/ }).parent!;
    const buttons = () => screen.getByLabelText('搜索').parent!;
    expect(names().parent).not.toBe(buttons());
    // Else it has no height, and a tap on a name lands on the line below.
    expect(style(names().parent!).flexDirection).toBe('row');
    await resize(tablet);
    expect(names().parent).toBe(buttons());
  });

  it('says in full what is shown, in as many lines as that takes', async () => {
    const f = await narrow();
    await tell(f, task('t1', 'idle'));
    const all = screen.getByText('全部设备');
    expect(all.props.numberOfLines).toBe(2);
    const how = screen.getByText('按项目，最近活动');
    expect(how.props.numberOfLines).toBe(2);
    const line = screen.getByLabelText('只看一台设备：全部设备').parent!;
    expect(style(line).flexWrap).toBe('wrap');
    // No line is taken by a state there is nothing to say about.
    expect(screen.queryByRole('summary')).toBeNull();
    await act(async () => f.connection('nA', 'connecting'));
    expect(screen.getByRole('summary')).toHaveTextContent('正在同步…');
  });

  it('is as it was on a phone, also with large text', async () => {
    const f = await narrow({ url: '/', size: phone });
    await tell(f, job('t1', name, { pinned_at: '2026-12-22T00:00:00Z' }));
    await resize(phone, 2);
    const title = screen.getByRole('header', { name: '任务' });
    expect(title.props.maxFontSizeMultiplier).toBeUndefined();
    expect(style(screen.getByLabelText('搜索')).flexShrink).toBeUndefined();
    expect(screen.getByText('全部设备').props.numberOfLines).toBe(1);
    const line = screen.getByLabelText('只看一台设备：全部设备').parent!;
    expect(style(line).flexWrap).toBeUndefined();
    await enter('w');
    expect(lines()).toBe(1);
  });

  it('names a project that is open, for which its tile makes room', async () => {
    const f = await narrow({ group: { key: 'name:w', task: 'nA/t1' } });
    await tell(f, task('t1', 'idle'));
    const tile = () => screen.queryByText('W', { includeHiddenElements: true });
    expect(screen.getByRole('header', { name: 'w' })).toBeOnTheScreen();
    expect(tile()).toBeNull();
    for (const b of ['返回全部项目', '搜索 w', 'w 的更多操作'])
      expect(style(screen.getByLabelText(b)).flexShrink).toBeGreaterThan(0);
    await resize(tablet);
    expect(tile()).toBeOnTheScreen();
  });

  it('gives the name of a task two lines and the whole width while it is narrow for its text', async () => {
    const f = await narrow({ group: { key: 'name:w', task: 'nA/t1' } });
    await tell(f, job('t1', name));
    // The time is beside the name only where there is room for both.
    const beside = () =>
      row().parent!.parent!.children.some(
        (e) => typeof e !== 'string' && e.props.children === '刚刚',
      );
    expect(lines()).toBe(2);
    expect(beside()).toBe(false);
    expect(screen.getByText('刚刚')).toBeOnTheScreen();
    await resize(tablet);
    expect(lines()).toBe(1);
    expect(beside()).toBe(true);
    await resize(tablet, 1.3);
    expect(lines()).toBe(2);
  });

  it('says once why a task failed, and still when', async () => {
    const f = await narrow({ group: { key: 'name:w', task: 'nA/t1' } });
    await tell(f, task('t1', 'error', { title: name, last_error: '网络断开' }));
    const list = within(screen.getByTestId('list-pane'));
    expect(list.getAllByText('网络断开')).toHaveLength(1);
    expect(list.getByText('刚刚')).toBeOnTheScreen();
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
