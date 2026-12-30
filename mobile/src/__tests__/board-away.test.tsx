import AsyncStorage from '@react-native-async-storage/async-storage';
import type { Category, Todo } from '@shared/types';
import { act, fireEvent, screen, within } from 'expo-router/testing-library';

import { local } from '@/rift/local';
import { dev } from '@/test-utils/fixtures';
import { openApp } from '@/test-utils/open-app';

// What is on the board of a computer that is away (decision 0279).

const NOW = new Date('2026-12-30T14:05:00');
const DAY = 86_400_000;

beforeEach(async () => {
  jest.useFakeTimers({ now: NOW });
  local.setItem('rift.board.view', 'cards');
  local.setItem('rift.board.tab', '');
  await AsyncStorage.clear();
});
afterEach(() => void jest.useRealTimers());

const todo = (id: string, title: string, over: Partial<Todo> = {}): Todo => ({
  id,
  title,
  state: 'next',
  created_at: '2026-12-30T03:00:00Z',
  updated_at: '2026-12-30T03:00:00Z',
  version: 2,
  column: 'next',
  ...over,
});
const pay = todo('pay', '付款页改版', {
  column: 'you',
  wait: 'test',
  state: 'doing',
  ready: '打开付款页走一遍',
});
const member = todo('member', '会员等级怎么分', {
  column: 'you',
  wait: 'test',
  state: 'doing',
  category_id: 'work',
  text: '写成一页说明',
  result: '分三级',
});
const tags = todo('tags', '文章列表按标签筛选', {
  column: 'now',
  state: 'doing',
  card: { doing: '正在检查手机版' },
});
const pic = todo('pic', '图片断网后接着传', {
  column: 'now',
  shows: 'finished',
  state: 'doing',
});

const list = (id: string) => `/v1/devices/${id}/v1/todos?q=&ended=1`;
const desk = (on = true) => dev('nA', 'MacBook', on);
const study = (on = true) => dev('nB', '书房电脑', on);

type App = Awaited<ReturnType<typeof openApp>>;
type Opt = Parameters<typeof openApp>[0];
const begin = async (p: Opt = {}): Promise<App> => {
  const f = await openApp({
    devices: [desk(), study()],
    url: '/board',
    ...p,
    prep: (f) => {
      f.reply('GET', list('nA'), { todos: [pay] });
      f.reply('GET', list('nB'), { todos: [member, tags, pic] });
      f.reply('GET', '/v1/devices/nB/v1/categories', [
        { id: 'work', name: '工作', ways: { name: '小北' } } as Category,
      ]);
      p.prep?.(f);
    },
  });
  await act(async () => {});
  return f;
};
const away = (f: App) => f.setDevices([desk(), study(false)]);
const settle = (ms = 3_000) => act(async () => jest.advanceTimersByTime(ms));
const again = async (p: Opt = {}) => {
  await screen.unmount();
  return begin({ devices: [desk(), study(false)], ...p });
};
const part = (name: string) => within(screen.getByLabelText(name));
const press = (name: string | RegExp) =>
  fireEvent.press(screen.getByRole('button', { name }));
const kept = () => AsyncStorage.getItem('rift.lastboard');

const greyed = () => {
  const you = part('等你');
  expect(you.getByText('会员等级怎么分')).toBeTruthy();
  expect(you.getByText('离线前：做好了，等你看')).toBeTruthy();
  expect(you.getByText('书房电脑离线 · 14:05 看到的')).toBeTruthy();
  // Only what is on the computer that is there has buttons.
  expect(you.getAllByRole('button', { name: '没问题' })).toHaveLength(1);
  expect(part('正在做').getByText('离线前：正在检查手机版')).toBeTruthy();
  expect(part('已完成').getByText('离线前：做完了，还没检查')).toBeTruthy();
  expect(screen.queryByRole('button', { name: /^结束/ })).toBeNull();
  expect(screen.getByRole('header', { name: '有 1 件事等你' })).toBeTruthy();
  expect(
    screen.getByText(
      '「书房电脑」离线，灰的 3 件是 14:05 看到的样子。其中 1 件当时在等你，没算进这 1 件',
    ),
  ).toBeTruthy();
  expect(screen.getByRole('header', { name: '等你 1' })).toBeTruthy();
};

it('stays in its column, grey and with nothing to press, as soon as its computer goes', async () => {
  const f = await begin();
  expect(screen.getByRole('header', { name: '有 2 件事等你' })).toBeTruthy();
  expect(screen.getAllByRole('button', { name: '没问题' })).toHaveLength(2);
  await away(f);
  greyed();
});

it('is still there after the app was started again', async () => {
  const f = await begin();
  await away(f);
  await settle();
  await again();
  greyed();
});

it('says as a list which computer that is and how it was', async () => {
  local.setItem('rift.board.view', 'list');
  const f = await begin();
  // There are two, so each says where it is.
  expect(
    screen.getByRole('button', {
      name: /^付款页改版，在「MacBook」上，做好了/,
    }),
  ).toBeTruthy();
  await away(f);
  expect(
    screen.getByRole('button', {
      name: '会员等级怎么分，书房电脑离线，离线前：做好了，等你看',
    }),
  ).toBeTruthy();
});

it('can be read, and says why nothing can be pressed or asked', async () => {
  const f = await begin();
  await away(f);
  await fireEvent.press(screen.getByText('会员等级怎么分'));
  expect(screen).toHavePathname('/thing/nB/member');
  expect(screen.getByText('分三级')).toBeTruthy();
  expect(screen.getByText('「书房电脑」离线了')).toBeTruthy();
  expect(
    screen.getByText(
      '连上后才能点「没问题」。上面是今天 14:05 看到的样子，那以后可能变过。',
    ),
  ).toBeTruthy();
  for (const name of ['没问题', '还有问题', '更多', '改了什么？'])
    expect(screen.queryByRole('button', { name })).toBeNull();
  const box = screen.getByLabelText('接着聊这件事');
  expect(box.props.editable).toBe(false);
  expect(box.props.placeholder).toBe('「书房电脑」连上后才能接着聊');
});

it('is replaced by how things are now once the computer is back', async () => {
  const f = await begin();
  await away(f);
  let answer: (v: unknown) => void = () => {};
  f.reply(
    'GET',
    list('nB'),
    () => new Promise((done) => (answer = done)) as never,
  );
  await f.setDevices([desk(), study()]);
  // Not to be acted on before the computer has said how it is.
  expect(part('等你').getByText(/^书房电脑，正在读最新的/)).toBeTruthy();
  expect(screen.getAllByRole('button', { name: '没问题' })).toHaveLength(1);
  await act(async () =>
    answer({ todos: [{ ...member, title: '会员分四级', version: 3 }] }),
  );
  expect(screen.queryByText('会员等级怎么分')).toBeNull();
  expect(screen.queryByText(/离线前/)).toBeNull();
  expect(part('等你').getByText('会员分四级')).toBeTruthy();
  expect(screen.getAllByRole('button', { name: '没问题' })).toHaveLength(2);
});

it('is in no count at home either', async () => {
  const f = await begin({ url: '/' });
  expect(
    screen.getByRole('button', { name: '任务板，2 件等你，1 件在做' }),
  ).toBeTruthy();
  await away(f);
  expect(screen.getByRole('button', { name: '任务板，1 件等你' })).toBeTruthy();
});

it('says that all computers are off, and is not empty', async () => {
  const f = await begin();
  await f.setDevices([desk(false), study(false)]);
  const says = () => {
    expect(screen.getByRole('header', { name: '电脑都离线了' })).toBeTruthy();
    expect(
      screen.getByText('连上后才能处理。下面是最后看到的样子，当时有 2 件等你'),
    ).toBeTruthy();
    expect(screen.getByText('付款页改版')).toBeTruthy();
    expect(screen.getByRole('header', { name: '等你' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '没问题' })).toBeNull();
  };
  says();
  await settle();
  await again({ devices: [desk(false), study(false)] });
  says();
});

it('does not say that there is nothing while no computer is known to it', async () => {
  const f = await begin();
  await away(f);
  await settle();
  // Such as when the phone has no network as it starts.
  await again({ devices: [], serverOnline: false });
  expect(screen.getByRole('header', { name: '正在连接电脑' })).toBeTruthy();
  expect(screen.queryByText('还没有事')).toBeNull();
  expect(screen.getByText('会员等级怎么分')).toBeTruthy();
});

it('takes one line after a week, that opens, and goes after thirty days', async () => {
  const f = await begin();
  await away(f);
  await settle();
  jest.setSystemTime(NOW.getTime() + 9 * DAY);
  await again();
  expect(screen.queryByText('会员等级怎么分')).toBeNull();
  await press(
    '书房电脑 9 天没上线，12 月 30 日看到有 3 件没结束，其中 1 件在等你',
  );
  expect(
    screen.getByRole('button', {
      name: '会员等级怎么分，离线前：做好了，等你看',
    }),
  ).toBeTruthy();
  jest.setSystemTime(NOW.getTime() + 31 * DAY);
  await again();
  expect(screen.queryByText(/没上线/)).toBeNull();
  expect(screen.getByText('看不到「书房电脑」上的事：现在离线')).toBeTruthy();
});

describe('what is kept on the phone', () => {
  it('is deleted with the login, and not shown to the next', async () => {
    const f = await begin();
    await settle();
    expect(await kept()).toContain('会员等级怎么分');
    await f.login('');
    await settle(0);
    expect(await kept()).toBeNull();
    await f.login('u2');
    await f.setDevices([desk(false)]);
    expect(screen.queryByText('会员等级怎么分')).toBeNull();
  });

  it('goes with a computer that left the account', async () => {
    const f = await begin();
    await away(f);
    await settle();
    f.client.accessibleDevices.mockResolvedValue([
      { device_id: 'nA' } as never,
    ]);
    await f.setDevices([desk()]);
    await settle();
    expect(screen.queryByText('会员等级怎么分')).toBeNull();
    expect(await kept()).not.toContain('会员等级怎么分');
  });

  it('is nothing of a computer somebody else shares', async () => {
    const f = await begin();
    await f.setDevices([desk(), { ...study(false), mine: false }]);
    await settle();
    expect(screen.queryByText('会员等级怎么分')).toBeNull();
    expect(await kept()).not.toContain('会员等级怎么分');
  });
});
