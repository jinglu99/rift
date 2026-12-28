import AsyncStorage from '@react-native-async-storage/async-storage';
import type { Event, Task, Todo } from '@shared/types';
import { router } from 'expo-router';
import { act, fireEvent, screen } from 'expo-router/testing-library';
import { ScrollView } from 'react-native';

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

it('goes to the message a search found, not to the first new one', async () => {
  const events = talk();
  await open(events, {}, `/task/nA/t1?at=${events[1].seq}`);
  expect(screen.getByTestId('target')).toHaveTextContent('答一');
});

it('counts all that was said while the page was open as seen, though the task itself was not sent again', async () => {
  const f = await open(talk().slice(0, 2), { status: 'running' });
  await more(f, says(31, '看着它说的'));
  await fireEvent.press(screen.getByLabelText('返回'));
  await act(async () => router.push('/task/nA/t1'));
  expect(screen.getByText('看着它说的')).toBeOnTheScreen();
  expect(screen.queryByTestId('target')).toBeNull();
});

describe('something major that waits for a yes, at the end', () => {
  const ask = (min: number) =>
    ({
      id: 'x',
      title: '删掉旧的登录方式',
      text: '',
      major: '收不回来',
      state: 'next',
      created_at: at(min),
      updated_at: at(min),
      version: 2,
      column: 'you',
      wait: 'major',
      ask: { task_id: 't1' },
    }) satisfies Todo;
  const boss = async (min: number, tall: number) => {
    const events = talk();
    const f = await openInW({
      devices: [dev('nA', 'mbp', true)],
      url: '/task/nA/t1',
      prep: (f) => {
        f.history('nA', 't1', events);
        f.reply('GET', '/v1/devices/nA/v1/todos?q=&ended=1', {
          todos: [ask(min)],
        });
        f.reply('GET', '/v1/devices/nA/v1/categories', []);
      },
    });
    await tell(f, { role: 'boss', category_id: 'work' });
    await wait();
    await fireEvent(feed(), 'layout', {
      nativeEvent: { layout: { x: 0, y: 0, width: 390, height: 600 } },
    });
    await fireEvent(feed(), 'contentSizeChange', 390, tall);
    await found(900);
  };

  it('is not left out of sight when it is new', async () => {
    await boss(25, 3000);
    expect(screen.queryByText('回到最新')).toBeNull();
    expect(screen.queryByTestId('target')).toBeNull();
  });

  it('leaves them at the first new message when both fit', async () => {
    await boss(25, 1440);
    expect(screen.getByTestId('target')).toHaveTextContent('答二');
    expect(screen.queryByText('回到最新')).toBeNull();
  });

  it('does not take them on when they saw it before', async () => {
    await boss(5, 3000);
    expect(screen.getByTestId('target')).toHaveTextContent('答二');
    expect(screen.getByLabelText('回到最新，有新输出')).toBeOnTheScreen();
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
  await app.set('active');
  await more(f, says(61, '离开时说的'), says(61, '又说了一句'));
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
