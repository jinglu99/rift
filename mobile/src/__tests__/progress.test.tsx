import type { Category, Event, MessageFrom, TurnWord } from '@shared/types';
import { act, fireEvent, screen } from 'expo-router/testing-library';

import { dev, task } from '@/test-utils/fixtures';
import { openApp } from '@/test-utils/open-app';

let seq = 0;
const ev = (type: Event['type'], over: Partial<Event> = {}): Event => ({
  task_id: 'b1',
  seq: ++seq,
  ts: new Date(Date.UTC(2026, 11, 31, 6, seq)).toISOString(),
  type,
  ...over,
});
beforeEach(() => {
  seq = 0;
  jest.useFakeTimers();
});
afterEach(() => void jest.useRealTimers());

const done = (task_id: string, title: string): MessageFrom => ({
  task_id,
  title,
  kind: 'done',
});
const turn = (word: TurnWord | undefined, says: string, by: MessageFrom) => [
  ev('user_message', { text: '结果', from: [by] }),
  ev('assistant_text', { text: says }),
  ev('turn_done', word ? { word } : {}),
];
const login = done('t_a1', '登录页白屏');
const page = done('t_ff', '首页提速');
const talk = () => [
  ev('user_message', { text: '白屏修一下，首页太慢' }),
  ev('assistant_text', { text: '都派出去了，好了叫你试。' }),
  ev('turn_done'),
  ...turn('progress', '白屏改好了。原因是缓存没清', login),
  ...turn('progress', '首页快了一半', page),
];

async function open(events: Event[], at = '') {
  const f = await openApp({
    devices: [dev('nA', 'mbp', true)],
    url: `/task/nA/b1${at}`,
    prep: (f) => {
      f.history('nA', 'b1', events);
      f.reply('GET', '/v1/devices/nA/v1/categories', [
        { id: 'work', name: '工作', ways: { name: '小北' } } as Category,
      ]);
    },
  });
  await act(async () => {
    for (const t of [
      task('b1', 'idle', { title: '小北', role: 'boss', category_id: 'work' }),
      task('t_a1', 'idle', { title: '登录页白屏', parent_task_id: 'b1' }),
    ])
      f.emit('nA', { kind: 'task', task: t });
  });
  return f;
}
const line = (text: string) => screen.getByRole('button', { name: text });

describe('what a boss does that asks nothing of the user, on the phone', () => {
  it('is one line, then each turn with the way to its task, then all of one', async () => {
    await open(talk());
    const head = line('进展，2 条，最近：首页快了一半');
    expect(screen.queryByText('白屏改好了')).toBeNull();
    expect(screen.queryByText(/这一轮做完了/)).toBeNull();
    await fireEvent.press(head);
    expect(screen.getByText('白屏改好了')).toBeOnTheScreen();
    expect(screen.queryByText(/原因是缓存没清/)).toBeNull();
    // The other one is not there to go to.
    expect(screen.getAllByText('任务')).toHaveLength(1);

    await fireEvent.press(screen.getByRole('button', { name: /白屏改好了$/ }));
    expect(screen.getByText(/原因是缓存没清/)).toBeOnTheScreen();
    expect(screen.getByText('「登录页白屏」这一轮做完了')).toBeOnTheScreen();
    await fireEvent.press(head);
    expect(screen.queryByText('白屏改好了')).toBeNull();

    await fireEvent.press(head);
    await fireEvent.press(
      screen.getAllByRole('button', { name: '打开任务「登录页白屏」' })[0],
    );
    expect(screen).toHavePathname('/task/nA/t_a1');
  });

  it('is kept up in place, and leaves what is for the user below it', async () => {
    const f = await open(talk());
    const [report, says, over] = turn('ready', '登录页好了，多刷新几次', login);
    await act(async () => {
      for (const e of turn('progress', '两件合好了', page))
        f.emit('nA', { kind: 'event', event: e });
    });
    expect(line('进展，3 条，最近：两件合好了')).toBeOnTheScreen();
    await act(async () => {
      for (const e of [report, says, over])
        f.emit('nA', { kind: 'event', event: { ...e, seq: ++seq } });
    });
    expect(line('进展，3 条，最近：两件合好了')).toBeOnTheScreen();
    expect(screen.getByText('可以试了')).toBeOnTheScreen();
    expect(screen.getByText('登录页好了，多刷新几次')).toBeOnTheScreen();
  });

  it('begins with the latest five of many, and shows the rest on a tap', async () => {
    const before = talk().slice(0, 3);
    const many = Array.from({ length: 8 }, (_, i) =>
      turn('progress', `第 ${i} 步好了`, page),
    );
    await open([...before, ...many.flat()]);
    await fireEvent.press(line('进展，8 条，最近：第 7 步好了'));
    expect(screen.queryByText('第 2 步好了')).toBeNull();
    expect(screen.getByText('第 3 步好了')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText(/^更早的 3 条，从/));
    expect(screen.getByText('第 0 步好了')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText(/^更早的 3 条，从/));
    expect(screen.queryByText('第 0 步好了')).toBeNull();
  });

  it('shows three of many things that wait for the user, and says of how many more', async () => {
    const text = [0, 1, 2, 3, 4, 5, 6]
      .map((i) => `## 第 ${i} 件好了\n${i === 5 ? '用哪张？' : '试一下'}`)
      .join('\n\n');
    await open([...talk(), ...turn('ready', text, page)]);
    expect(screen.getByText('第 5 件好了')).toBeOnTheScreen();
    expect(screen.queryByText('第 2 件好了')).toBeNull();
    await fireEvent.press(screen.getByText('还有 4 件'));
    expect(screen.getByText('第 6 件好了')).toBeOnTheScreen();
    expect(screen.queryByText('还有 4 件')).toBeNull();
  });

  it('opens for one who is led to what is in it', async () => {
    await open(talk(), '?at=5');
    expect(screen.getByText(/原因是缓存没清/)).toBeOnTheScreen();
  });

  it('shows all as before from a device that says nothing of it', async () => {
    await open([
      ...talk().slice(0, 3),
      ...turn(undefined, '白屏改好了', login),
      ...turn(undefined, '首页快了一半', page),
    ]);
    expect(screen.queryByText('进展')).toBeNull();
    expect(screen.getByText('白屏改好了')).toBeOnTheScreen();
    expect(screen.getByText('首页快了一半')).toBeOnTheScreen();
  });
});
