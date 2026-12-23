import type {
  Event,
  PermissionDecisionResponse,
  Project,
  Task,
} from '@shared/types';
import { act, fireEvent, screen, within } from 'expo-router/testing-library';
import { ScrollView } from 'react-native';

import { RiftError } from '@/rift/client';
import { fakeAppState } from '@/test-utils/app-state';
import { dev, task } from '@/test-utils/fixtures';
import { later, listed, openApp, wait } from '@/test-utils/open-app';
import { colors } from '@/theme/tokens';

type App = Awaited<ReturnType<typeof openApp>>;

const ask: Event = {
  task_id: 't1',
  seq: 1,
  ts: '',
  type: 'permission_request',
  request_id: 'r1',
  tool: 'Bash',
  input: { command: 'go test ./...' },
};
const ask2: Event = { ...ask, task_id: 't2', request_id: 'r2' };
// riftd logs that the task waits right after the request.
const asked = (e: Event): Event[] => [
  e,
  {
    task_id: e.task_id,
    seq: e.seq + 1,
    ts: '',
    type: 'status',
    status: 'waiting',
  },
];
const project = (path: string, over: Partial<Project> = {}): Project => ({
  path,
  name: path.split('/').at(-1) ?? '',
  default_name: true,
  init_script: '',
  ...over,
});
const at = (minute: number) =>
  new Date(Date.UTC(2026, 11, 14, 8, minute)).toISOString();

const both = [dev('nA', 'mbp', true), dev('nB', 'box', true)];
const boxOff = [dev('nA', 'mbp', true), dev('nB', 'box', false)];

const tell = (f: App, device: string, ...tasks: Task[]) =>
  act(async () => {
    for (const task of tasks) f.emit(device, { kind: 'task', task });
  });

// Tasks t1, t2… in one folder, the first the newest.
const several = (n: number, over: Partial<Task> = {}) =>
  Array.from({ length: n }, (_, i) =>
    task(`t${i + 1}`, 'idle', { updated_at: at(59 - i), ...over }),
  );

const tap = (name: string) =>
  fireEvent.press(screen.getByRole('button', { name }));
const press = async (name: string) => {
  await wait();
  await tap(name);
};
const arrange = async (...choices: string[]) => {
  await fireEvent.press(screen.getByLabelText(/^分组和排序：/));
  for (const c of choices)
    await fireEvent.press(screen.getByRole('radio', { name: c }));
  await press('完成');
};

beforeEach(() => void jest.useFakeTimers());
afterEach(() => void jest.useRealTimers());

describe('what the list shows', () => {
  it('follows online devices only, and puts what waits for you first', async () => {
    const f = await openApp({ devices: boxOff });
    expect(f.client.events).toHaveBeenCalledTimes(1);
    expect(f.stream('nA')?.running).toBe(true);
    expect(f.stream('nB')).toBeUndefined();
    expect(screen.getByText(/还没有任务/)).toBeOnTheScreen();

    await tell(
      f,
      'nA',
      task('t1', 'waiting', { updated_at: at(1) }),
      task('t2', 'running', { updated_at: at(4) }),
      task('t3', 'error', {
        updated_at: at(3),
        last_error: 'OAuth token 已过期',
      }),
      task('t4', 'idle', { updated_at: at(2) }),
    );
    await act(async () => {
      for (const event of asked(ask)) f.emit('nA', { kind: 'event', event });
    });
    expect(screen.getByText('1 台设备在线 · 1 个等你处理')).toBeOnTheScreen();
    expect(listed()).toEqual([
      '# 等你处理',
      '任务 t1',
      '# w，mbp',
      '任务 t2',
      '任务 t3',
      '任务 t4',
    ]);
    expect(screen.getByText('想执行命令')).toBeOnTheScreen();
    expect(screen.getByText('运行 go test ./...')).toBeOnTheScreen();
    expect(screen.getByText('OAuth token 已过期')).toBeOnTheScreen();
    // The dot says that it runs, and the request that it waits.
    expect(screen.queryByText(/CC|等你批准/)).toBeNull();
  });

  it('leaves somebody else’s waiting task in its group, without buttons', async () => {
    const f = await openApp({
      prep: (f) => f.history('nA', 't1', asked(ask)),
    });
    await tell(
      f,
      'nA',
      task('t1', 'waiting', { created_by: 'u2', created_by_name: '小陈' }),
    );
    expect(listed()).toEqual(['# w', '任务 t1']);
    expect(screen.getByText('1 台设备在线')).toBeOnTheScreen();
    expect(screen.getByText('等小陈批准')).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: '批准' })).toBeNull();
    expect(f.stream('nA')?.loads).toEqual([]);
  });

  it('shows pinned tasks once, above the groups, the last one pinned first', async () => {
    const f = await openApp();
    await tell(
      f,
      'nA',
      task('t1', 'idle', { pinned_at: at(1) }),
      task('t2', 'idle', { pinned_at: at(2) }),
      task('t3', 'waiting', { pinned_at: at(3) }),
      task('t4', 'idle'),
    );
    expect(listed()).toEqual([
      '# 等你处理',
      '任务 t3',
      '# 置顶',
      '任务 t2',
      '任务 t1',
      '# w',
      '任务 t4',
    ]);
    // A project whose tasks are all on top has nothing to show under its name.
    await tell(f, 'nA', task('t4', 'idle', { pinned_at: at(4) }));
    expect(listed()).not.toContain('# w');
  });

  it('puts one project on two devices into one group and says where each task is', async () => {
    const repo = 'github.com/x/rift';
    const f = await openApp({
      devices: both,
      prep: (f) =>
        f.client.projects.mockImplementation(async (d) =>
          d === 'nA'
            ? [project('/src/rift', { repo })]
            : [project('/home/me/rift-server', { repo })],
        ),
    });
    await tell(
      f,
      'nA',
      task('t1', 'idle', { workdir: '/src/rift', updated_at: at(1) }),
      task('t2', 'idle', { workdir: '/src/web', updated_at: at(3) }),
    );
    await tell(
      f,
      'nB',
      task('t3', 'idle', {
        workdir: '/home/me/rift-server',
        updated_at: at(4),
      }),
    );
    expect(listed()).toEqual([
      '# rift-server，2 台设备',
      '任务 t3',
      '任务 t1',
      '# web，mbp',
      '任务 t2',
    ]);
    // Once in the filter, once per row of the shared group, and for mbp on the head of web.
    expect(screen.getAllByText('box')).toHaveLength(2);
    expect(screen.getAllByText('mbp')).toHaveLength(3);
  });

  it('keeps chats in a group of their own, before the projects', async () => {
    const f = await openApp({ devices: both });
    const chat = { chat: true, workdir: '/u/Rift/对话/c1' };
    await tell(f, 'nA', task('t1', 'idle', { updated_at: at(9) }));
    await tell(
      f,
      'nA',
      task('c1', 'idle', { ...chat, updated_at: at(1) }),
      task('c2', 'idle', { ...chat, updated_at: at(2) }),
    );
    expect(listed()).toEqual([
      '# 对话，mbp',
      '任务 c2',
      '任务 c1',
      '# w，mbp',
      '任务 t1',
    ]);
  });

  it('shows three tasks of a group, the rest when asked, and always one that runs', async () => {
    const f = await openApp();
    const [t1, t2, t3, t4, t5] = several(5);
    await tell(f, 'nA', t1, t2, t3, t4, { ...t5, status: 'running' });
    expect(listed()).toEqual([
      '# w',
      '任务 t1',
      '任务 t2',
      '任务 t3',
      '任务 t5',
    ]);
    await press('显示其余 1 个');
    expect(listed()).toHaveLength(6);
    await press('收起');
    expect(listed()).toHaveLength(5);
    await press('显示其余 1 个');
    await act(async () => {
      for (const task_id of ['t4', 't5'])
        f.emit('nA', { kind: 'removed', task_id });
    });
    expect(listed()).toHaveLength(4);
    expect(screen.queryByText('收起')).toBeNull();
  });

  it('says so when no device is online', async () => {
    await openApp({ devices: [dev('nA', 'mbp', false)] });
    expect(screen.getByText('0 台设备在线')).toBeOnTheScreen();
    expect(screen.getByText(/没有在线的设备/)).toBeOnTheScreen();
  });
});

describe('grouping and sorting', () => {
  it('groups by device, in the order of the devices', async () => {
    const f = await openApp({
      devices: [
        ...both,
        {
          ...dev('nC', 'nas', false),
          last_seen: new Date(Date.now() - 7_500_000).toISOString(),
        },
      ],
    });
    await tell(f, 'nB', task('t2', 'idle', { updated_at: at(9) }));
    await tell(f, 'nA', task('t1', 'idle', { updated_at: at(1) }));
    await arrange('按设备');
    expect(listed()).toEqual([
      '# box，在线',
      '任务 t2',
      '# mbp，在线',
      '任务 t1',
    ]);
    // Under its device a task says which project it is in.
    expect(screen.getAllByText('w')).toHaveLength(2);

    await f.setDevices([
      dev('nA', 'mbp', true),
      {
        ...dev('nB', 'box', false),
        last_seen: new Date(Date.now() - 7_500_000).toISOString(),
      },
    ]);
    expect(listed()[0]).toBe('# mbp，在线');
    expect(listed()[2]).toBe('# box，离线 · 2 小时前');
  });

  it('splits an ungrouped list by day, and by name it does not', async () => {
    const f = await openApp({ devices: both });
    const ago = (days: number) =>
      new Date(Date.now() - days * 86_400_000).toISOString();
    await tell(
      f,
      'nA',
      task('t2', 'idle', { updated_at: ago(0) }),
      task('t1', 'idle', { updated_at: ago(1) }),
      task('t3', 'idle', { updated_at: ago(9) }),
    );
    await arrange('不分组');
    expect(listed()).toEqual([
      '# 今天',
      '任务 t2',
      '# 昨天',
      '任务 t1',
      '# 更早',
      '任务 t3',
    ]);
    await arrange('名称');
    expect(listed()).toEqual(['任务 t1', '任务 t2', '任务 t3']);
  });

  it('sorts by when a task was created, and shows that time', async () => {
    const f = await openApp();
    await tell(
      f,
      'nA',
      task('t1', 'idle', {
        created_at: '2025-03-02T08:00:00Z',
        updated_at: at(9),
      }),
      task('t2', 'idle', {
        created_at: '2025-03-04T08:00:00Z',
        updated_at: at(1),
      }),
    );
    expect(listed()).toEqual(['# w', '任务 t1', '任务 t2']);
    await arrange('创建时间');
    expect(listed()).toEqual(['# w', '任务 t2', '任务 t1']);
    expect(screen.getByText(/3月4日/)).toBeOnTheScreen();
  });

  it('is the same after a restart, and so are the folded groups', async () => {
    const f = await openApp({ devices: both });
    await tell(f, 'nA', task('t1', 'idle'), task('t2', 'waiting'));
    await arrange('按设备', '名称');
    await press('mbp，在线');
    expect(listed()).toEqual(['# 等你处理', '任务 t2', '# mbp，在线']);
    await screen.unmount();

    const g = await openApp({ devices: both });
    await tell(g, 'nA', task('t1', 'idle'), task('t2', 'waiting'));
    expect(screen.getByText('按设备 · 名称 ▾')).toBeOnTheScreen();
    expect(screen.getByLabelText('mbp，在线')).not.toBeExpanded();
    expect(listed()).toEqual(['# 等你处理', '任务 t2', '# mbp，在线']);
    await press('mbp，在线');
    expect(listed()).toContain('任务 t1');
  });
});

describe('one device only', () => {
  const chips = () =>
    within(screen.getByLabelText('只看一台设备'))
      .getAllByRole('button')
      .map((b) => b.props.accessibilityLabel);

  it('is no choice when there is one that can have tasks', async () => {
    const phone = { ...dev('phone1', '手机', true), kind: 'phone' as const };
    await openApp({
      devices: [
        dev('nA', 'mbp', true),
        { ...phone, local: true },
        { ...phone, info: { ...phone.info, device_id: 'phone2' } },
      ],
    });
    expect(screen.getByText('1 台设备在线')).toBeOnTheScreen();
    expect(screen.queryByLabelText('只看一台设备')).toBeNull();
  });

  it('is in sight when the archive opens with it', async () => {
    const scrollTo = jest.spyOn(ScrollView.prototype, 'scrollTo');
    await openApp({ devices: both, url: '/archived?device=nA' });
    const at = (x: number) => ({ nativeEvent: { layout: { x, width: 80 } } });
    await fireEvent(screen.getByLabelText('box'), 'layout', at(60));
    expect(scrollTo).not.toHaveBeenCalled();
    await fireEvent(screen.getByLabelText('mbp'), 'layout', at(400));
    expect(scrollTo).toHaveBeenCalledWith({ x: 384, animated: false });
    // From here on the row is the user's own to move.
    await fireEvent(screen.getByLabelText('mbp'), 'layout', at(420));
    expect(scrollTo).toHaveBeenCalledTimes(1);
  });

  it('shows its tasks, says where else something waits, and is over after a restart', async () => {
    const f = await openApp({ devices: both });
    await tell(f, 'nA', task('t1', 'idle'));
    await tell(
      f,
      'nB',
      task('t2', 'waiting'),
      task('t3', 'waiting', { created_by: 'u2', created_by_name: '小陈' }),
    );
    expect(chips()).toEqual(['全部', 'box', 'mbp']);
    await press('mbp');
    expect(listed()).toEqual(['# w', '任务 t1']);
    expect(chips()).toEqual(['全部', 'box，1 个等你处理', 'mbp']);
    expect(screen.getByLabelText('mbp')).toBeSelected();
    await press('box，1 个等你处理');
    expect(chips()).toEqual(['全部', 'box', 'mbp']);
    await press('全部');
    expect(listed()).toHaveLength(5);
    await press('mbp');
    // A second tap lets go of it.
    await press('mbp');
    expect(listed()).toHaveLength(5);
    await press('mbp');
    await screen.unmount();

    await openApp({ devices: both });
    expect(screen.getByLabelText('全部')).toBeSelected();
  });

  it('starts a new task on it', async () => {
    const f = await openApp({ devices: both });
    await tell(f, 'nA', task('t1', 'idle'));
    await press('mbp');
    await fireEvent.press(screen.getByRole('link', { name: '新建' }));
    expect(screen).toHavePathnameWithParams('/new?device=nA');
    expect(f.client.projects).toHaveBeenLastCalledWith('nA');
  });

  it('goes back to all of them when it leaves the account', async () => {
    const f = await openApp({ devices: both });
    await tell(f, 'nB', task('t2', 'idle'));
    await press('mbp');
    expect(screen.getByText('这台设备上还没有任务。')).toBeOnTheScreen();
    await f.setDevices([dev('nB', 'box', true)]);
    expect(listed()).toEqual(['# w', '任务 t2']);
  });
});

describe('answering from the list', () => {
  it('loads the history of tasks waiting for you, so their request shows', async () => {
    const f = await openApp({ prep: (f) => f.history('nA', 't1', asked(ask)) });
    await tell(f, 'nA', task('t1', 'waiting'), task('t2', 'running'));
    expect(f.stream('nA')?.loads).toEqual(['t1']);
    expect(screen.getByText('运行 go test ./...')).toBeOnTheScreen();
    await tell(f, 'nA', task('t2', 'waiting'));
    expect(f.stream('nA')?.loads).toEqual(['t1', 't2']);
  });

  it('says why it cannot show a request, and gets it once the device answers again', async () => {
    const f = await openApp({
      prep: (f) => f.history('nA', 't1', new RiftError(502, '设备暂时连不上')),
    });
    await tell(f, 'nA', task('t1', 'waiting'));
    expect(screen.getByRole('alert')).toHaveTextContent(
      '没能加载要你处理的内容：设备暂时连不上',
    );
    f.history('nA', 't1', asked(ask));
    await act(async () => f.connection('nA', 'connecting'));
    expect(f.stream('nA')?.loads).toEqual(['t1']);
    await act(async () => f.connection('nA', 'up'));
    expect(f.stream('nA')?.loads).toEqual(['t1', 't1']);
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.getByText('运行 go test ./...')).toBeOnTheScreen();
  });

  it('takes no tap that was meant for what a new request pushed away', async () => {
    const f = await openApp({
      prep: (f) => {
        f.history('nA', 't1', asked(ask));
        f.history('nA', 't2', asked(ask2));
      },
    });
    const allow = (i: number) =>
      fireEvent.press(screen.getAllByRole('button', { name: '批准' })[i]);
    await tell(f, 'nA', task('t1', 'waiting', { updated_at: at(1) }));
    await wait();
    await tell(f, 'nA', task('t2', 'waiting', { updated_at: at(2) }));
    expect(listed()).toEqual(['# 等你处理', '任务 t2', '任务 t1']);
    await allow(0);
    await allow(1);
    expect(f.client.respond).not.toHaveBeenCalled();
    await wait();
    await allow(1);
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r1', {
      decision: 'allow',
    });
  });

  it('does not answer the next request with a second tap on the last one', async () => {
    const f = await openApp({ prep: (f) => f.history('nA', 't1', asked(ask)) });
    await tell(f, 'nA', task('t1', 'waiting'));
    await press('批准');
    await act(async () => {
      f.emit('nA', {
        kind: 'event',
        event: { ...ask, seq: 3, type: 'permission_resolved' },
      });
      f.emit('nA', {
        kind: 'event',
        event: { ...ask, seq: 4, request_id: 'r3' },
      });
    });
    await tap('批准');
    expect(f.client.respond).toHaveBeenCalledTimes(1);
    await press('批准');
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't1', 'r3', {
      decision: 'allow',
    });
  });

  it('sends one answer at a time', async () => {
    const f = await openApp({ prep: (f) => f.history('nA', 't1', asked(ask)) });
    const reply = later<PermissionDecisionResponse>();
    f.client.respond.mockReturnValueOnce(reply.answer);
    await tell(f, 'nA', task('t1', 'waiting'));
    await press('批准');
    for (const name of ['批准', '拒绝'])
      expect(screen.getByRole('button', { name })).toBeDisabled();
    await reply.done({ decision: 'allow', reason: 'user' });
    expect(screen.getByRole('button', { name: '批准' })).toBeEnabled();
  });

  it('answers a permission request', async () => {
    const f = await openApp({ prep: (f) => f.history('nA', 't1', asked(ask)) });
    await tell(f, 'nA', task('t1', 'waiting'));
    await press('拒绝');
    expect(f.client.respond).toHaveBeenCalledWith('nA', 't1', 'r1', {
      decision: 'deny',
    });
  });

  it('shows why an answer was not accepted', async () => {
    const f = await openApp({ prep: (f) => f.history('nA', 't1', asked(ask)) });
    f.client.respond.mockRejectedValueOnce(
      new RiftError(409, '这个请求已经在其他设备上处理过了'),
    );
    await tell(f, 'nA', task('t1', 'waiting'));
    await press('批准');
    expect(screen.getByRole('alert')).toHaveTextContent(
      '这个请求已经在其他设备上处理过了',
    );
    // It stays with its task when another comes in above.
    await tell(
      f,
      'nA',
      task('t2', 'waiting', {
        updated_at: new Date(Date.now() + 1_000).toISOString(),
      }),
    );
    expect(
      screen
        .getAllByText(/^任务 t\d$|处理过了/)
        .map((n) => String(n.props.children)),
    ).toEqual(['任务 t2', '任务 t1', '这个请求已经在其他设备上处理过了']);
  });
});

it('draws no row again while a reply streams in', async () => {
  const f = await openApp({ prep: (f) => f.history('nA', 't2', asked(ask2)) });
  await tell(f, 'nA', task('t1', 'running'), task('t2', 'waiting'));
  const rows = () => [
    screen.getByText('任务 t1').props,
    screen.getByRole('button', { name: '批准' }).props,
  ];
  const [t1, allow] = rows();
  await act(async () =>
    f.emit('nA', {
      kind: 'event',
      event: {
        task_id: 't1',
        seq: 1,
        ts: '',
        type: 'text_delta',
        text: '我先',
      },
    }),
  );
  const [sameT1, sameAllow] = rows();
  expect(sameT1 === t1).toBe(true);
  expect(sameAllow === allow).toBe(true);
});

describe('devices that come and go', () => {
  it('shows the names projects got elsewhere when the app comes back', async () => {
    const app = fakeAppState();
    const f = await openApp();
    await tell(f, 'nA', task('t1', 'idle'));
    expect(listed()).toEqual(['# w', '任务 t1']);
    f.client.projects.mockResolvedValue([project('/w', { name: 'Rift 仓库' })]);
    await app.set('background');
    await app.set('active');
    expect(listed()).toEqual(['# Rift 仓库', '任务 t1']);
    f.client.projects.mockRejectedValue(new Error('连不上'));
    await app.set('active');
    expect(listed()).toEqual(['# Rift 仓库', '任务 t1']);
    app.restore();
  });

  it('keeps the tasks of one that went offline, with nothing to answer', async () => {
    const f = await openApp({
      devices: both,
      prep: (f) => f.history('nA', 't1', asked(ask)),
    });
    await tell(f, 'nA', task('t1', 'waiting'), task('t2', 'running'));
    expect(screen.getByText('任务 t1')).toHaveStyle({
      color: colors.light.text,
    });
    await f.setDevices([dev('nA', 'mbp', false), dev('nB', 'box', true)]);
    expect(f.stream('nA')?.running).toBe(false);
    expect(listed()).toEqual(['# w，mbp', '任务 t1', '任务 t2']);
    expect(screen.getByText('1 台设备在线')).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: '批准' })).toBeNull();
    expect(screen.queryByText(/等你批准|CC/)).toBeNull();
    for (const title of ['任务 t1', '任务 t2'])
      expect(screen.getByText(title)).toHaveStyle({
        color: colors.light.textTertiary,
      });
    // In the filter and on the head of the group.
    expect(screen.getAllByLabelText('mbp，离线')).toHaveLength(2);
    expect(screen.getByText('任务 t1').props.accessibilityHint).toBe(
      '设备离线',
    );
  });

  it('closes streams in the background and catches up when back, saying so meanwhile', async () => {
    const app = fakeAppState();
    const f = await openApp();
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
    const f = await openApp();
    await f.setDevices([dev('nA', 'mbp', false)]);
    expect(screen.getByText('0 台设备在线')).toBeOnTheScreen();
    expect(f.stream('nA')?.running).toBe(false);

    await f.setDevices([dev('nA', 'mbp', true)]);
    expect(f.stream('nA')?.running).toBe(true);
    expect(f.stream('nA')?.resumed).toBe(1);
    expect(f.client.events).toHaveBeenCalledTimes(1);
  });

  it('keeps devices online for a moment after returning while the network reconnects', async () => {
    const app = fakeAppState();
    const f = await openApp();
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
});
