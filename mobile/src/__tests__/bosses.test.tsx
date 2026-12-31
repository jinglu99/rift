import AsyncStorage from '@react-native-async-storage/async-storage';
import type {
  BossWays,
  Category,
  Device,
  Event,
  Task,
  Todo,
} from '@shared/types';
import { router } from 'expo-router';
import { act, fireEvent, screen, within } from 'expo-router/testing-library';
import { Linking } from 'react-native';

import { pickAvatar } from '@/rift/files';
import { rememberWhom } from '@/rift/last-whom';
import { dev, task } from '@/test-utils/fixtures';
import { openApp, wait } from '@/test-utils/open-app';
import { foldable, phone, tablet } from '@/test-utils/pages';

jest.mock('@/rift/files', () => ({
  ...jest.requireActual('@/rift/files'),
  pickAvatar: jest.fn(),
}));

beforeEach(() => {
  jest.useFakeTimers();
  rememberWhom('');
});
afterEach(() => void jest.useRealTimers());

type App = Awaited<ReturnType<typeof openApp>>;

const theWays: BossWays = {
  name: '小北',
  style: 'steady',
  talk: '简短',
  batch: '由你判断',
  worker: 'claude-code',
  worker_mode: 'auto',
  hands: 4,
  wishes: ['周五不要合并'],
};
const living = (task_id: string, device_id: string) => ({
  task_id,
  device_id,
  n: 1,
  ways: theWays,
});
const category = (over: Partial<Category> = {}): Category => ({
  id: 'work',
  name: '工作',
  projects: [],
  matched: [],
  repos: [],
  devices: [],
  extensions: [],
  boss_task_id: 'b1',
  home_device_id: 'nA',
  bosses: [living('b1', 'nA')],
  ways: theWays,
  avatar: {},
  ...over,
});
const idle = { boss_task_id: undefined, home_device_id: '', bosses: [] };
const FOLDED = 'rift.tasklist.folded';
const PAGE = 'rift.tasklist.page';
const LIST = '总管和派出去的事';
const CATEGORIES = '/v1/devices/nA/v1/categories';
const boss = (over: Partial<Task> = {}) =>
  task('b1', 'idle', {
    title: '小北',
    role: 'boss',
    category_id: 'work',
    workdir: '/data/bosses/work',
    ...over,
  });
const job = (id: string, title: string, over: Partial<Task> = {}) =>
  task(id, 'running', { title, parent_task_id: 'b1', ...over });

const ev = (seq: number, over: Partial<Event>): Event =>
  ({ task_id: 'b1', seq, ts: '2026-12-26T08:00:00Z', ...over }) as Event;

async function begin(
  p: Parameters<typeof openApp>[0] & {
    list?: Category[];
    tasks?: Task[];
    // The bosses whose work the user had opened before, by what they are in charge of.
    opened?: string[];
    // The page of the list they left it on.
    page?: 'tasks' | 'bosses';
  } = {},
): Promise<App> {
  await AsyncStorage.setItem(PAGE, JSON.stringify(p.page ?? 'bosses'));
  if (p.opened)
    await AsyncStorage.setItem(
      FOLDED,
      JSON.stringify(p.opened.map((id) => `open:boss:${id}`)),
    );
  const f = await openApp({
    devices: [dev('nA', 'mbp', true)],
    ...p,
    prep: (f) => {
      f.reply('GET', CATEGORIES, p.list ?? [category()]);
      p.prep?.(f);
    },
  });
  await act(async () => {
    for (const t of p.tasks ?? [boss()])
      f.emit('nA', { kind: 'task', task: t });
  });
  return f;
}
const asked = (f: App) =>
  f.client.run.mock.calls.map(([r]) => [
    `${r.method} ${r.path.replace('/v1/devices/nA', '')}`,
    r.body,
  ]);

describe('bosses on the first page', () => {
  it.each([
    ['a phone', phone],
    ['an unfolded phone', foldable],
    ['a tablet', tablet],
  ])('are on a page of their own on %s, with their work', async (_, size) => {
    await begin({
      size,
      opened: ['work'],
      tasks: [
        boss(),
        job('t1', '修好登录'),
        job('t2', '注册页加提示', { status: 'waiting' }),
      ],
    });
    const part = within(screen.getByLabelText(LIST));
    expect(
      part.getByRole('button', { name: '小北，工作，1 件等你，1 件在做' }),
    ).toBeTruthy();
    expect(part.getByText('修好登录')).toBeTruthy();
    expect(screen.queryAllByTestId('group')).toEqual([]);
    await fireEvent.press(screen.getByRole('tab', { name: /^任务/ }));
    expect(screen.queryByLabelText(LIST)).toBeNull();
    // The boss itself is no project; its work is not said twice.
    expect(
      screen
        .getAllByTestId('group')
        .map((g) => g.props.accessibilityLabel.split('，')[0]),
    ).toEqual(['w']);
    expect(screen.queryByRole('header', { name: '最近' })).toBeNull();
  });

  it('are not there before there is one', async () => {
    await begin({
      list: [category(idle)],
      tasks: [task('t1', 'idle')],
    });
    expect(screen.queryByLabelText(LIST)).toBeNull();
  });
});

describe('the two pages of the first screen', () => {
  const tab = (name: RegExp) => screen.getByRole('tab', { name });
  const shown = () =>
    screen.getAllByRole('tab').find((t) => t.props.accessibilityState.selected)!
      .props.accessibilityLabel;
  const own = (over: Partial<Task> = {}) =>
    task('o1', 'idle', { title: '我开的', ...over });

  it('are one without a boss, with its title as before', async () => {
    await begin({ list: [category(idle)], tasks: [own()] });
    expect(screen.queryByRole('tab')).toBeNull();
    expect(screen.getByRole('header', { name: '任务' })).toBeTruthy();
    // What was kept is of no use then.
    expect(screen.getAllByTestId('group')).toHaveLength(1);
  });

  it('begin with the tasks, and stay on the one the user turned to', async () => {
    await AsyncStorage.clear();
    const f = await openApp({ devices: [dev('nA', 'mbp', true)] });
    const all = [boss(), own()];
    const tell = (to: App) =>
      act(async () => {
        for (const t of all) to.emit('nA', { kind: 'task', task: t });
      });
    await tell(f);
    expect(shown()).toBe('任务');
    await fireEvent.press(tab(/^总管/));
    expect(shown()).toBe('总管');
    await screen.unmount();
    await tell(await openApp({ devices: [dev('nA', 'mbp', true)] }));
    expect(shown()).toBe('总管');
  });

  it('say of the other one what it has for the user', async () => {
    const f = await begin({
      page: 'tasks',
      tasks: [boss(), own(), job('t1', '付款页', { status: 'waiting' })],
    });
    expect(tab(/^总管/)).toHaveProp('accessibilityLabel', '总管，有等你的');
    await fireEvent.press(tab(/^总管/));
    expect(tab(/^总管/)).toHaveProp('accessibilityLabel', '总管');
    expect(tab(/^任务/)).toHaveProp('accessibilityLabel', '任务');
    await act(async () =>
      f.emit('nA', { kind: 'task', task: own({ status: 'waiting' }) }),
    );
    expect(tab(/^任务/)).toHaveProp('accessibilityLabel', '任务，有等你的');
  });

  it('turn to the one a task is on when it is opened from elsewhere, not from the list', async () => {
    await begin({
      page: 'tasks',
      size: foldable,
      tasks: [boss(), own(), job('t1', '付款页')],
    });
    await wait();
    await act(async () => router.push('/task/nA/t1'));
    expect(shown()).toBe('总管');
    await act(async () => router.replace('/task/nA/o1'));
    expect(shown()).toBe('任务');
    // Behind the line in its project it is opened where the user is.
    await fireEvent.press(screen.getAllByTestId('group')[0]);
    await fireEvent.press(screen.getByLabelText(/^总管派的 1 件/));
    await wait();
    await fireEvent.press(screen.getByRole('link', { name: '付款页' }));
    expect(screen).toHavePathname('/task/nA/t1');
    await fireEvent.press(screen.getByLabelText('返回全部项目'));
    expect(shown()).toBe('任务');
  });

  // As a tap on a notification brings the app: at the task, with nothing told by any device yet.
  const byNotification = async (page: 'tasks' | 'bosses') => {
    await AsyncStorage.setItem(PAGE, JSON.stringify(page));
    const f = await openApp({
      devices: [dev('nA', 'mbp', true), dev('nB', 'box', true)],
      size: foldable,
      url: '/task/nB/t1',
    });
    const tell = (device: string, ...tasks: Task[]) =>
      act(async () => {
        for (const t of tasks) f.emit(device, { kind: 'task', task: t });
        f.emit(device, { kind: 'synced', task_ids: tasks.map((t) => t.id) });
      });
    return { f, tell };
  };
  const stored = () => AsyncStorage.getItem(PAGE);

  it('wait for the device of the boss before they turn to what it gave away', async () => {
    const { tell } = await byNotification('tasks');
    await tell('nB', job('t1', '付款页'));
    await tell('nA', boss());
    expect(shown()).toBe('总管');
    expect(await stored()).toBe('"bosses"');
  });

  it('leave the page as it was for as long as that is not known, and settle once all have told', async () => {
    const { tell } = await byNotification('bosses');
    await tell('nB', job('t1', '付款页', { parent_task_id: 'gone' }));
    expect(await stored()).toBe('"bosses"');
    await tell('nA', boss());
    expect(shown()).toBe('任务');
  });

  it('do not turn any more once the user turned them', async () => {
    const { tell } = await byNotification('tasks');
    // Another boss is there already, so there are pages to turn.
    await tell(
      'nB',
      job('t1', '付款页'),
      task('b2', 'idle', { title: '阿满', role: 'boss', category_id: 'home' }),
    );
    await fireEvent.press(tab(/^总管/));
    await fireEvent.press(tab(/^任务/));
    await tell('nA', boss());
    expect(shown()).toBe('任务');
  });

  it('do not turn either when they were turned before the task was there', async () => {
    const { tell } = await byNotification('tasks');
    await tell('nA', boss());
    await fireEvent.press(tab(/^总管/));
    await fireEvent.press(tab(/^任务/));
    await tell('nB', job('t1', '付款页'));
    expect(shown()).toBe('任务');
  });

  it('turn back to a task that is open already when it is opened once more', async () => {
    let link: ((e: { url: string }) => void)[] = [];
    jest.spyOn(Linking, 'addEventListener').mockImplementation(((
      _: string,
      on: (e: { url: string }) => void,
    ) => {
      link.push(on);
      return { remove: () => (link = link.filter((l) => l !== on)) };
    }) as never);
    await begin({
      page: 'tasks',
      size: foldable,
      tasks: [boss(), own(), job('t1', '付款页')],
    });
    await act(async () => router.push('/task/nA/t1'));
    expect(shown()).toBe('总管');
    // By a notification, which only names the page that is there.
    await fireEvent.press(tab(/^任务/));
    const follow = (url: string) =>
      act(async () => {
        for (const l of link) l({ url });
      });
    await follow('rift://task/nA/other?at=asked');
    expect(shown()).toBe('任务');
    await follow('rift://task/nA/t1?at=asked');
    expect(shown()).toBe('总管');
    // From a page over it, and by a link in the app.
    await fireEvent.press(tab(/^任务/));
    await act(async () => router.replace('/search'));
    await act(async () => router.push('/task/nA/t1'));
    expect(shown()).toBe('总管');
    await fireEvent.press(tab(/^任务/));
    await act(async () => router.push('/task/nA/t1'));
    expect(shown()).toBe('总管');
    // What only lies over the pages turns nothing.
    await fireEvent.press(tab(/^任务/));
    await act(async () => router.push('/new'));
    await act(async () => router.back());
    expect(shown()).toBe('任务');
    jest.restoreAllMocks();
  });

  it('list every boss whichever device is picked, with what is done on that one', async () => {
    const f = await begin({
      devices: [dev('nA', 'mbp', true), dev('nB', 'box', true)],
      opened: ['work'],
      tasks: [boss(), job('t1', '付款页')],
    });
    await act(async () =>
      f.emit('nB', { kind: 'task', task: job('t2', '标签筛选') }),
    );
    expect(screen.getByText('w · mbp')).toBeTruthy();
    expect(screen.getByText('w · box')).toBeTruthy();
    await fireEvent.press(screen.getByLabelText(/^只看一台设备/));
    await fireEvent.press(screen.getByRole('radio', { name: 'box' }));
    const part = within(screen.getByLabelText(LIST));
    expect(
      part.getByRole('button', { name: '小北，工作，1 件在做' }),
    ).toBeTruthy();
    expect(screen.getByText('标签筛选')).toBeTruthy();
    expect(screen.queryByText('付款页')).toBeNull();
  });
});

describe('what a boss gave away in a project', () => {
  const inside = async (tasks: Task[]) => {
    const f = await begin({ page: 'tasks', tasks });
    await fireEvent.press(screen.getAllByTestId('group')[0]);
    return f;
  };
  const line = () => screen.queryByRole('button', { name: /^总管派的/ });

  it('is counted apart, and behind one line that opens in place', async () => {
    const own = task('o1', 'idle', {
      title: '我开的',
      active_at: new Date(Date.now() - 3_600_000).toISOString(),
    });
    await begin({
      page: 'tasks',
      tasks: [
        boss(),
        own,
        // Later than the user's own, whose name shows all the same.
        job('t1', '付款页'),
        job('t2', '短信', { status: 'error', last_error: '连不上' }),
      ],
    });
    // The row goes by the newest of the user's own, with all of them in the number.
    const group = within(screen.getAllByTestId('group')[0]);
    expect(group.getByText('我开的')).toBeTruthy();
    expect(group.getByText('3 个')).toBeTruthy();
    expect(group.queryByText('付款页')).toBeNull();
    await fireEvent.press(screen.getAllByTestId('group')[0]);
    expect(screen.getByText('你开的 1 个')).toBeTruthy();
    expect(screen.queryByText('付款页')).toBeNull();
    expect(line()).toHaveProp(
      'accessibilityLabel',
      expect.stringContaining('总管派的 2 件，1 件出错'),
    );
    await fireEvent.press(line()!);
    expect(screen.getByText('付款页')).toBeTruthy();
    expect(screen.getByText('连不上')).toBeTruthy();
  });

  it('is what a project says that has nothing else', async () => {
    await begin({ page: 'tasks', tasks: [boss(), job('t1', '付款页')] });
    expect(screen.getByText('总管派的 1 件')).toBeTruthy();
    expect(screen.queryByText('付款页')).toBeNull();
  });

  it('has nothing to group or sort on the page of the bosses', async () => {
    await begin({ tasks: [boss(), job('t1', '付款页')] });
    expect(screen.queryByLabelText(/^分组和排序/)).toBeNull();
    await fireEvent.press(screen.getByRole('tab', { name: /^任务/ }));
    expect(screen.getByText('按项目，最近活动')).toBeTruthy();
  });

  it('is as any other task once the boss is gone', async () => {
    const f = await inside([boss(), job('t1', '付款页')]);
    expect(line()).toBeTruthy();
    await act(async () =>
      f.emit('nA', { kind: 'task', task: boss({ archived: true }) }),
    );
    expect(line()).toBeNull();
    expect(screen.getByText('付款页')).toBeTruthy();
  });
});

describe('folding the work of a boss', () => {
  const part = () => within(screen.getByLabelText(LIST));
  const knob = (name = '小北') =>
    part().queryByRole('button', { name: new RegExp(`^(收起|展开)${name}`) });
  const titles = () =>
    part()
      .queryAllByRole('link')
      .map((l) => l.props.children);
  const going = (n: number, from = 'b1') =>
    Array.from({ length: n }, (_, i) =>
      job(`${from}-g${i}`, `在做 ${i}`, {
        parent_task_id: from,
        active_at: new Date(Date.now() - i * 1000).toISOString(),
      }),
    );
  const ago = (minutes: number) =>
    new Date(Date.now() - minutes * 60_000).toISOString();
  const home = category({
    id: 'home',
    name: '个人',
    boss_task_id: 'b2',
    bosses: [living('b2', 'nA')],
    ways: { ...theWays, name: '阿满' },
  });
  const two = () => [
    boss(),
    task('b2', 'idle', { title: '阿满', role: 'boss', category_id: 'home' }),
    job('t1', '修好登录'),
    job('t2', '整理照片', { parent_task_id: 'b2' }),
  ];

  it.each([
    ['a phone', phone],
    ['an unfolded phone', foldable],
  ])('folds one boss at a time on %s and leads nowhere', async (_, size) => {
    await begin({
      size,
      list: [category(), home],
      tasks: two(),
      opened: ['work', 'home'],
    });
    expect(titles()).toEqual(['修好登录', '整理照片']);
    expect(knob()).toHaveProp('accessibilityState', { expanded: true });
    await fireEvent.press(knob()!);
    expect(titles()).toEqual(['整理照片']);
    expect(knob()).toHaveProp('accessibilityState', { expanded: false });
    expect(part().getAllByText('1 件在做')).toHaveLength(2);
    expect(screen).toHavePathname('/');
    await fireEvent.press(knob()!);
    expect(titles()).toEqual(['修好登录', '整理照片']);
  });

  it('leads to the conversation from the name, and folds nothing', async () => {
    await begin({ size: phone, tasks: two(), list: [category(), home] });
    await wait();
    await fireEvent.press(
      part().getByRole('button', { name: '小北，工作，1 件在做' }),
    );
    expect(screen).toHavePathname('/task/nA/b1');
    expect(await AsyncStorage.getItem(FOLDED)).toBeNull();
  });

  it('is folded until the user opens it', async () => {
    await begin({ size: phone, list: [category(), home], tasks: two() });
    expect(titles()).toEqual([]);
    expect(knob()).toHaveProp('accessibilityState', { expanded: false });
    expect(part().getAllByText('1 件在做')).toHaveLength(2);
  });

  it('opens and shuts all of them with one button', async () => {
    await begin({
      size: phone,
      list: [category(), home],
      tasks: two(),
      opened: ['work'],
    });
    // As long as one is open it shuts them.
    await fireEvent.press(screen.getByRole('button', { name: '全部收起' }));
    expect(titles()).toEqual([]);
    await fireEvent.press(screen.getByRole('button', { name: '全部展开' }));
    expect(titles()).toEqual(['修好登录', '整理照片']);
    expect(await AsyncStorage.getItem(FOLDED)).toBe(
      '["open:boss:work","open:boss:home"]',
    );
  });

  it('has no such button without work to fold', async () => {
    await begin({ size: phone, tasks: [boss()] });
    expect(screen.queryByRole('button', { name: /^全部/ })).toBeNull();
  });

  it('leads to what was over before on the board, once all shows', async () => {
    await begin({
      size: phone,
      opened: ['work'],
      tasks: [
        boss(),
        ...going(4),
        job('old', '早做完的', {
          status: 'idle',
          active_at: new Date(Date.now() - 50 * 3_600_000).toISOString(),
        }),
      ],
      prep: (f) =>
        f.reply('GET', '/v1/devices/nA/v1/todos?q=&ended=1', {
          todos: [
            { id: 'x', title: '早做完的', task_id: 'old', column: 'done' },
          ],
        }),
    });
    expect(part().queryByText('更早结束的')).toBeNull();
    await fireEvent.press(part().getByText('查看更多，还有 1 件'));
    await fireEvent.press(part().getByText('更早结束的'));
    expect(screen).toHavePathname('/board');
    expect(screen.getByLabelText('搜索已结束的事')).toBeTruthy();
  });

  it('is remembered on this phone, for each boss', async () => {
    await begin({ size: phone, list: [category(), home], tasks: two() });
    await fireEvent.press(knob('阿满')!);
    expect(await AsyncStorage.getItem(FOLDED)).toBe('["open:boss:home"]');
    await screen.unmount();
    // The boss lives in another conversation by now.
    await begin({
      size: phone,
      list: [category(), home],
      tasks: two().map((t) =>
        t.id === 'b2'
          ? { ...t, id: 'b3' }
          : t.parent_task_id === 'b2'
            ? { ...t, parent_task_id: 'b3' }
            : t,
      ),
    });
    expect(titles()).toEqual(['整理照片']);
    expect(knob('阿满')).toHaveProp('accessibilityState', { expanded: true });
  });

  it('says how many more there are and shows them on a tap', async () => {
    await begin({
      size: phone,
      opened: ['work'],
      tasks: [
        boss(),
        ...going(4),
        job('d1', '做完的', {
          status: 'idle',
          active_at: new Date(Date.now() - 60_000).toISOString(),
        }),
      ],
    });
    expect(titles()).toEqual(['在做 0', '在做 1', '在做 2']);
    await fireEvent.press(part().getByText('查看更多，还有 2 件'));
    expect(titles()).toEqual([
      '在做 0',
      '在做 1',
      '在做 2',
      '在做 3',
      '做完的',
    ]);
    await fireEvent.press(part().getByText('收起'));
    expect(titles()).toHaveLength(3);
  });

  it('goes by when something last happened, and says that more behind the line waits for the user', async () => {
    await begin({
      size: phone,
      opened: ['work'],
      tasks: [
        boss(),
        ...going(2),
        job('w', '等你的', { status: 'waiting', active_at: ago(9) }),
        job('bad', '出错的', {
          status: 'error',
          last_error: '额度用完了',
          active_at: ago(5),
        }),
        job('d', '做完的', { status: 'idle', active_at: ago(7) }),
      ],
    });
    expect(titles()).toEqual(['在做 0', '在做 1', '出错的']);
    expect(part().getByText('额度用完了')).toBeTruthy();
    expect(part().getByLabelText('有等你的')).toBeTruthy();
    expect(
      part().getByRole('button', { name: '小北，工作，2 件等你，2 件在做' }),
    ).toBeTruthy();
    await fireEvent.press(part().getByText('查看更多，还有 2 件'));
    expect(titles().slice(3)).toEqual(['做完的', '等你的']);
    expect(part().queryByLabelText('有等你的')).toBeNull();
  });

  it('has no such mark where nothing behind the line waits', async () => {
    await begin({
      size: phone,
      opened: ['work'],
      tasks: [
        boss(),
        ...[1, 2, 3, 4].map((i) =>
          job(`d${i}`, `做完 ${i}`, {
            status: 'idle',
            active_at: new Date(Date.now() - i * 1000).toISOString(),
          }),
        ),
      ],
    });
    expect(titles()).toEqual(['做完 1', '做完 2', '做完 3']);
    expect(part().getByText('查看更多，还有 1 件')).toBeTruthy();
    expect(part().queryByLabelText('有等你的')).toBeNull();
  });

  it('has what is there to be looked at wait for the user', async () => {
    const todo = {
      id: 'x',
      title: 'x',
      task_id: 'd1',
      column: 'you',
      wait: 'test',
    } as Todo;
    await begin({
      size: phone,
      opened: ['work'],
      tasks: [boss(), job('d1', '做好的', { status: 'idle' })],
      prep: (f) =>
        f.reply('GET', '/v1/devices/nA/v1/todos?q=&ended=1', { todos: [todo] }),
    });
    expect(titles()).toEqual(['做好的']);
    expect(part().getByText('w，等你看')).toBeTruthy();
    expect(
      part().getByRole('button', { name: '小北，工作，1 件等你' }),
    ).toBeTruthy();
  });

  it('stays folded when something new waits, and says so', async () => {
    const f = await begin({ size: phone, tasks: [boss(), ...going(2)] });
    await act(async () =>
      f.emit('nA', {
        kind: 'task',
        task: job('b1-g0', '在做 0', { status: 'waiting' }),
      }),
    );
    expect(titles()).toEqual([]);
    expect(knob()).toHaveProp('accessibilityState', { expanded: false });
    expect(
      part().getByRole('button', { name: '小北，工作，1 件等你，1 件在做' }),
    ).toBeTruthy();
    // It can be answered right there all the same.
    expect(screen.getByText('1 件事等你')).toBeTruthy();
  });

  it('has nothing to fold without work', async () => {
    await begin({ size: phone, tasks: [boss()] });
    expect(knob()).toBeNull();
    expect(
      part().getByRole('button', { name: '小北，工作，没有在做的事' }),
    ).toBeTruthy();
  });
});

describe('answers of a boss that were not read', () => {
  const row = () => within(screen.getByLabelText(LIST));
  const talk = (over: Partial<Task> = {}) =>
    task('c1', 'idle', {
      title: '登录怎么改',
      role: 'boss_chat',
      category_id: 'work',
      unread: 2,
      ...over,
    });

  it('count at its face, those of a talk with it only while it is folded', async () => {
    await begin({ size: phone, tasks: [boss({ unread: 3 }), talk()] });
    expect(row().getByLabelText('5 条没看过')).toBeTruthy();
    expect(row().queryByText('登录怎么改')).toBeNull();
    await fireEvent.press(
      row().getByRole('button', { name: '展开小北派出去的' }),
    );
    expect(row().getByLabelText('3 条没看过')).toBeTruthy();
    expect(row().getByLabelText('2 条没看过')).toBeTruthy();
    expect(row().getByText('登录怎么改')).toBeTruthy();
  });

  it('count at its face as well while the talk is behind the line', async () => {
    const at = (hours: number) =>
      new Date(Date.now() - hours * 3_600_000).toISOString();
    await begin({
      size: phone,
      opened: ['work'],
      tasks: [
        boss({ unread: 3 }),
        ...[1, 2, 3].map((i) =>
          job(`g${i}`, `在做 ${i}`, { active_at: at(i) }),
        ),
        talk({ status: 'waiting', active_at: at(9) }),
      ],
    });
    expect(row().queryByText('登录怎么改')).toBeNull();
    expect(row().getByLabelText('5 条没看过')).toBeTruthy();
    await fireEvent.press(row().getByText('查看更多，还有 1 件'));
    expect(row().getByLabelText('3 条没看过')).toBeTruthy();
    expect(row().getByLabelText('2 条没看过')).toBeTruthy();
  });

  it('are there in a list without groups as well', async () => {
    await begin({ size: phone, page: 'tasks', tasks: [boss({ unread: 3 })] });
    await fireEvent.press(screen.getByLabelText(/^分组和排序：/));
    await fireEvent.press(screen.getByRole('radio', { name: '不分组' }));
    await wait();
    await fireEvent.press(screen.getByRole('tab', { name: /^总管/ }));
    expect(screen.queryByLabelText('3 条没看过')).toBeTruthy();
  });

  it('are put aside from its menu', async () => {
    await begin({ size: phone, tasks: [boss({ unread: 120 })] });
    await wait();
    expect(row().getByText('99+')).toBeTruthy();
    await fireEvent(
      row().getByRole('button', { name: /^小北，工作/ }),
      'longPress',
    );
    await wait();
    await fireEvent.press(screen.getByText('标为看过'));
    await wait();
    expect(row().queryByLabelText(/条没看过/)).toBeNull();
  });
});

describe('the conversation of a boss', () => {
  const open = (events: Event[], over: Partial<Task> = {}) =>
    begin({
      url: '/task/nA/b1',
      tasks: [boss(over), job('t_1', '修好登录')],
      prep: (f) => f.history('nA', 'b1', events),
    });

  it('shows what it gave away, who answers, and what was reported', async () => {
    await open([
      ev(1, {
        type: 'tool_call',
        tool: 'mcp__rift__start_task',
        tool_use_id: 'u1',
        input: { text: '修好登录' },
      }),
      ev(2, {
        type: 'tool_result',
        tool_use_id: 'u1',
        text: '已派出：t_1「修好登录」。',
      }),
      ev(3, { type: 'turn_done' }),
      ev(4, {
        type: 'answer',
        text: '因为过期了',
        from: [{ task_id: 't_1', title: '修好登录', kind: 'answer' }],
      }),
      ev(5, {
        type: 'user_message',
        text: '【来自 Rift，不是用户说的】你派出的任务有结果了。\n\n## 「修好登录」（t_1）这一轮做完了\n改好了三处',
        from: [{ task_id: 't_1', title: '修好登录', kind: 'done' }],
      }),
    ]);
    const given = within(screen.getByLabelText('派出去的'));
    expect(given.queryByText('在做')).toBeNull();
    await fireEvent.press(
      given.getByRole('button', { name: '派出去 1 件：修好登录' }),
    );
    expect(given.getByText('在做')).toBeTruthy();
    expect(
      given.getByRole('button', { name: '打开「修好登录」' }),
    ).toBeTruthy();
    expect(screen.getByText('「修好登录」的 Agent 直接回答')).toBeTruthy();
    expect(screen.queryByText(/改好了三处/)).toBeNull();
    await fireEvent.press(
      screen.getByRole('button', { name: '「修好登录」这一轮做完了' }),
    );
    expect(screen.getByText(/改好了三处/)).toBeTruthy();
    expect(screen.getByPlaceholderText('告诉小北要做什么')).toBeTruthy();
  });

  it('does not take work it cannot see for deleted', async () => {
    await begin({
      url: '/task/nA/b1',
      tasks: [boss()],
      devices: [dev('nA', 'mbp', true), dev('nB', 'box', false)],
      prep: (f) =>
        f.history('nA', 'b1', [
          ev(1, {
            type: 'tool_call',
            tool: 'mcp__rift__start_task',
            tool_use_id: 'u1',
            input: { text: '修好登录' },
          }),
          ev(2, {
            type: 'tool_result',
            tool_use_id: 'u1',
            text: '已派出：t_7「修好登录」，在「box」上。',
          }),
          ev(3, { type: 'turn_done' }),
        ]),
    });
    const given = within(screen.getByLabelText('派出去的'));
    await fireEvent.press(given.getByRole('button', { name: /^派出去 1 件/ }));
    expect(given.getByText('「box」现在离线，看不到这个任务')).toBeTruthy();
    expect(given.queryByText(/已经删除/)).toBeNull();
  });

  it('leads to a talk aside, and says when that cannot be', async () => {
    const f = await open([]);
    const another = async () => {
      await fireEvent.press(
        screen.getByRole('button', { name: /^任务和单独聊/ }),
      );
      await fireEvent.press(screen.getByRole('button', { name: '另开一段' }));
    };
    await another();
    expect(screen.getByText(/^没能另开一段：/)).toBeTruthy();
    f.reply(
      'POST',
      `${CATEGORIES}/work/chats`,
      task('t9', 'idle', { title: '和小北聊', role: 'boss_chat' }),
    );
    await another();
    expect(asked(f).at(-1)?.[0]).not.toBe('GET /v1/categories');
    expect(screen).toHavePathname('/task/nA/t9');
  });

  it('lists the talks there were, and a talk leads back', async () => {
    const f = await begin({
      url: '/task/nA/b1',
      tasks: [
        boss(),
        task('t9', 'idle', {
          title: '登录怎么改',
          role: 'boss_chat',
          category_id: 'work',
        }),
        job('t_1', '修好登录', { parent_task_id: 't9' }),
      ],
      prep: (f) =>
        f.history('nA', 'b1', [
          ev(1, {
            type: 'notice',
            text: '「修好登录」这一轮做完了，在单独聊的「登录怎么改」里',
            from: [{ task_id: 't9', title: '登录怎么改', kind: 'done' }],
          }),
        ]),
    });
    await wait();
    await fireEvent.press(
      screen.getByText(/^「修好登录」这一轮做完了，在单独聊的/),
    );
    expect(screen).toHavePathname('/task/nA/t9');
    await fireEvent.press(screen.getByText('回主对话'));
    expect(screen).toHavePathname('/task/nA/b1');
    await fireEvent.press(
      screen.getAllByRole('button', { name: /^任务和单独聊/ }).at(-1)!,
    );
    await fireEvent.press(
      within(screen.getByLabelText('单独聊')).getByText('登录怎么改'),
    );
    expect(screen).toHavePathname('/task/nA/t9');
    expect(asked(f).some(([r]) => String(r).startsWith('POST'))).toBe(false);
  });

  it('shows what it wants to tell another before it is sent, and where that gets to', async () => {
    const mine = category({ devices: ['nA'], reach: {} });
    const other = category({
      id: 'personal',
      name: '个人',
      boss_task_id: 'b2',
      bosses: [living('b2', 'nA')],
      ways: { ...theWays, name: '阿满' },
      reach: {},
    });
    const f = await begin({
      url: '/task/nA/b1',
      list: [mine, other],
      tasks: [boss({ status: 'waiting' })],
      prep: (f) =>
        f.history('nA', 'b1', [
          ev(1, {
            type: 'permission_request',
            request_id: 'r1',
            tool: 'mcp__rift__ask_boss',
            input: { to: '阿满', text: 'blog 里怎么做的？' },
          }),
          ev(2, { type: 'status', status: 'waiting' }),
        ]),
    });
    await wait();
    expect(screen.getByText('想请阿满帮忙')).toBeTruthy();
    expect(screen.getByText('blog 里怎么做的？')).toBeTruthy();
    expect(screen.getByText(/^阿满不限设备，小北只在 mbp 上做/)).toBeTruthy();
    f.reply('PUT', `${CATEGORIES}/work`, mine);
    await fireEvent.press(
      screen.getByRole('switch', { name: '以后小北找阿满都不用问我' }),
    );
    await fireEvent.press(screen.getByRole('button', { name: '发给它' }));
    expect(asked(f)).toContainEqual([
      'PUT /v1/categories/work',
      { reach: { personal: 'free' } },
    ]);
    expect(f.client.respond).toHaveBeenCalledWith('nA', 'b1', 'r1', {
      decision: 'allow',
    });
  });

  it('is renamed in its settings', async () => {
    const f = await open([]);
    f.reply('PUT', `${CATEGORIES}/work`, category());
    await fireEvent(screen.getByRole('header', { name: '小北' }), 'longPress');
    await fireEvent.changeText(screen.getByLabelText('任务名称'), '大北');
    await fireEvent.press(screen.getByRole('button', { name: '保存' }));
    expect(asked(f)).toContainEqual([
      'PUT /v1/categories/work',
      { ways: { name: '大北' } },
    ]);
    expect(f.client.setTitle).not.toHaveBeenCalled();
  });
});

describe('a new conversation', () => {
  it('goes on in the conversation of the boss chosen', async () => {
    const f = await begin({
      url: '/new',
      tasks: [boss({ status: 'running' })],
    });
    f.client.send.mockRejectedValueOnce(new Error('连接断开'));
    expect(screen.getByLabelText('要做的事')).toBeTruthy();
    await fireEvent.press(screen.getByRole('radio', { name: '小北，工作' }));
    const send = () =>
      fireEvent.press(screen.getByRole('button', { name: '发给它' }));
    await send();
    expect(screen.getByRole('alert').props.children).toBe('先写下要小北做什么');
    await fireEvent.changeText(
      screen.getByLabelText('告诉小北的事'),
      '登录怎么改',
    );
    await send();
    // It may have arrived: said again under the same id, it is not there twice.
    expect(
      screen.getByText('「mbp」没有回应，不知道收到没有'),
    ).toBeOnTheScreen();
    await send();
    const calls = f.client.send.mock.calls as unknown[][];
    const ids = calls.map(
      (c) => (c[2] as { client_msg_id: string }).client_msg_id,
    );
    expect(ids).toHaveLength(2);
    expect(ids[1]).toBe(ids[0]);
    // It is at something, so this waits its turn; no talk beside it is begun.
    expect(f.client.send).toHaveBeenLastCalledWith(
      'nA',
      'b1',
      expect.objectContaining({ text: '登录怎么改', mode: 'queue' }),
    );
    expect(asked(f).some(([r]) => String(r).startsWith('POST'))).toBe(false);
    expect(screen).toHavePathname('/task/nA/b1');
  });

  it('follows the last one, also to another device', async () => {
    rememberWhom('nOld work');
    await begin({ url: '/new' });
    expect(screen.getByRole('radio', { name: '小北，工作' })).toBeChecked();
  });

  it('stays with a boss whose device went away until the user says otherwise', async () => {
    rememberWhom('nA work');
    const f = await begin({
      url: '/new',
      devices: [dev('nA', 'mbp', true), dev('nB', 'box', true)],
    });
    await fireEvent.changeText(
      screen.getByLabelText('告诉小北的事'),
      '登录怎么改',
    );
    await f.setDevices([dev('nA', 'mbp', false), dev('nB', 'box', true)]);
    expect(
      screen.getByRole('radio', { name: '小北，「mbp」离线' }),
    ).toBeChecked();
    expect(screen.getByText('小北在「mbp」上，那台离线了')).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: '发给它' })).toBeDisabled();
    await fireEvent.press(
      screen.getByRole('button', { name: '改给新的 Agent' }),
    );
    expect(screen.getByLabelText('要做的事')).toHaveDisplayValue('登录怎么改');
    // It is still shown, but nobody can pick it now.
    const boss = screen.getByRole('radio', { name: '小北，「mbp」离线' });
    expect(boss).not.toBeChecked();
    expect(boss).toBeDisabled();
    await f.setDevices([dev('nA', 'mbp', true), dev('nB', 'box', true)]);
    expect(screen.getByRole('radio', { name: '小北，工作' })).toBeEnabled();
    expect(f.client.send).not.toHaveBeenCalled();
  });

  it('is with a new agent when it is about a project', async () => {
    rememberWhom('nA work');
    await begin({ url: '/new?device=nA&dir=/w' });
    expect(screen.getByLabelText('要做的事')).toBeTruthy();
  });

  it('offers no choice before there is a boss', async () => {
    await begin({
      url: '/new',
      list: [category(idle)],
      tasks: [],
    });
    expect(screen.queryByLabelText('和谁聊')).toBeNull();
  });
});

const server = (online: boolean): Device => {
  const d = dev('nB', 'box', online);
  return {
    ...d,
    kind: 'server',
    info: {
      ...d.info,
      agents: [{ kind: 'claude-code', installed: true, logged_in: true }],
    },
  };
};

describe('the settings of bosses', () => {
  const BOX = '/v1/devices/nB/v1/categories';
  const web = {
    path: '/w',
    name: 'web',
    default_name: true,
    init_script: '',
  };
  const page = (list: Category[], prep?: (f: App) => void, more = {}) =>
    begin({
      url: '/settings/bosses',
      list,
      prep: (f) => {
        f.client.projects.mockImplementation((async (d: string) =>
          d === 'nA' ? [web] : []) as never);
        prep?.(f as App);
      },
      ...more,
    });
  const two = {
    devices: [dev('nA', 'mbp', true), server(true)],
  };
  const puts = (f: App) =>
    asked(f)
      .filter(([r]) => String(r).startsWith('PUT'))
      .map(([, body]) => body);

  it('give it projects, ways and wishes', async () => {
    const f = await page([category()]);
    f.reply('PUT', `${CATEGORIES}/work`, category());
    await fireEvent.press(
      screen.getByRole('button', { name: /^还有 1 个项目没有总管/ }),
    );
    await fireEvent.press(screen.getByRole('button', { name: '归小北' }));
    await fireEvent.press(screen.getByRole('radio', { name: /^紧跟/ }));
    await fireEvent.press(
      screen.getByRole('button', { name: '派出去的权限，自动' }),
    );
    await fireEvent.press(screen.getByRole('radio', { name: /^完全放行/ }));
    await fireEvent.press(screen.getByText('去掉'));
    expect(puts(f)).toEqual([
      { projects: ['/w'], projects_were: [] },
      { ways: { style: 'close' } },
      { ways: { worker_mode: 'all' } },
      { ways: { drop_wish: '周五不要合并' } },
    ]);
  });

  it('says what it is called, how it looks and what it is for', async () => {
    const f = await page([category()]);
    f.reply('PUT', `${CATEGORIES}/work`, category());
    await fireEvent.press(screen.getByRole('button', { name: '头像' }));
    await fireEvent.press(screen.getByRole('radio', { name: '表情' }));
    await fireEvent.press(screen.getByRole('radio', { name: '🐱' }));
    await fireEvent.press(screen.getByRole('radio', { name: '蓝色' }));
    await fireEvent.press(screen.getByRole('button', { name: '用这个' }));
    await fireEvent.press(
      screen.getByRole('button', { name: '负责什么，工作' }),
    );
    // It may be left empty.
    await fireEvent.changeText(screen.getByLabelText(/^负责什么，可以/), '');
    await fireEvent.press(screen.getByRole('button', { name: '保存' }));
    expect(puts(f)).toEqual([
      { avatar: { text: '🐱', color: 'blue' } },
      { name: '' },
    ]);
  });

  it('takes a picture for its face, and says when it will not do', async () => {
    const f = await page([category()]);
    await fireEvent.press(screen.getByRole('button', { name: '头像' }));
    await fireEvent.press(screen.getByRole('radio', { name: '图片' }));
    expect(screen.getByRole('button', { name: '用这个' })).toBeDisabled();
    jest.mocked(pickAvatar).mockRejectedValueOnce(new Error('坏的'));
    await fireEvent.press(screen.getByRole('button', { name: '选图片' }));
    expect(screen.getByText('这张图片打不开，请换一张')).toBeTruthy();
    jest.mocked(pickAvatar).mockResolvedValueOnce('QUJD');
    await fireEvent.press(screen.getByRole('button', { name: '选图片' }));
    f.reply('PUT', `${CATEGORIES}/work`, category());
    await fireEvent.press(screen.getByRole('button', { name: '用这个' }));
    expect(puts(f)).toEqual([{ avatar: { image: 'QUJD' } }]);
  });

  it('looks after a project of another as well, or gives that up', async () => {
    const other = category({
      id: 'help',
      name: '答疑',
      ...idle,
      also: [],
      ways: { ...theWays, name: '小答' },
    });
    const mine = category({ projects: ['/w'], also: [] });
    const f = await page([mine, other]);
    await fireEvent.press(screen.getByRole('radio', { name: '小答' }));
    await fireEvent.press(
      screen.getByRole('button', { name: /^别的总管的项目/ }),
    );
    await fireEvent.press(screen.getByRole('button', { name: '加进来' }));
    f.reply('PUT', `${CATEGORIES}/help`, { ...other, also: ['/w'] });
    f.reply('GET', CATEGORIES, [mine, { ...other, also: ['/w'] }]);
    await fireEvent.press(screen.getByRole('button', { name: /^一起负责/ }));
    expect(puts(f)).toEqual([{ also: ['/w'], also_were: [] }]);
    expect(screen.getByText('mbp · 主要归小北，一起负责')).toBeTruthy();
    await fireEvent.press(screen.getByRole('button', { name: '退出' }));
    expect(puts(f).at(-1)).toEqual({ also: [], also_were: ['/w'] });
    await fireEvent.press(screen.getByRole('radio', { name: '小北' }));
    expect(screen.getByText('mbp · 手动选的 · 和小答一起负责')).toBeTruthy();
  });

  it('is told whom it may write to', async () => {
    const other = category({
      id: 'personal',
      ...idle,
      devices: ['nA'],
      ways: { ...theWays, name: '阿满' },
      reach: {},
    });
    const f = await page([category({ reach: {} }), other]);
    f.reply('PUT', `${CATEGORIES}/work`, category({ reach: {} }));
    await fireEvent.press(
      screen.getByRole('button', { name: '小北发给阿满，每次问我' }),
    );
    await fireEvent.press(screen.getByRole('radio', { name: '不许发' }));
    expect(puts(f)).toEqual([{ reach: { personal: 'never' } }]);
  });

  it('is done without after a yes, and asked back', async () => {
    const f = await page([category({ projects: ['/w'], devices: ['nA'] })]);
    await fireEvent.press(screen.getByRole('button', { name: '不用小北了' }));
    expect(screen.getByText(/“只能在 mbp 上做”仍然算数/)).toBeTruthy();
    f.reply('PUT', `${CATEGORIES}/work`, category({ ...idle, off: true }));
    f.reply('GET', CATEGORIES, [category({ ...idle, off: true })]);
    await fireEvent.press(screen.getByRole('button', { name: '不用它了' }));
    expect(puts(f)).toEqual([{ off: true }]);
    expect(screen.queryByText('哪些设备能干活')).toBeNull();
    expect(screen.getByText('工作 · 对话在已归档里')).toBeTruthy();
    f.reply('GET', CATEGORIES, [category(idle)]);
    await fireEvent.press(screen.getByRole('button', { name: '再请它回来' }));
    expect(puts(f).at(-1)).toEqual({ off: false });
    expect(screen.getByText('小北还没开始工作')).toBeTruthy();
  });

  it('has another one made with nothing but a name', async () => {
    const f = await page([category()]);
    f.reply('POST', CATEGORIES, category({ id: 'c_1' }));
    await fireEvent.press(screen.getByRole('button', { name: '新总管' }));
    await fireEvent.changeText(
      screen.getAllByLabelText('新总管的名字').at(-1)!,
      '小满',
    );
    await fireEvent.press(screen.getByRole('button', { name: '保存' }));
    expect(asked(f)).toContainEqual([
      'POST /v1/categories',
      { name: '小满', ways: { name: '小满' } },
    ]);
  });

  it('show the projects of all devices as one list, and which devices do the work', async () => {
    const kept = category({
      projects: ['/w'],
      repos: ['code.example.com'],
      devices: ['nA'],
      clash: true,
    });
    const home = category({
      id: 'personal',
      name: '个人',
      ...idle,
      ways: { ...theWays, name: '阿满' },
    });
    const f = await page(
      [kept, home],
      (a) => {
        a.client.projects.mockImplementation((async (d: string) =>
          d === 'nA'
            ? [web]
            : [{ ...web, path: '/lib', name: 'lib' }]) as never);
        a.reply('GET', BOX, [
          { ...kept, projects: [], matched: ['/lib'] },
          home,
        ]);
      },
      two,
    );
    f.reply('PUT', `${CATEGORIES}/work`, kept);
    f.reply('PUT', `${CATEGORIES}/personal`, home);
    expect(screen.getByText('mbp · 手动选的')).toBeTruthy();
    // What its address puts here stays.
    expect(screen.getByText('box · 自动归类')).toBeTruthy();
    expect(screen.getAllByText('移出')).toHaveLength(1);
    expect(screen.getByText('小北住在这台 · 能')).toBeTruthy();
    expect(screen.getByText('不做小北的事 · 不能')).toBeTruthy();
    await fireEvent.press(screen.getByText('没问题，就这样'));
    // Work that could then be done anywhere moves only after a yes.
    await fireEvent.press(screen.getByRole('radio', { name: '阿满' }));
    await fireEvent.press(
      screen.getByRole('button', { name: /^别的总管的项目/ }),
    );
    await fireEvent.press(
      screen.getAllByRole('button', { name: '加进来' }).at(-1)!,
    );
    await fireEvent.press(screen.getByRole('button', { name: /^改归阿满/ }));
    expect(puts(f)).toEqual([{ settled: true }]);
    expect(screen.getByText(/阿满不限设备/)).toBeTruthy();
    await fireEvent.press(screen.getByRole('button', { name: '移过去' }));
    expect(puts(f).at(-1)).toEqual({ projects: ['/w'], projects_were: [] });
  });

  it('stop it with all it gave away', async () => {
    const f = await begin({
      url: '/settings/bosses',
      tasks: [
        boss({ status: 'running' }),
        job('j1', '修好登录'),
        job('j2', '注册提示', { status: 'waiting' }),
        job('j3', '做完的', { status: 'idle' }),
      ],
    });
    await fireEvent.press(screen.getByRole('button', { name: /^全部停下/ }));
    await fireEvent.press(
      screen.getAllByRole('button', { name: '全部停下' }).at(-1)!,
    );
    expect(
      f.client.interrupt.mock.calls.map((c) => (c as unknown[])[1]),
    ).toEqual(['b1', 'j2', 'j1']);
  });

  it('say that an older Rift keeps no work to devices', async () => {
    const old = category();
    for (const k of ['repos', 'devices', 'extensions', 'bosses'] as const)
      delete old[k];
    await page([old]);
    expect(screen.getByText(/更新这台设备上的 Rift 后/)).toBeTruthy();
    expect(screen.queryByText('哪些设备能干活')).toBeNull();
  });

  it('have it begin on the server, and say why it cannot', async () => {
    const f = await page(
      [category(idle)],
      (a) => a.reply('GET', BOX, [category(idle)]),
      two,
    );
    const go = () =>
      fireEvent.press(screen.getByRole('button', { name: '让小北开始工作' }));
    expect(screen.getByRole('radio', { name: /^box/ })).toBeChecked();
    await go();
    expect(screen.getByRole('alert')).toBeTruthy();
    f.reply('POST', `${BOX}/work/boss`, boss());
    await go();
    expect(asked(f)).toContainEqual([
      'POST /v1/devices/nB/v1/categories/work/boss',
      {},
    ]);
    expect(screen).toHavePathname('/task/nB/b1');
  });

  it('move it to another device with its model', async () => {
    const at = category({ home_device_id: 'nB', bosses: [living('b1', 'nB')] });
    const f = await page([at], (a) => a.reply('GET', BOX, [at]), {
      ...two,
      tasks: [],
    });
    await act(async () => {
      f.emit('nB', {
        kind: 'task',
        task: boss({ provider_id: 'pv', model: 'm1' }),
      });
    });
    expect(screen.getByText('住在“box”，那台要开着')).toBeTruthy();
    await fireEvent.press(
      screen.getByRole('button', { name: '换一个或换设备' }),
    );
    await fireEvent.press(screen.getByRole('radio', { name: /^mbp/ }));
    expect(
      screen.getByText('这台电脑睡眠或关机时，就找不到小北了。'),
    ).toBeTruthy();
    f.reply('POST', `${CATEGORIES}/work/boss`, boss({ id: 'b2' }));
    await fireEvent.press(screen.getByRole('button', { name: '换过去' }));
    expect(asked(f)).toContainEqual([
      'POST /v1/categories/work/boss',
      { fresh: true, provider_id: 'pv', model: 'm1' },
    ]);
    expect(screen).toHavePathname('/task/nA/b2');
  });

  it('say that its device is away, and have another take over', async () => {
    await page(
      [category({ home_device_id: 'nB', bosses: [living('b1', 'nB')] })],
      undefined,
      { devices: [dev('nA', 'mbp', true), server(false)], tasks: [] },
    );
    expect(
      screen.getByRole('button', { name: 'box 离线，暂时找不到小北' }),
    ).toBeTruthy();
    await fireEvent.press(screen.getByRole('button', { name: '换到别的设备' }));
    expect(screen.getByRole('radio', { name: /^box/ })).toBeDisabled();
    expect(screen.getByRole('radio', { name: /^mbp/ })).toBeChecked();
  });

  it('have the user pick which of two to keep', async () => {
    const both = category({ bosses: [living('b1', 'nA'), living('b2', 'nB')] });
    const f = await page([both], (a) => a.reply('GET', BOX, [both]), two);
    f.reply('PUT', `${CATEGORIES}/work`, category());
    expect(screen.getByText('有 2 个小北在工作，留哪一个？')).toBeTruthy();
    await fireEvent.press(screen.getByRole('radio', { name: /^box 上的小北/ }));
    await fireEvent.press(
      screen.getByRole('button', { name: '就用 box 上的' }),
    );
    expect(puts(f)).toEqual([{ keep_boss: 'b2' }]);
  });

  it.each([
    ['a phone', phone],
    ['an unfolded phone', foldable],
    ['a tablet', tablet],
  ])('are there on %s', async (_, size) => {
    await page([category()], undefined, { size });
    expect(screen.getByText('小北在工作')).toBeTruthy();
    expect(screen.getByText('哪些设备能干活')).toBeTruthy();
  });
});

describe('which models a boss may use', () => {
  const LOGIN = 'login:claude-code';
  const provider = (id: string, name: string) => ({
    provider: {
      id,
      name,
      kind: 'api_anthropic',
      base_url: `https://api.${id}.example`,
      models: [{ id: `${id}-1`, name: `${name} Large` }],
    },
    has_key: true,
    self: { device_id: 'nA', mode: 'direct', ready: true, explicit: false },
    devices: [
      { device_id: 'nA', mode: 'direct', ready: true, explicit: false },
    ],
  });
  const knowing = (id: string, name: string, model_limits = true): Device => {
    const d = dev(id, name, true);
    return { ...d, info: { ...d.info, model_limits } };
  };
  const limited = (...sources: string[]) =>
    category({
      models: { on: true, sources: sources.map((source) => ({ source })) },
      worker_model: {},
    });
  const free = category({
    models: { on: false, sources: [] },
    worker_model: {},
  });
  const open = (list: Category[], more: Parameters<typeof begin>[0] = {}) =>
    begin({
      url: '/settings/boss-models?boss=work',
      devices: [knowing('nA', 'mbp')],
      list,
      ...more,
      prep: (f) => {
        f.client.providers.mockResolvedValue({
          providers: [provider('haitang', '海棠云'), provider('pine', '青松')],
          synced: true,
        } as never);
        f.reply('PUT', `${CATEGORIES}/work`, category());
      },
    });
  const puts = (f: App) =>
    asked(f)
      .filter(([r]) => String(r).startsWith('PUT'))
      .map(([, body]) => body);

  it('begins with what the boss uses, and has more only after a yes', async () => {
    const f = await open([free]);
    expect(screen.getByRole('radio', { name: '不限制' })).toBeChecked();
    await fireEvent.press(screen.getByRole('radio', { name: '只用选中的' }));
    expect(puts(f)).toEqual([
      { models: { on: true, sources: [{ source: LOGIN }] } },
    ]);
  });

  it('says where things go before one more may have them', async () => {
    const f = await open([limited(LOGIN)]);
    expect(
      screen.getByRole('switch', { name: 'Claude Code 登录的账号' }),
    ).toBeDisabled();
    await fireEvent.press(screen.getByRole('switch', { name: '青松' }));
    expect(screen.getByText(/对话、代码和图片发给青松/)).toBeTruthy();
    expect(screen.getByText('青松 · api.pine.example')).toBeTruthy();
    expect(puts(f)).toEqual([]);
    await fireEvent.press(screen.getByRole('button', { name: '打开青松' }));
    expect(puts(f)).toEqual([
      {
        models: {
          on: true,
          sources: [{ source: LOGIN }, { source: 'provider:pine' }],
        },
      },
    ]);
  });

  it('takes one away at once', async () => {
    const f = await open([limited(LOGIN, 'provider:pine')]);
    await fireEvent.press(screen.getByRole('switch', { name: '青松' }));
    expect(puts(f)).toEqual([
      { models: { on: true, sources: [{ source: LOGIN }] } },
    ]);
  });

  it('leaves out a device that would not keep to it', async () => {
    const f = await open([free], {
      devices: [knowing('nA', 'mbp'), knowing('nB', '旧的', false)],
    });
    await fireEvent.press(screen.getByRole('radio', { name: '只用选中的' }));
    expect(screen.getByText('“旧的”的 Rift 太旧，管不住')).toBeTruthy();
    expect(puts(f)).toEqual([]);
    await fireEvent.press(screen.getByRole('button', { name: '先停用' }));
    expect(puts(f)).toEqual([
      {
        models: { on: true, sources: [{ source: LOGIN }] },
        devices: ['nA'],
      },
    ]);
  });

  it('stops where its model was taken away, and goes on with another', async () => {
    const f = await open([limited(LOGIN, 'provider:haitang')], {
      url: '/task/nA/w1',
      tasks: [
        boss(),
        job('w1', '配说明', {
          status: 'interrupted',
          provider_id: 'pine',
          model: 'pine-1',
          kept_by: ['work'],
        }),
      ],
    });
    expect(screen.getByLabelText('停下了：青松不在小北的名单里')).toBeTruthy();
    f.reply('PUT', '/v1/devices/nA/v1/tasks/w1/provider', job('w1', '配说明'));
    await fireEvent.press(
      screen.getByRole('button', { name: '换成海棠云 Large 接着做' }),
    );
    expect(puts(f)).toEqual([{ provider_id: 'haitang', model: 'haitang-1' }]);
  });
});
