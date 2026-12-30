import type { Event, TaskSearchHit } from '@shared/types';
import { act, fireEvent, screen } from 'expo-router/testing-library';

import { RiftError } from '@/rift/client';
import { dev, task } from '@/test-utils/fixtures';
import { later, openApp, wait } from '@/test-utils/open-app';

beforeEach(() => void jest.useFakeTimers());
afterEach(() => void jest.useRealTimers());

const hit = (id: string, over: Partial<TaskSearchHit> = {}): TaskSearchHit => ({
  task: task(id, 'idle'),
  title_match: false,
  seq: 0,
  snippet: '',
  matches: 1,
  ...over,
});
const at = (device: string, q: string, dirs: string[] = []) =>
  `/v1/devices/${device}/v1/tasks/search?${new URLSearchParams([
    ['q', q],
    ...dirs.map((d) => ['workdir', d]),
  ])}`;
const type = async (q: string) => {
  await fireEvent.changeText(screen.getByLabelText('搜索内容'), q);
  await wait();
};
const three = [
  dev('nA', 'mbp', true),
  dev('nB', 'box', true),
  dev('nC', 'nas', false),
];

it('asks every device that is there, and shows what one has found before the rest answer', async () => {
  const slow = later<TaskSearchHit[]>();
  const f = await openApp({
    devices: three,
    prep: (f) => {
      f.reply('GET', at('nA', '重连'), [
        hit('t1', { seq: 4, snippet: '修好了重连的问题' }),
      ]);
      f.reply('GET', at('nB', '重连'), () => slow.answer);
    },
  });
  await fireEvent.press(screen.getByLabelText('搜索'));
  expect(screen).toHavePathname('/search');
  await type(' 重连 ');
  expect(screen.getByText(/修好了/)).toBeOnTheScreen();
  expect(screen.getByText('mbp · w')).toBeOnTheScreen();
  await slow.fail(new RiftError(502, '设备暂时连不上'));
  expect(screen.getByRole('alert')).toHaveTextContent(
    'box 暂时搜不到：设备暂时连不上',
  );
  expect(
    f.client.run.mock.calls.filter(([r]) => /search/.test(r.path)),
  ).toHaveLength(2);
  await type('');
  expect(screen.queryByText(/修好了/)).toBeNull();
});

it('says when nothing was found', async () => {
  await openApp({
    url: '/search',
    prep: (f) => f.reply('GET', at('nA', 'x'), null),
  });
  await type('x');
  expect(screen.getByText('没有找到相关任务。')).toBeOnTheScreen();
});

it('says which devices were not searched', async () => {
  await openApp({
    url: '/search',
    devices: three,
    prep: (f) => {
      f.reply('GET', at('nA', 'x'), []);
      f.reply('GET', at('nB', 'x'), []);
    },
  });
  await type('x');
  expect(
    screen.getByText('能搜到的设备上没有找到相关任务。'),
  ).toBeOnTheScreen();
  expect(screen.getByRole('alert')).toHaveTextContent(
    'nas 暂时搜不到：这台设备现在离线',
  );
});

it('searches one project where that is, and says which of its devices are away', async () => {
  const f = await openApp({
    devices: three,
    prep: (f) => {
      f.reply('GET', at('nA', 'x', ['/w']), [hit('t1')]);
      f.reply('GET', at('nA', 'x'), [hit('t2')]);
      f.reply('GET', at('nB', 'x'), []);
    },
  });
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
  );
  await fireEvent.press(screen.getAllByTestId('group')[0]);
  await fireEvent.press(screen.getByLabelText('搜索 w'));
  await type('x');
  expect(screen.getByRole('link', { name: '任务 t1' })).toBeOnTheScreen();
  await fireEvent.press(screen.getByLabelText(/^只搜 w/));
  await wait();
  expect(screen.getByRole('link', { name: '任务 t2' })).toBeOnTheScreen();
});

it('leads to the message that was found, and stays there', async () => {
  const events: Event[] = [1, 2, 3, 4].map((seq) => ({
    task_id: 't1',
    seq,
    ts: '',
    type: seq % 2 ? 'user_message' : 'assistant_text',
    text: `第 ${seq} 句`,
  }));
  const f = await openApp({
    url: '/search',
    prep: (f) => {
      f.history('nA', 't1', events);
      f.reply('GET', at('nA', '句'), [
        hit('t1', { seq: 2, snippet: '第 2 句' }),
      ]);
    },
  });
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
  );
  await type('句');
  await fireEvent.press(screen.getByRole('link', { name: '任务 t1' }));
  expect(screen).toHavePathname('/task/nA/t1');
  const target = screen.getByTestId('target');
  expect(target).toHaveTextContent('第 2 句');
  await fireEvent(target, 'layout', {
    nativeEvent: { layout: { x: 0, y: 900, width: 390, height: 40 } },
  });
  // Away from the newest, with the way back to it.
  expect(screen.getByText('回到最新')).toBeOnTheScreen();
  await fireEvent.press(screen.getByLabelText('返回'));
  expect(screen).toHavePathname('/search');
});
