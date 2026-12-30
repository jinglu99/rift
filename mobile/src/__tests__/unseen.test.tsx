import AsyncStorage from '@react-native-async-storage/async-storage';
import type { Event, Task, Todo } from '@shared/types';
import { router } from 'expo-router';
import { act, fireEvent, screen } from 'expo-router/testing-library';
import { ScrollView, StyleSheet } from 'react-native';

import { RiftError } from '@/rift/client';
import { fakeAppState } from '@/test-utils/app-state';
import { dev, task } from '@/test-utils/fixtures';
import { openInW, wait } from '@/test-utils/open-app';

const now = new Date('2026-12-28T10:30:00');
let app: ReturnType<typeof fakeAppState> | undefined;
let seq = 0;
beforeEach(async () => {
  seq = 0;
  jest.useFakeTimers({ now });
  // The phone has kept what was looked at for longer than any of this.
  await AsyncStorage.setItem(
    'rift.seen',
    JSON.stringify({ user: 'u1', since: Date.parse(at(-60)), at: {} }),
  );
});
afterEach(() => {
  app?.restore();
  app = undefined;
  jest.useRealTimers();
});

const at = (min: number) =>
  new Date(now.getTime() - 60 * 60_000 + min * 60_000).toISOString();
const says = (min: number, text: string, over: Partial<Event> = {}): Event => ({
  task_id: 't1',
  seq: ++seq,
  ts: at(min),
  type: 'assistant_text',
  text,
  ...over,
});
const asks = (min: number, text: string) =>
  says(min, text, { type: 'user_message' });

type Fake = Awaited<ReturnType<typeof openInW>>;
const tell = (f: Fake, over: Partial<Task> = {}) =>
  act(async () =>
    f.emit('nA', {
      kind: 'task',
      // What was looked at last, at minute 10, comes from another device.
      task: task('t1', over.status ?? 'idle', {
        created_at: at(0),
        updated_at: at(30),
        seen_at: at(10),
        ...over,
      }),
    }),
  );
const open = async (
  events: Event[],
  over: Partial<Task> = {},
  url = '/task/nA/t1',
) => {
  const f = await openInW({
    devices: [dev('nA', 'mbp', true)],
    url,
    prep: (f) => f.history('nA', 't1', events),
  });
  await tell(f, over);
  return f;
};
const more = (f: Fake, ...events: Event[]) =>
  act(async () => {
    for (const event of events) f.emit('nA', { kind: 'event', event });
  });

const feed = () => screen.getByTestId('feed');
// Where the block to start from turns out to be.
const found = (y: number) =>
  fireEvent(screen.getByTestId('target'), 'layout', {
    nativeEvent: { layout: { x: 0, y, width: 390, height: 40 } },
  });
const moved = (y: number, tall: number) => ({
  nativeEvent: {
    contentOffset: { x: 0, y },
    contentSize: { width: 390, height: tall },
    layoutMeasurement: { width: 390, height: 600 },
  },
});
const talk = () => [
  asks(1, '问一'),
  says(5, '答一'),
  says(20, '答二'),
  says(30, '答三'),
];

it('starts at the first message that was not seen, and what comes in does not move it on', async () => {
  const f = await open(talk(), { status: 'running' });
  expect(screen.getByTestId('target')).toHaveTextContent('答二');
  await found(900);
  expect(screen.getByLabelText('回到最新，有新输出')).toBeOnTheScreen();
  await fireEvent.scroll(feed(), moved(820, 3000));
  await more(f, says(31, '答四'));
  expect(screen.getByText('回到最新')).toBeOnTheScreen();
  await fireEvent.press(screen.getByText('回到最新'));
  expect(screen.queryByText('回到最新')).toBeNull();
  // From here on it goes along.
  await fireEvent.scroll(feed(), moved(2400, 3000));
  await more(f, says(32, '答五'));
  expect(screen.queryByText('回到最新')).toBeNull();
});

it('does not go along even when all of it fits, until the reader says so', async () => {
  const f = await open(talk(), { status: 'running' });
  await found(100);
  const toEnd = jest
    .spyOn(ScrollView.prototype, 'scrollToEnd')
    .mockImplementation(() => {});
  toEnd.mockClear();
  await fireEvent.scroll(feed(), moved(20, 620));
  expect(screen.queryByText('回到最新')).toBeNull();
  await more(f, says(31, '答四'));
  await fireEvent(feed(), 'contentSizeChange', 390, 1500);
  await wait();
  expect(toEnd).not.toHaveBeenCalled();
  toEnd.mockRestore();
  expect(screen.getByLabelText('回到最新，有新输出')).toBeOnTheScreen();
  // Scrolled down to the end by hand, it does.
  await fireEvent(feed(), 'scrollBeginDrag', moved(20, 1500));
  await fireEvent.scroll(feed(), moved(900, 1500));
  expect(screen.queryByText('回到最新')).toBeNull();
});

it('stays at the newest when there is nothing new, or only what the user wrote', async () => {
  await open([...talk().slice(0, 2), asks(20, '在电脑上问的')]);
  expect(screen.getByText('在电脑上问的')).toBeOnTheScreen();
  expect(screen.queryByTestId('target')).toBeNull();
});

it('loads older pages until it is found', async () => {
  const events = [
    says(5, '看过的'),
    ...Array.from({ length: 150 }, (_, i) => says(20, `新的 ${i + 1}`)),
  ];
  const f = await open(events);
  await wait();
  expect(f.stream('nA')?.earlier).toEqual(['t1@52']);
  expect(screen.getByTestId('target')).toHaveTextContent('新的 1');
});

it('goes no further once the reader scrolls', async () => {
  const f = await openInW({
    devices: [dev('nA', 'mbp', true)],
    url: '/task/nA/t1',
    prep: (f) =>
      f.history(
        'nA',
        't1',
        Array.from({ length: 150 }, (_, i) => says(20, `新的 ${i + 1}`)),
      ),
  });
  let done: () => void = () => {};
  f.stream('nA');
  const stream = f.client.events.mock.results[0].value;
  const load = stream.loadEarlier;
  stream.loadEarlier = async (id: string, before: number) => {
    await new Promise<void>((r) => (done = r));
    await load(id, before);
  };
  await tell(f);
  expect(screen.getByText('正在加载对话记录…')).toBeOnTheScreen();
  await fireEvent(feed(), 'scrollBeginDrag', moved(500, 3000));
  await act(async () => done());
  expect(screen.queryByTestId('target')).toBeNull();
});

it('goes to the message a search found, not to the first new one, and does not go along from there', async () => {
  const events = talk();
  const f = await open(
    events,
    { status: 'running' },
    `/task/nA/t1?at=${events[1].seq}`,
  );
  expect(screen.getByTestId('target')).toHaveTextContent('答一');
  await found(100);
  // It is at the end all the same.
  await fireEvent.scroll(feed(), moved(20, 620));
  await more(f, says(31, '答四'));
  await fireEvent(feed(), 'contentSizeChange', 390, 1500);
  expect(screen.getByLabelText('回到最新，有新输出')).toBeOnTheScreen();
});

it('counts all that was said while the page was open as seen, though the task itself was not sent again', async () => {
  const f = await open(talk().slice(0, 2), { status: 'running' });
  await more(f, says(31, '看着它说的'));
  await fireEvent.press(screen.getByLabelText('返回'));
  await act(async () => router.push('/task/nA/t1'));
  expect(screen.getByText('看着它说的')).toBeOnTheScreen();
  expect(screen.queryByTestId('target')).toBeNull();
});

describe('the line above what is new', () => {
  const line = () => screen.queryByText('以下是新消息');
  type Node = ReturnType<typeof feed>;
  const texts = (e: Node | string): string[] =>
    typeof e === 'string' ? [e] : e.children.flatMap(texts);
  // The answers and the line, from the top.
  const order = () =>
    texts(feed()).filter((s) => /^(答.|以下是新消息)$/.test(s));

  it('stays while they read and more comes in, and is gone the next time', async () => {
    const f = await open(talk(), { status: 'running' });
    expect(order()).toEqual(['答一', '以下是新消息', '答二', '答三']);
    await found(900);
    await more(f, says(31, '答四'));
    await fireEvent.press(screen.getByText('回到最新'));
    expect(order()).toEqual(['答一', '以下是新消息', '答二', '答三', '答四']);
    await fireEvent.press(screen.getByLabelText('返回'));
    await act(async () => router.push('/task/nA/t1'));
    expect(screen.getByText('答四')).toBeOnTheScreen();
    expect(line()).toBeNull();
  });

  it('is not there when nothing is new, nor for what comes in while they look', async () => {
    const f = await open(talk().slice(0, 2), { status: 'running' });
    await more(f, says(31, '看着它说的'));
    expect(screen.getByText('看着它说的')).toBeOnTheScreen();
    expect(line()).toBeNull();
  });

  it('is there as well for who was led elsewhere', async () => {
    await open(talk(), { status: 'waiting' }, '/task/nA/t1?at=asked');
    expect(screen.queryByTestId('target')).toBeNull();
    expect(order()).toEqual(['答一', '以下是新消息', '答二', '答三']);
  });

  it('is above what was missed while the app was in the background', async () => {
    app = fakeAppState();
    const f = await open(talk().slice(0, 2), { status: 'running' });
    await app.set('background');
    await wait(60_000);
    await app.set('active');
    await more(f, says(61, '答二'));
    expect(order()).toEqual(['答一', '以下是新消息', '答二']);
  });
});

describe('left before all of it was read', () => {
  // The feed shows 600 of 3000, and each answer takes 400.
  const lay = async (blocks: Record<string, number>, y: number) => {
    await fireEvent(feed(), 'layout', {
      nativeEvent: { layout: { x: 0, y: 0, width: 390, height: 600 } },
    });
    await fireEvent(feed(), 'contentSizeChange', 390, 3000);
    for (const [text, top] of Object.entries(blocks))
      await fireEvent(screen.getByText(text), 'layout', {
        nativeEvent: { layout: { x: 0, y: top, width: 390, height: 400 } },
      });
    await found(y);
  };
  const back = async () => {
    await fireEvent.press(screen.getByLabelText('返回'));
    await act(async () => router.push('/task/nA/t1'));
  };

  it('goes on from there, and is not marked as new any more', async () => {
    await open(talk());
    // The first of the two was in sight as a whole, the second was not.
    await lay({ 答二: 900, 答三: 1300 }, 900);
    await back();
    expect(screen.getByTestId('target')).toHaveTextContent('答三');
  });

  it('is kept from the moment it opens, should the app end there', async () => {
    const f = await open(talk().slice(0, 2));
    await fireEvent.press(screen.getByLabelText('返回'));
    await more(f, says(3601, '后来说的'));
    const ended = new Date(now.getTime() + 60_000).toISOString();
    await tell(f, { updated_at: ended });
    await act(async () => router.push('/task/nA/t1'));
    expect(screen.getByTestId('target')).toHaveTextContent('后来说的');
    const kept = JSON.parse((await AsyncStorage.getItem('rift.seen'))!);
    expect(kept.at['nA/t1'].to).toBeLessThan(Date.parse(ended));
  });

  it('starts at the newest once it was looked at on another device since', async () => {
    const f = await open(talk());
    await lay({ 答二: 900, 答三: 1300 }, 900);
    await fireEvent.press(screen.getByLabelText('返回'));
    const later = new Date(now.getTime() + 60_000).toISOString();
    await tell(f, { seen_at: at(30), opened_at: later });
    await act(async () => router.push('/task/nA/t1'));
    expect(screen.getByText('答三')).toBeOnTheScreen();
    expect(screen.queryByTestId('target')).toBeNull();
  });

  it('starts at the newest once they went to the end', async () => {
    await open(talk());
    await lay({ 答二: 900, 答三: 1300 }, 900);
    await fireEvent.press(screen.getByText('回到最新'));
    await back();
    expect(screen.getByText('答三')).toBeOnTheScreen();
    expect(screen.queryByTestId('target')).toBeNull();
  });
});

it('starts at the newest of a task from before anything was kept', async () => {
  await open(talk(), {
    seen_at: undefined,
    created_at: at(-90),
  });
  expect(screen.getByText('答三')).toBeOnTheScreen();
  expect(screen.queryByTestId('target')).toBeNull();
});

it('shows nothing before it is known where to start', async () => {
  const hidden = () => StyleSheet.flatten(feed().props.style).opacity === 0;
  await open(talk());
  expect(hidden()).toBe(true);
  await found(900);
  expect(hidden()).toBe(false);
});

it('says at the top why older messages could not be loaded, and goes on once they are', async () => {
  const f = await openInW({
    devices: [dev('nA', 'mbp', true)],
    url: '/task/nA/t1',
    prep: (f) =>
      f.history('nA', 't1', [
        says(5, '看过的'),
        ...Array.from({ length: 150 }, (_, i) => says(20, `新的 ${i + 1}`)),
      ]),
  });
  const stream = f.client.events.mock.results[0].value;
  const load = stream.loadEarlier;
  stream.loadEarlier = async () => {
    throw new RiftError(500, '断了');
  };
  await tell(f);
  await wait();
  expect(screen.getByText('没能加载更早的消息：断了')).toBeOnTheScreen();
  expect(screen.getByTestId('target')).toHaveTextContent('新的 51');
  stream.loadEarlier = load;
  await fireEvent.press(screen.getByRole('button', { name: '重试' }));
  await wait();
  expect(screen.getByTestId('target')).toHaveTextContent('新的 1');
});

it('stays at the end when the keyboard comes up or the device is folded, also after it was led there', async () => {
  await open(talk(), { status: 'running' });
  const size = (height: number) =>
    fireEvent(feed(), 'layout', {
      nativeEvent: { layout: { x: 0, y: 0, width: 390, height } },
    });
  await size(600);
  await fireEvent(feed(), 'contentSizeChange', 390, 1200);
  await found(680);
  const toEnd = jest
    .spyOn(ScrollView.prototype, 'scrollToEnd')
    .mockImplementation(() => {});
  toEnd.mockClear();
  await size(300);
  expect(toEnd).toHaveBeenCalled();
  // Further up, nothing moves them.
  await fireEvent(feed(), 'scrollBeginDrag', moved(600, 1200));
  await fireEvent.scroll(feed(), moved(100, 1200));
  await wait();
  toEnd.mockClear();
  await size(600);
  await wait();
  expect(toEnd).not.toHaveBeenCalled();
  toEnd.mockRestore();
});

it('stops at the head of folded steps, not within them', async () => {
  const step = (min: number, i: number) =>
    says(min, '', {
      type: 'tool_call',
      tool: 'Bash',
      tool_use_id: `u${i}`,
      input: { command: `make ${i}` },
    });
  await open([
    asks(1, '问一'),
    ...Array.from({ length: 5 }, (_, i) => step(5, i)),
    ...Array.from({ length: 40 }, (_, i) => step(20, i + 5)),
    says(30, '都做完了'),
  ]);
  expect(screen.getByTestId('target')).toHaveTextContent(/45/);
});

describe('something major that waits for a yes, at the end', () => {
  const ask = (id: string, title: string, min: number): Todo => ({
    id,
    title,
    text: '',
    major: '收不回来',
    state: 'next',
    created_at: at(min),
    updated_at: at(min),
    version: 2,
    column: 'you',
    wait: 'major',
    ask: { task_id: 't1' },
  });
  const layout = (y: number, height: number) => ({
    nativeEvent: { layout: { x: 0, y, width: 390, height } },
  });
  // The feed shows 600, what is new starts at 900 and the cards at cards.
  const boss = async (
    todos: Todo[],
    { tall, cards }: { tall: number; cards: number },
  ) => {
    const events = talk();
    const f = await openInW({
      devices: [dev('nA', 'mbp', true)],
      url: '/task/nA/t1',
      prep: (f) => {
        f.history('nA', 't1', events);
        f.reply('GET', '/v1/devices/nA/v1/todos?q=&ended=1', { todos });
        f.reply('GET', '/v1/devices/nA/v1/categories', []);
      },
    });
    await tell(f, { role: 'boss', category_id: 'work' });
    await wait();
    await fireEvent(feed(), 'layout', layout(0, 600));
    await fireEvent(feed(), 'contentSizeChange', 390, tall);
    await fireEvent(
      screen.getByLabelText('等你批准'),
      'layout',
      layout(cards, 900),
    );
    for (const [i, t] of todos.entries())
      await fireEvent(
        screen.getByTestId(`ask ${t.id}`),
        'layout',
        layout(30 + i * 400, 380),
      );
    await found(900);
    return f;
  };
  const one = [ask('x', '删掉旧的登录方式', 25)];
  const two = [...one, ask('y', '换掉域名', 26)];

  it('leaves them at the first new message, and says how many there are below', async () => {
    await boss(one, { tall: 3000, cards: 2600 });
    expect(screen.getByTestId('target')).toHaveTextContent('答二');
    expect(
      screen.getByRole('button', { name: '有 1 件等你批准' }),
    ).toBeTruthy();
    expect(screen.queryByText('回到最新')).toBeNull();
    // Once its card is in sight, it is as ever.
    await fireEvent.scroll(feed(), moved(2150, 3000));
    expect(screen.queryByText('有 1 件等你批准')).toBeNull();
    expect(screen.getByText('回到最新')).toBeOnTheScreen();
  });

  it('is there for what they saw before as well', async () => {
    await boss([ask('x', '删掉旧的登录方式', 5)], { tall: 3000, cards: 2600 });
    expect(screen.getByText('有 1 件等你批准')).toBeOnTheScreen();
  });

  it('does not ask for a way down when the card is in sight', async () => {
    await boss(one, { tall: 1420, cards: 1040 });
    expect(screen.queryByText('有 1 件等你批准')).toBeNull();
    expect(screen.queryByText('回到最新')).toBeNull();
  });

  it('leads to the first of several, and approves nothing', async () => {
    const f = await boss(two, { tall: 3600, cards: 2600 });
    const to = jest
      .spyOn(ScrollView.prototype, 'scrollTo')
      .mockImplementation(() => {});
    await fireEvent.press(
      screen.getByRole('button', { name: '有 2 件等你批准' }),
    );
    expect(to).toHaveBeenCalledWith({ y: 2550, animated: true });
    to.mockRestore();
    const asked = (f.client.run.mock.calls as [{ method: string }][]).filter(
      ([r]) => r.method !== 'GET' && JSON.stringify(r).includes('todos'),
    );
    expect(asked).toEqual([]);
    expect(screen.getByText('以下是新消息')).toBeOnTheScreen();
  });

  it('goes to the end, and along from there, when the card is at the very end', async () => {
    await boss(one, { tall: 3000, cards: 2600 });
    await fireEvent.press(screen.getByText('有 1 件等你批准'));
    expect(screen.queryByText('有 1 件等你批准')).toBeNull();
    expect(screen.queryByText('回到最新')).toBeNull();
  });
});

describe('led to what it asks', () => {
  const url = '/task/nA/t1?at=asked';

  it('is at the end while the task waits', async () => {
    await open(talk(), { status: 'waiting' }, url);
    expect(screen.queryByTestId('target')).toBeNull();
  });

  it('is at the first new message when it does not', async () => {
    await open(talk(), {}, url);
    expect(screen.getByTestId('target')).toHaveTextContent('答二');
  });

  it('is still the same page when it was open already', async () => {
    await open(talk().slice(0, 2));
    await act(async () => router.navigate('/task/nA/t1?at=asked'));
    expect(screen.getAllByTestId('feed')).toHaveLength(1);
    await fireEvent.press(screen.getByLabelText('返回'));
    expect(screen).toHavePathname('/');
  });
});

it('starts at what was missed while the app was in the background', async () => {
  app = fakeAppState();
  const f = await open(talk().slice(0, 2), { status: 'running' });
  expect(screen.queryByTestId('target')).toBeNull();
  await app.set('background');
  await wait(60_000);
  const toEnd = jest
    .spyOn(ScrollView.prototype, 'scrollToEnd')
    .mockImplementation(() => {});
  toEnd.mockClear();
  await app.set('active');
  await more(f, says(61, '离开时说的'), says(61, '又说了一句'));
  await fireEvent(feed(), 'contentSizeChange', 390, 1500);
  // Not by way of the end.
  expect(toEnd).not.toHaveBeenCalled();
  toEnd.mockRestore();
  expect(screen.getByTestId('target')).toHaveTextContent('离开时说的');
});

it('leaves a reader further up where they are when they come back', async () => {
  app = fakeAppState();
  const f = await open(talk().slice(0, 2), { status: 'running' });
  await fireEvent.scroll(feed(), moved(2400, 3000));
  await fireEvent.scroll(feed(), moved(500, 3000));
  await app.set('background');
  await app.set('active');
  await more(f, says(61, '离开时说的'));
  expect(screen.queryByTestId('target')).toBeNull();
});

it('goes along again when nothing was missed in the background', async () => {
  app = fakeAppState();
  const f = await open(talk().slice(0, 2), { status: 'running' });
  await app.set('background');
  await app.set('active');
  await wait(6000);
  await more(f, says(3700, '回来以后说的'));
  expect(screen.queryByTestId('target')).toBeNull();
  expect(screen.queryByText('回到最新')).toBeNull();
});

describe('what was on screen as a whole', () => {
  const said = (f: Fake) =>
    f.client.setSeen.mock.calls
      .map(([, , req]) => req.shown)
      .filter((shown) => !!shown)
      .flat();
  const place = async (text: string, y: number, height: number) =>
    fireEvent(screen.getByText(text), 'layout', {
      nativeEvent: { layout: { x: 0, y, width: 390, height } },
    });
  const show = async (events: Event[], over: Partial<Task>) => {
    const f = await open(events, over);
    await fireEvent(feed(), 'layout', {
      nativeEvent: { layout: { x: 0, y: 0, width: 390, height: 600 } },
    });
    await fireEvent(feed(), 'contentSizeChange', 390, 3000);
    return f;
  };

  it('is told of what a boss gave away, once each reply was', async () => {
    const events = talk();
    const f = await show(events, { parent_task_id: 'b1' });
    await place('答二', 900, 400);
    await place('答三', 1300, 1000);
    await found(900);
    // In sight are 820 to 1420: all of one reply, and how the next begins.
    await fireEvent.scroll(feed(), moved(820, 3000));
    await wait(1_100);
    expect(said(f)).toEqual([events[2].seq]);
    await fireEvent.scroll(feed(), moved(1750, 3000));
    await wait(1_100);
    expect(said(f)).toEqual([events[2].seq, events[3].seq]);
    await wait(5_000);
    expect(said(f)).toHaveLength(2);
  });

  it('is not told while the app is in the background, or of any other task', async () => {
    app = fakeAppState();
    const events = talk();
    const f = await show(events, { parent_task_id: 'b1' });
    await app.set('background');
    await place('答二', 900, 400);
    await found(900);
    await fireEvent.scroll(feed(), moved(820, 3000));
    await wait(5_000);
    expect(said(f)).toEqual([]);

    const own = await show(talk(), {});
    await place('答二', 900, 400);
    await found(900);
    await fireEvent.scroll(feed(), moved(820, 3000));
    await wait(5_000);
    expect(said(own)).toEqual([]);
  });
});
