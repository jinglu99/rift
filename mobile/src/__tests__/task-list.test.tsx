import type {
  Event,
  PermissionDecisionResponse,
  Project,
  Task,
} from '@shared/types';
import { act, fireEvent, screen, within } from 'expo-router/testing-library';
import { BackHandler } from 'react-native';

import { RiftError } from '@/rift/client';
import { forgetKept } from '@/rift/kept';
import { fakeAppState } from '@/test-utils/app-state';
import { dev, task } from '@/test-utils/fixtures';
import {
  enter,
  later,
  listed,
  openApp,
  overview,
  wait,
} from '@/test-utils/open-app';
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
// The devices the list can be narrowed to, as the sheet names them.
const devices = async () => {
  await fireEvent.press(screen.getByLabelText(/^只看一台设备：/));
  const names = screen
    .getAllByRole('radio')
    .map((r) => String(r.props.accessibilityLabel));
  await press('关闭弹窗');
  return names;
};
const only = async (name: string) => {
  await fireEvent.press(screen.getByLabelText(/^只看一台设备：/));
  await fireEvent.press(screen.getByRole('radio', { name }));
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
    expect(listed()).toEqual([
      '# 1 件事等你',
      '任务 t1',
      '# 最近',
      '任务 t2',
      '# 项目',
      '> w，mbp，4 个任务，有任务等你处理',
    ]);
    expect(screen.getByText('w，在 mbp 上，想执行命令')).toBeOnTheScreen();
    expect(screen.getByText('go test ./...')).toBeOnTheScreen();
    await enter('w');
    expect(listed()).toEqual([
      '# w',
      '任务 t2',
      '任务 t3',
      '任务 t4',
      '任务 t1',
    ]);
    expect(screen.getByText('OAuth token 已过期')).toBeOnTheScreen();
    // The ring says that it runs, and the request that it waits.
    expect(screen.getAllByLabelText('运行中')).toHaveLength(1);
    expect(screen.queryByText(/运行中|等你批准/)).toBeNull();
  });

  it('says that something still runs in the background after a turn ended', async () => {
    const f = await openApp({ devices: both });
    const left = (n?: number) =>
      task('t1', 'idle', {
        updated_at: at(1),
        pinned_at: at(1),
        ...(n === undefined ? {} : { background_running: n }),
      });
    await tell(f, 'nA', left(1), task('t2', 'idle', { updated_at: at(2) }));
    const group = () => listed().find((l) => l.startsWith('> w'));
    expect(group()).toContain('有任务在跑');
    // On the card at the top and on the project.
    expect(screen.getAllByLabelText('运行中')).toHaveLength(2);
    expect(screen.getAllByText(/后台运行中/)).toHaveLength(1);
    await enter('w');
    expect(screen.getAllByLabelText('运行中')).toHaveLength(1);
    expect(screen.getAllByText(/后台运行中/)).toHaveLength(1);

    await tell(f, 'nA', left());
    expect(screen.queryByLabelText('运行中')).toBeNull();
    expect(screen.queryByText(/后台运行中/)).toBeNull();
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
    expect(listed()).toEqual(['# 项目', '> w，1 个任务']);
    await enter('w');
    expect(screen.getByText('等小陈批准')).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: '批准' })).toBeNull();
    expect(f.stream('nA')?.loads).toEqual([]);
  });

  it('puts what is going on, what has just ended and what was pinned above the projects, each once and by time', async () => {
    const f = await openApp();
    const ago = (minutes: number) =>
      new Date(Date.now() - minutes * 60_000).toISOString();
    await tell(
      f,
      'nA',
      task('t1', 'idle', { updated_at: ago(600), pinned_at: at(1) }),
      task('t2', 'running', { pinned_at: at(2) }),
      task('t3', 'waiting', { pinned_at: at(3) }),
      task('t4', 'idle', { updated_at: ago(90) }),
      task('t5', 'error', { updated_at: ago(20) }),
      task('t6', 'idle', { updated_at: ago(130) }),
      task('t7', 'idle', { updated_at: ago(60), pinned_at: at(4) }),
    );
    const top = () => listed().slice(0, listed().indexOf('# 项目'));
    expect(top()).toEqual([
      '# 1 件事等你',
      '任务 t3',
      '# 最近',
      '任务 t2',
      '任务 t5',
      '任务 t7',
      '任务 t4',
      // One that was pinned is not left to 更多.
      '任务 t1',
    ]);
    // Two hours after it ended one leaves by itself; what was pinned stays.
    await wait(31 * 60_000);
    expect(top().slice(2)).toEqual([
      '# 最近',
      '任务 t2',
      '任务 t5',
      '任务 t7',
      '任务 t1',
    ]);
    // A project still has all of its tasks inside.
    await enter('w');
    expect(listed()).toHaveLength(8);
  });

  it('shows four at the top, and the others on a page of their own', async () => {
    const f = await openApp();
    const some = (n: number) =>
      Array.from({ length: n }, (_, i) =>
        task(`t${i + 1}`, 'idle', {
          updated_at: new Date(Date.now() - (i + 1) * 60_000).toISOString(),
        }),
      );
    const top = () => listed().slice(0, listed().indexOf('# 项目'));
    await tell(f, 'nA', ...some(4));
    expect(top()).toHaveLength(5);
    expect(screen.queryByText('更多')).toBeNull();
    await tell(f, 'nA', ...some(6));
    expect(top()).toEqual([
      '# 最近',
      '任务 t1',
      '任务 t2',
      '任务 t3',
      '任务 t4',
    ]);
    await tap('更多，还有 2 个');
    expect(listed()).toEqual(['# 最近', ...some(6).map((t) => t.title)]);
    // It says of each which project it is in, and new ones start as from the first page.
    expect(screen.getAllByText('w')).toHaveLength(6);
    expect(screen.getByText('让 Agent 做点什么')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('任务 t6'));
    await fireEvent.press(screen.getByLabelText('返回'));
    expect(screen.getByText('任务 t5')).toBeOnTheScreen();
    await fireEvent.press(screen.getByLabelText('返回全部项目'));
    expect(top()).toHaveLength(5);
    // With nothing left on it the page leads back by itself.
    await tap('更多，还有 2 个');
    await wait(3 * 60 * 60_000);
    expect(listed()).toEqual(['# 项目', '> w，6 个任务']);
  });

  it('leads to the others from the right end of the line above, also with something to put aside', async () => {
    const f = await openApp();
    const all = [1, 2, 3, 4, 5].map((n) => task(`t${n}`, 'running'));
    await tell(f, 'nA', ...all);
    await wait(60_000);
    const more = () => screen.getByLabelText('更多，还有 1 个');
    expect(within(more()).queryByLabelText('还没看过')).toBeNull();
    await tell(
      f,
      'nA',
      ...all.map((t) => ({
        ...t,
        status: 'idle' as const,
        updated_at: new Date().toISOString(),
      })),
    );
    // What is not shown has news too.
    expect(within(more()).getByLabelText('还没看过')).toBeOnTheScreen();
    expect(
      screen.getAllByText(/^(全部看过|更多)$/).map((t) => t.props.children),
    ).toEqual(['全部看过', '更多']);
    await tap('全部看过');
    expect(within(more()).queryByLabelText('还没看过')).toBeNull();
  });

  it('puts what ended while another runs before that, and what ended earlier after it', async () => {
    const f = await openApp();
    const ago = (minutes: number) =>
      new Date(Date.now() - minutes * 60_000).toISOString();
    const top = () => listed().slice(1, listed().indexOf('# 项目'));
    await tell(
      f,
      'nA',
      task('early', 'idle', { updated_at: ago(30) }),
      task('long', 'running', { updated_at: ago(20) }),
      task('short', 'running', { updated_at: ago(10) }),
    );
    expect(top()).toEqual(['任务 short', '任务 long', '任务 early']);
    await tell(f, 'nA', task('short', 'idle', { updated_at: ago(5) }));
    // The long one goes on, and with every step it was changed last; also when it had to ask.
    await tell(f, 'nA', task('long', 'waiting', { updated_at: ago(4) }));
    await tell(f, 'nA', task('long', 'running', { updated_at: ago(0) }));
    expect(top()).toEqual(['任务 short', '任务 long', '任务 early']);
    // Looked at, it stays where it is.
    await fireEvent.press(screen.getAllByText('任务 short')[0]);
    await fireEvent.press(screen.getByLabelText('返回'));
    expect(top()).toEqual(['任务 short', '任务 long', '任务 early']);
    // Once the long one ends it is the last that did.
    await tell(f, 'nA', task('long', 'idle', { updated_at: ago(0) }));
    expect(top()).toEqual(['任务 long', '任务 short', '任务 early']);
  });

  it('goes by when the user last sent something or a turn last ended, everywhere', async () => {
    const f = await openApp();
    await wait(60 * 60_000);
    const ago = (minutes: number) =>
      new Date(Date.now() - minutes * 60_000).toISOString();
    const own = (id: string, status: Task['status'], minutes: number) =>
      task(id, status, {
        workdir: `/code/${id}`,
        // Every step of one that runs changes it.
        updated_at: ago(status === 'running' ? 0 : minutes),
        active_at: ago(minutes),
      });
    const order = (...ids: string[]) =>
      expect(listed()).toEqual([
        '# 最近',
        ...ids.map((id) => `任务 ${id}`),
        '# 项目',
        ...ids.map((id) => expect.stringContaining(`> ${id}，`)),
      ]);
    await tell(f, 'nA', own('old', 'idle', 30), own('long', 'running', 20));
    order('long', 'old');
    // It ends while the long one runs. That the old one was not looked at yet does not put it first.
    await tell(f, 'nA', own('short', 'running', 10));
    await tell(f, 'nA', own('short', 'idle', 5));
    order('short', 'long', 'old');
    expect(screen.getAllByLabelText('还没看过')).toHaveLength(4);
    await tell(f, 'nA', own('new', 'running', 3));
    order('new', 'short', 'long', 'old');
    // Another message to the long one while it runs.
    await act(async () =>
      f.emit('nA', {
        kind: 'event',
        event: { task_id: 'long', seq: 9, ts: ago(1), type: 'user_message' },
      }),
    );
    order('long', 'new', 'short', 'old');
  });

  it('keeps to that order inside a project', async () => {
    const f = await openApp();
    await tell(
      f,
      'nA',
      task('t1', 'running', { updated_at: at(9), active_at: at(1) }),
      task('t2', 'idle', { updated_at: at(3), active_at: at(3) }),
    );
    await enter('w');
    expect(listed()).toEqual(['# w', '任务 t2', '任务 t1']);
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
      '# 项目',
      '> rift-server，2 台设备，2 个任务',
      '> web，mbp，1 个任务',
    ]);
    await enter('rift-server');
    expect(listed()).toEqual(['# rift-server', '任务 t3', '任务 t1']);
    expect(screen.getByText('2 个任务，2 台设备')).toBeOnTheScreen();
    for (const name of ['box', 'mbp'])
      expect(screen.getByText(name)).toBeOnTheScreen();
    await enter('web');
    expect(screen.getByText('1 个任务，mbp')).toBeOnTheScreen();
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
      '> 对话，mbp，2 个任务',
      '# 项目',
      '> w，mbp，1 个任务',
    ]);
    await enter('对话');
    expect(listed()).toEqual(['# 对话', '任务 c2', '任务 c1']);
  });

  it('shows the newest task of a project, and all of them inside', async () => {
    const f = await openApp();
    await tell(f, 'nA', ...several(5));
    expect(listed()).toEqual(['# 项目', '> w，5 个任务']);
    expect(screen.getByText('任务 t1')).toBeOnTheScreen();
    expect(screen.queryByText('任务 t2')).toBeNull();
    await enter('w');
    expect(listed()).toHaveLength(6);
    await fireEvent.press(screen.getByLabelText('返回全部项目'));
    expect(listed()).toEqual(['# 项目', '> w，5 个任务']);
  });

  it('says on a project what became of its newest task', async () => {
    const f = await openApp();
    await tell(
      f,
      'nA',
      task('t1', 'error', {
        last_error: '没有登录',
        updated_at: at(1),
      }),
    );
    expect(screen.getByText('出错')).toBeOnTheScreen();
    await tell(f, 'nA', task('t1', 'running'));
    expect(screen.queryByText('出错')).toBeNull();
    expect(listed()).toContain('> w，1 个任务，有任务在跑');
  });

  describe('what ended while nobody looked', () => {
    const ago = (minutes: number) =>
      new Date(Date.now() - minutes * 60_000).toISOString();
    const top = () => listed().slice(0, listed().indexOf('# 项目'));
    const marks = () => screen.queryAllByLabelText('还没看过').length;
    const hours = (n: number) => wait(n * 60 * 60_000);

    // t1 runs, and comes to its end once the test says so.
    const running = async () => {
      const f = await openApp();
      await tell(f, 'nA', task('t1', 'running'), task('t2', 'idle'));
      return {
        ...f,
        end: (over: Partial<Task> = {}) =>
          tell(f, 'nA', task('t1', 'idle', { updated_at: ago(0), ...over })),
      };
    };

    it('stays, marked, until it was looked at and then left alone for a while', async () => {
      const f = await running();
      await wait(60_000);
      await f.end();
      // On its card and on its project.
      expect(marks()).toBe(2);
      await hours(30);
      expect(top()).toEqual(['# 最近', '任务 t1']);
      expect(listed()).toContain('> w，2 个任务，有没看过的');

      await fireEvent.press(screen.getAllByText('任务 t1')[0]);
      expect(screen).toHavePathname('/task/nA/t1');
      await fireEvent.press(screen.getByLabelText('返回'));
      expect(marks()).toBe(0);
      expect(top()).toEqual(['# 最近', '任务 t1']);
      await hours(1);
      // Opened again, it has its time again.
      await fireEvent.press(screen.getAllByText('任务 t1')[0]);
      await fireEvent.press(screen.getByLabelText('返回'));
      await hours(1.5);
      expect(top()).toEqual(['# 最近', '任务 t1']);
      await hours(1);
      expect(top()).toEqual([]);
    });

    it('leaves after the time chosen in the settings, at once when that has passed', async () => {
      const f = await running();
      await wait(60_000);
      await f.end();
      await fireEvent.press(screen.getAllByText('任务 t1')[0]);
      await fireEvent.press(screen.getByLabelText('返回'));
      const choose = async (time: string) => {
        await fireEvent.press(screen.getByLabelText('设置'));
        await fireEvent.press(screen.getByRole('link', { name: '通用' }));
        await fireEvent.press(
          screen.getByRole('button', { name: /^“最近”保留多久/ }),
        );
        await fireEvent.press(screen.getByRole('radio', { name: time }));
        await fireEvent.press(screen.getByLabelText('返回'));
        await fireEvent.press(screen.getByLabelText('返回'));
      };
      await choose('1 天');
      await hours(20);
      expect(top()).toContain('任务 t1');
      await choose('8 小时');
      expect(top()).toEqual([]);
    });

    it('is not marked once it was looked at on another device', async () => {
      const f = await running();
      await wait(60_000);
      const ended = ago(0);
      await f.end({ updated_at: ended });
      expect(marks()).toBe(2);
      await f.end({ updated_at: ended, seen_at: ended, opened_at: ended });
      expect(marks()).toBe(0);
      expect(f.client.setSeen).not.toHaveBeenCalled();
      await hours(1.5);
      expect(top()).toContain('任务 t1');
      await hours(1);
      expect(top()).toEqual([]);
    });

    it('is told to its device when it is looked at here, or once the device is back', async () => {
      const f = await running();
      await wait(60_000);
      const ended = ago(0);
      await f.end({ updated_at: ended });
      const look = async () => {
        await fireEvent.press(screen.getAllByText('任务 t1')[0]);
        await fireEvent.press(screen.getByLabelText('返回'));
      };
      await f.setDevices([dev('nA', 'mbp', false)]);
      await look();
      expect(marks()).toBe(0);
      expect(f.client.setSeen).not.toHaveBeenCalled();
      await f.setDevices([dev('nA', 'mbp', true)]);
      expect(f.client.setSeen).toHaveBeenCalledWith('nA', 't1', {
        seen_at: ended,
        opened_at: expect.any(String),
      });
      // An older riftd has no such route: it is not asked over and over.
      f.client.setSeen.mockRejectedValue(new RiftError(404, '太旧'));
      f.client.setSeen.mockClear();
      await look();
      expect(marks()).toBe(0);
      const asked = f.client.setSeen.mock.calls.length;
      expect(asked).toBeGreaterThan(0);
      await tell(f, 'nA', task('t3', 'idle'));
      await wait(60_000);
      expect(f.client.setSeen).toHaveBeenCalledTimes(asked);
    });

    it('is not what ended before the eyes of the user, but what did with the app put away', async () => {
      const app = fakeAppState();
      const f = await running();
      await fireEvent.press(screen.getAllByText('任务 t1')[0]);
      await wait(60_000);
      await f.end();
      await fireEvent.press(screen.getByLabelText('返回'));
      expect(marks()).toBe(0);

      await tell(f, 'nA', task('t1', 'running'));
      await fireEvent.press(screen.getAllByText('任务 t1')[0]);
      await app.set('background');
      await wait(60_000);
      await f.end();
      await screen.unmount();
      forgetKept();
      const g = await openApp();
      await tell(g, 'nA', task('t1', 'idle', { updated_at: ago(0) }));
      expect(marks()).toBe(2);
      app.restore();
      // It starts the app twice, which takes a slow machine a while.
    }, 20_000);

    it('is nothing from before this was kept, nor what others started or the user renamed', async () => {
      const f = await openApp();
      await tell(f, 'nA', task('t1', 'idle', { updated_at: ago(300) }));
      await wait(60_000);
      await tell(
        f,
        'nA',
        task('t2', 'idle', {
          updated_at: ago(0),
          created_by: 'u2',
          created_by_name: '小陈',
        }),
      );
      expect(marks()).toBe(0);
      await enter('w');
      await fireEvent(screen.getByText('任务 t1'), 'longPress');
      await press('重命名');
      await fireEvent.changeText(screen.getByLabelText('任务名称'), '新名字');
      await press('保存');
      await tell(
        f,
        'nA',
        task('t1', 'idle', { title: '新名字', updated_at: ago(0) }),
      );
      expect(marks()).toBe(0);
    });

    it('can all be put aside at once', async () => {
      const f = await openApp();
      await wait(60_000);
      await tell(f, 'nA', task('t1', 'idle', { updated_at: ago(0) }));
      expect(screen.queryByText('全部看过')).toBeNull();
      await tell(f, 'nA', task('t2', 'error', { updated_at: ago(0) }));
      await hours(3);
      expect(top()).toHaveLength(3);
      await press('全部看过');
      expect(marks()).toBe(0);
      expect(top()).toEqual([]);
    });

    it('is kept for the next start, and not for the next account', async () => {
      const f = await openApp();
      await wait(60_000);
      const t1 = task('t1', 'idle', { updated_at: ago(0) });
      await tell(f, 'nA', t1);
      await screen.unmount();
      forgetKept();
      const g = await openApp();
      await tell(g, 'nA', t1);
      expect(marks()).toBe(2);
      await screen.unmount();
      forgetKept();
      const h = await openApp({ user: 'u2' });
      await tell(h, 'nA', t1);
      expect(marks()).toBe(0);
    });
  });

  it('leads out of a project with Back, and when its last task has gone', async () => {
    const back: Parameters<typeof BackHandler.addEventListener>[1][] = [];
    const spy = jest
      .spyOn(BackHandler, 'addEventListener')
      .mockImplementation((_, handler) => {
        back.push(handler);
        return { remove: () => void back.splice(back.indexOf(handler), 1) };
      });
    const f = await openApp();
    await tell(f, 'nA', task('t1', 'idle', { updated_at: at(1) }));
    const before = back.length;
    await enter('w');
    expect(back).toHaveLength(before + 1);
    await act(async () => void back.at(-1)?.({} as never));
    expect(listed()).toEqual(['# 项目', '> w，1 个任务']);
    // Back is the system's again.
    expect(back).toHaveLength(before);
    await enter('w');
    await act(async () => f.emit('nA', { kind: 'removed', task_id: 't1' }));
    expect(screen.queryByLabelText('返回全部项目')).toBeNull();
    expect(screen.getByText(/还没有任务/)).toBeOnTheScreen();
    spy.mockRestore();
  });

  it('stays in a project that goes by another name now', async () => {
    const app = fakeAppState();
    const f = await openApp();
    await tell(f, 'nA', task('t1', 'idle'));
    await enter('w');
    f.client.projects.mockResolvedValue([
      project('/w', { name: 'Rift 仓库', repo: 'github.com/x/rift' }),
    ]);
    await app.set('background');
    await app.set('active');
    expect(listed()).toEqual(['# Rift 仓库', '任务 t1']);
    app.restore();
  });

  it('starts a new task in the project that is open', async () => {
    const f = await openApp({
      devices: both,
      prep: (f) =>
        f.client.projects.mockResolvedValue([project('/w'), project('/x')]),
    });
    await tell(f, 'nB', task('t1', 'idle', { workdir: '/x' }));
    await enter('x');
    expect(screen.getByText('在 x 里做点什么')).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('link', { name: '新建' }));
    expect(screen).toHavePathnameWithParams('/new?device=nB&dir=%2Fx');
    expect(screen.getByLabelText('设备：box')).toBeOnTheScreen();
    expect(screen.getByLabelText('项目：x')).toBeOnTheScreen();
  });

  it('says so when no device is online', async () => {
    await openApp({ devices: [dev('nA', 'mbp', false)] });
    expect(screen.getByText('没有设备在线')).toBeOnTheScreen();
    expect(screen.getByText(/没有在线的设备/)).toBeOnTheScreen();
  });

  it('says how to begin when the account has no computer', async () => {
    const f = await openApp({ devices: [] });
    expect(listed()).toEqual(['# 先接上一台电脑']);
    expect(screen.getByText('登录名是 jinglu')).toBeOnTheScreen();
    await f.setDevices([dev('nA', 'mbp', true)]);
    expect(screen.queryByText('先接上一台电脑')).toBeNull();
    expect(screen.getByText(/还没有任务/)).toBeOnTheScreen();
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
    expect(listed()).toEqual(['# 设备', '> box，1 个任务', '> mbp，1 个任务']);
    // Under its device a task says which project it is in.
    await enter('box');
    expect(screen.getByText('w')).toBeOnTheScreen();
    await overview();

    await f.setDevices([
      dev('nA', 'mbp', true),
      {
        ...dev('nB', 'box', false),
        last_seen: new Date(Date.now() - 7_500_000).toISOString(),
      },
    ]);
    expect(listed()).toEqual([
      '# 设备',
      '> mbp，1 个任务',
      '> box，离线，1 个任务',
    ]);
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

  it('shows a pinned task of an ungrouped list on top only', async () => {
    const f = await openApp();
    await tell(
      f,
      'nA',
      task('t1', 'idle', {
        pinned_at: at(1),
        updated_at: new Date().toISOString(),
      }),
      task('t2', 'idle', { updated_at: '2025-01-01T00:00:00Z' }),
    );
    await arrange('不分组');
    expect(listed()).toEqual(['# 置顶', '任务 t1', '# 更早', '任务 t2']);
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
    await enter('w');
    expect(listed()).toEqual(['# w', '任务 t1', '任务 t2']);
    await overview();
    await arrange('创建时间');
    await enter('w');
    expect(listed()).toEqual(['# w', '任务 t2', '任务 t1']);
    expect(screen.getByText(/3月4日/)).toBeOnTheScreen();
  });

  it('is the same after a restart', async () => {
    const f = await openApp({ devices: both });
    await tell(f, 'nA', task('t1', 'idle', { updated_at: at(1) }));
    await arrange('按设备', '名称');
    await screen.unmount();
    forgetKept();

    const g = await openApp({ devices: both });
    await tell(g, 'nA', task('t1', 'idle', { updated_at: at(1) }));
    expect(
      screen.getByLabelText('分组和排序：按设备 · 名称'),
    ).toBeOnTheScreen();
    expect(listed()).toEqual(['# 设备', '> mbp，1 个任务']);
  });
});

describe('one device only', () => {
  it('is no choice when there is one that can have tasks', async () => {
    const phone = { ...dev('phone1', '手机', true), kind: 'phone' as const };
    await openApp({
      devices: [
        dev('nA', 'mbp', true),
        { ...phone, local: true },
        { ...phone, info: { ...phone.info, device_id: 'phone2' } },
      ],
    });
    expect(screen.getByText(/还没有任务/)).toBeOnTheScreen();
    expect(screen.queryByLabelText(/^只看一台设备/)).toBeNull();
  });

  it('is chosen already when the archive opens with it', async () => {
    await openApp({ devices: both, url: '/archived?device=nA' });
    expect(screen.getByText('mbp')).toBeOnTheScreen();
    expect(screen.getByLabelText('只看一台设备：mbp')).toBeOnTheScreen();
  });

  it('shows its tasks, says where else something waits, and is over after a restart', async () => {
    const f = await openApp({ devices: both });
    await tell(f, 'nA', task('t1', 'idle', { updated_at: at(1) }));
    await tell(
      f,
      'nB',
      task('t2', 'waiting'),
      task('t3', 'waiting', { created_by: 'u2', created_by_name: '小陈' }),
    );
    expect(await devices()).toEqual(['全部设备', 'box，1 个等你处理', 'mbp']);
    expect(screen.queryByText(/别处有/)).toBeNull();
    await only('mbp');
    expect(listed()).toEqual(['# 项目', '> w，1 个任务']);
    expect(screen.getByText('mbp，别处有 1 个等你')).toBeOnTheScreen();
    await only('box，1 个等你处理');
    expect(screen.queryByText(/别处有/)).toBeNull();
    await only('全部设备');
    expect(listed()).toEqual([
      '# 1 件事等你',
      '任务 t2',
      '# 项目',
      '> w，2 台设备，3 个任务，有任务等你处理',
    ]);
    await only('mbp');
    await screen.unmount();
    // Closing the app ends its process.
    forgetKept();

    await openApp({ devices: both });
    expect(screen.getByLabelText('只看一台设备：全部设备')).toBeOnTheScreen();
  });

  it('starts a new task on it', async () => {
    const f = await openApp({ devices: both });
    await tell(f, 'nA', task('t1', 'idle'));
    await only('mbp');
    await fireEvent.press(screen.getByRole('link', { name: '新建' }));
    expect(screen).toHavePathnameWithParams('/new?device=nA');
    expect(f.client.projects).toHaveBeenLastCalledWith('nA');
  });

  it('goes back to all of them when it leaves the account', async () => {
    const f = await openApp({ devices: both });
    await tell(f, 'nB', task('t2', 'idle', { updated_at: at(1) }));
    await only('mbp');
    expect(screen.getByText('这台设备上还没有任务。')).toBeOnTheScreen();
    await f.setDevices([dev('nB', 'box', true)]);
    expect(listed()).toEqual(['# 项目', '> w，1 个任务']);
  });
});

describe('answering from the list', () => {
  it('loads the history of tasks waiting for you, so their request shows', async () => {
    const f = await openApp({ prep: (f) => f.history('nA', 't1', asked(ask)) });
    await tell(f, 'nA', task('t1', 'waiting'), task('t2', 'running'));
    expect(f.stream('nA')?.loads).toEqual(['t1']);
    expect(screen.getByText('go test ./...')).toBeOnTheScreen();
    await tell(f, 'nA', task('t2', 'waiting'));
    expect(f.stream('nA')?.loads).toEqual(['t1', 't2']);
  });

  it('loads older pages until a waiting request on an older page shows', async () => {
    const filler = Array.from({ length: 100 }, (_, i) => ({
      task_id: 't1',
      seq: i + 3,
      ts: '',
      type: 'assistant_text' as const,
      text: `答 ${i}`,
    }));
    const f = await openApp({
      prep: (f) => f.history('nA', 't1', [...asked(ask), ...filler]),
    });
    await tell(f, 'nA', task('t1', 'waiting'));
    await wait();
    expect(f.stream('nA')?.earlier).toEqual(['t1@3']);
    expect(screen.getByText('go test ./...')).toBeOnTheScreen();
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
    expect(screen.getByText('go test ./...')).toBeOnTheScreen();
  });

  it('takes no tap that was meant for what a new request pushed away', async () => {
    const f = await openApp({
      prep: (f) => {
        f.history('nA', 't1', asked(ask));
        f.history('nA', 't2', asked(ask2));
      },
    });
    await tell(f, 'nA', task('t1', 'waiting', { updated_at: at(1) }));
    await wait();
    await tell(f, 'nA', task('t2', 'waiting', { updated_at: at(2) }));
    expect(listed().slice(0, 3)).toEqual([
      '# 2 件事等你',
      '任务 t2',
      '任务 t1',
    ]);
    await tap('批准');
    expect(f.client.respond).not.toHaveBeenCalled();
    await press('批准');
    expect(f.client.respond).toHaveBeenLastCalledWith('nA', 't2', 'r2', {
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
    // It is not said of another that comes in above.
    await tell(
      f,
      'nA',
      task('t2', 'waiting', {
        updated_at: new Date(Date.now() + 1_000).toISOString(),
      }),
    );
    expect(listed().slice(0, 3)).toEqual([
      '# 2 件事等你',
      '任务 t2',
      '任务 t1',
    ]);
    expect(screen.queryByText(/处理过了/)).toBeNull();
  });
});

it('draws no row again while a reply streams in', async () => {
  const f = await openApp({ prep: (f) => f.history('nA', 't2', asked(ask2)) });
  await tell(f, 'nA', task('t1', 'running'), task('t2', 'waiting'));
  const rows = () => [
    screen.getByTestId('group').props,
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
    await tell(f, 'nA', task('t1', 'idle', { updated_at: at(1) }));
    expect(listed()).toEqual(['# 项目', '> w，1 个任务']);
    f.client.projects.mockResolvedValue([project('/w', { name: 'Rift 仓库' })]);
    await app.set('background');
    await app.set('active');
    expect(listed()).toEqual(['# 项目', '> Rift 仓库，1 个任务']);
    f.client.projects.mockRejectedValue(new Error('连不上'));
    await app.set('active');
    expect(listed()).toEqual(['# 项目', '> Rift 仓库，1 个任务']);
    app.restore();
  });

  it('keeps the tasks of one that went offline, with nothing to answer', async () => {
    const f = await openApp({
      devices: both,
      prep: (f) => f.history('nA', 't1', asked(ask)),
    });
    await tell(f, 'nA', task('t1', 'waiting'), task('t2', 'running'));
    await f.setDevices([dev('nA', 'mbp', false), dev('nB', 'box', true)]);
    expect(f.stream('nA')?.running).toBe(false);
    expect(listed()).toEqual(['# 项目', '> w，mbp 离线，2 个任务']);
    expect(screen.queryByRole('button', { name: '批准' })).toBeNull();
    expect(screen.queryByText(/等你/)).toBeNull();
    expect(screen.queryByLabelText('运行中')).toBeNull();
    expect(await devices()).toEqual(['全部设备', 'box', 'mbp，离线']);
    await enter('w');
    for (const title of ['任务 t1', '任务 t2'])
      expect(screen.getByText(title)).toHaveStyle({
        color: colors.light.textTertiary,
      });
    expect(screen.getByText('任务 t1').props.accessibilityHint).toBe(
      '设备离线',
    );
  });

  it('closes streams in the background and catches up when back, saying so meanwhile', async () => {
    const app = fakeAppState();
    const f = await openApp();
    await act(async () => f.connection('nA', 'up'));
    expect(screen.queryByText('正在同步…')).toBeNull();

    await app.set('background');
    expect(f.stream('nA')?.running).toBe(false);
    await app.set('active');
    expect(f.stream('nA')?.resumed).toBe(1);
    expect(f.client.events).toHaveBeenCalledTimes(1);

    await act(async () => f.connection('nA', 'connecting'));
    expect(screen.getByText('正在同步…')).toBeOnTheScreen();
    await act(async () => f.connection('nA', 'up'));
    expect(screen.queryByText('正在同步…')).toBeNull();
    app.restore();
  });

  it('catches up from the last seq when a device comes back online', async () => {
    const f = await openApp();
    await f.setDevices([dev('nA', 'mbp', false)]);
    expect(screen.getByText('没有设备在线')).toBeOnTheScreen();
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
    expect(screen.getByText('正在同步…')).toBeOnTheScreen();
    expect(f.stream('nA')?.running).toBe(true);

    await act(async () => jest.advanceTimersByTime(1_000));
    expect(screen.getByText('没有设备在线')).toBeOnTheScreen();
    app.restore();
  });
});
