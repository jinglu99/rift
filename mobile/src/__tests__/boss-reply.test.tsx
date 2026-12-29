import { splitMessage } from '@shared/pasted';
import type { Category, Event, MessageFrom, Task } from '@shared/types';
import { act, fireEvent, screen, within } from 'expo-router/testing-library';
import { StyleSheet } from 'react-native';

import { dev, task } from '@/test-utils/fixtures';
import { openApp, wait } from '@/test-utils/open-app';

const mockCopied = jest.fn();
jest.mock('expo-clipboard', () => ({
  setStringAsync: async (t: string) => void mockCopied(t),
}));

let seq = 0;
const ev = (type: Event['type'], over: Partial<Event> = {}): Event => ({
  task_id: 'b1',
  seq: ++seq,
  ts: '2026-12-29T06:00:00Z',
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
const TWO =
  '都有结果了。\n\n## [登录修好了](rift-task:t_a1)\n旧缓存清掉了\n\n## [短信换好了](rift-task:t_ff)\n便宜一半';
const turn = (text: string, from: MessageFrom[], said = 'x') => [
  ev('user_message', { text: said, from }),
  ev('assistant_text', { text }),
  ev('turn_done'),
];

async function open(events: Event[], over: Partial<Task> = {}) {
  const f = await openApp({
    devices: [dev('nA', 'mbp', true)],
    url: '/task/nA/b1',
    prep: (f) => {
      f.history('nA', 'b1', events);
      f.reply('GET', '/v1/devices/nA/v1/categories', [
        { id: 'work', name: '工作', ways: { name: '小北' } } as Category,
      ]);
    },
  });
  await act(async () => {
    for (const t of [
      task('b1', 'idle', {
        title: '小北',
        role: 'boss',
        category_id: 'work',
        ...over,
      }),
      task('t_a1', 'idle', { title: '登录', parent_task_id: 'b1' }),
    ])
      f.emit('nA', { kind: 'task', task: t });
  });
  return f;
}
const press = (name: string) =>
  fireEvent.press(screen.getByRole('button', { name }));

describe('what a boss says on the phone', () => {
  it('quotes one thing of several, and leads to its task', async () => {
    const f = await open(
      turn(TWO, [done('t_a1', '登录'), done('t_ff', '短信')]),
    );
    expect(screen.queryByText(/rift-task/)).toBeNull();
    expect(screen.getAllByLabelText('小北说')).toHaveLength(1);
    expect(screen.getAllByLabelText('引用这一件')).toHaveLength(2);
    expect(screen.getByText('引用全部')).toBeOnTheScreen();

    const second = within(screen.getByLabelText('短信换好了'));
    // There is no such task.
    expect(second.queryByText('任务')).toBeNull();
    await fireEvent.press(second.getByLabelText('引用这一件'));
    await fireEvent.changeText(screen.getByLabelText('消息'), '可以');
    await press('发送');
    const [, , req] = f.client.send.mock.lastCall as unknown as [
      string,
      string,
      { text: string },
    ];
    expect(splitMessage(req.text).quotes).toMatchObject([
      { by: '小北', text: '## [短信换好了](rift-task:t_ff)\n便宜一半' },
    ]);

    await press('打开任务「登录」');
    expect(screen).toHavePathname('/task/nA/t_a1');
  });

  it('shows what the user had asked for above each thing, and leads there and back', async () => {
    const said = ev('user_message', { text: '登录页打开是白的' });
    const more = ev('user_message', { text: '短信换一家' });
    const last = ev('user_message', { text: '要便宜的' });
    const words = (e: Event) => ({ seq: e.seq, ts: e.ts, text: e.text! });
    const [report, ...rest] = turn(TWO, [
      done('t_a1', '登录'),
      done('t_ff', '短信'),
    ]);
    await open([
      said,
      more,
      last,
      ev('turn_done'),
      {
        ...report,
        asked: [
          { task_id: 't_a1', words: [words(said)] },
          { task_id: 't_ff', words: [words(more), words(last)] },
        ],
      },
      ...rest,
    ]);
    const first = within(screen.getByLabelText('登录修好了'));
    const second = within(screen.getByLabelText('短信换好了'));
    expect(first.getByText('登录页打开是白的')).toBeOnTheScreen();
    // On a phone, one that may grow gets as high as the whole conversation. Heights are not worked out here.
    const style = StyleSheet.flatten(
      first.getByLabelText('你说的：登录页打开是白的').props.style,
    );
    expect(style).toMatchObject({ minHeight: 50 });
    expect(style.flexGrow ?? 0).toBe(0);
    expect(style.flex).toBeUndefined();
    expect(second.queryByText('要便宜的')).toBeNull();
    await fireEvent.press(
      second.getByLabelText('你说的：短信换一家，后来又补充 1 句'),
    );
    expect(second.getByText('要便宜的')).toBeOnTheScreen();

    expect(screen.queryByText('回到刚才的位置')).toBeNull();
    await fireEvent.press(first.getByLabelText('你说的：登录页打开是白的'));
    await fireEvent.press(screen.getByText('回到刚才的位置'));
  });

  it('shows none when nobody knows of any', async () => {
    await open(turn(TWO, [done('t_a1', '登录'), done('t_ff', '短信')]));
    expect(screen.queryByLabelText(/^你说的/)).toBeNull();
  });

  it('takes only the thing that is held, and copies it without the number of its task', async () => {
    await open(turn(TWO, []));
    await fireEvent(screen.getByText('旧缓存清掉了'), 'longPress');
    await fireEvent.press(screen.getByText('引用'));
    await fireEvent.press(
      screen.getByLabelText('引用，小北：登录修好了：旧缓存清掉了'),
    );
    await fireEvent.press(screen.getByText('复制'));
    expect(mockCopied).toHaveBeenLastCalledWith('## 登录修好了\n旧缓存清掉了');
  });

  it('shows no number of a task in a quote, in full or in the list to choose from', async () => {
    const f = await open(
      turn(
        '## 登录修好了（rift-task:t_a1）\n\n1. 旧缓存清掉了（rift-task:t_a1）\n\n## 短信换好了 [任务](rift-task:t_ff)\n便宜一半',
        [],
      ),
    );
    await press('引用全部');
    expect(screen.queryByText(/rift-task/)).toBeNull();
    await fireEvent.press(
      screen.getByLabelText(
        '引用，小北：登录修好了：1. 旧缓存清掉了 短信换好了 便宜一半',
      ),
    );
    const whole = within(screen.getByLabelText('引用的内容'));
    expect(whole.getByText('旧缓存清掉了')).toBeOnTheScreen();
    expect(whole.queryByText(/rift-task|任务/)).toBeNull();
    await press('关闭弹窗');

    // The agent still gets it as it was written.
    await fireEvent.changeText(screen.getByLabelText('消息'), '可以');
    await press('发送');
    const [, , req] = f.client.send.mock.lastCall as unknown as [
      string,
      string,
      { text: string },
    ];
    expect(req.text).toContain('（rift-task:t_a1）');

    await press('附件和设置');
    await fireEvent.press(screen.getByText('引用'));
    await wait();
    await press('小北，这段对话，你正在看的');
    await wait();
    const said = screen.getByLabelText(/^小北：登录修好了/);
    expect(said.props.accessibilityLabel).not.toMatch(/rift-task|任务/);
    expect(screen.queryByText(/rift-task/)).toBeNull();
    await fireEvent(said, 'longPress');
    expect(screen.getByLabelText(/^1\. 旧缓存清掉了/)).toBeOnTheScreen();
    expect(screen.queryByText(/rift-task/)).toBeNull();
  });

  it('is one bubble for one thing, with the way to it by the time', async () => {
    await open(turn('登录修好了。', [done('t_a1', '登录')]));
    expect(screen.queryByText('引用全部')).toBeNull();
    expect(screen.queryByLabelText('引用这一件')).toBeNull();
    await press('打开任务「登录」');
    expect(screen).toHavePathname('/task/nA/t_a1');
  });

  it('leaves every other agent as it was', async () => {
    await open(turn(TWO, []), { role: undefined, title: '普通' });
    expect(screen.queryByLabelText('引用这一件')).toBeNull();
    expect(screen.queryByLabelText('小北说')).toBeNull();
    expect(screen.getByLabelText('引用这次回复')).toBeOnTheScreen();
  });

  it('lists results by task, with what each said on a tap', async () => {
    await open(
      turn(
        '好',
        [done('t_a1', '登录页白屏'), done('t_ff', '短信')],
        '【来自 Rift，不是用户说的】你派出的任务有结果了。\n\n## 「登录页白屏」（t_a1）这一轮做完了\n改好了三处\n\n## 「短信」（t_ff）这一轮做完了\n换了',
      ),
    );
    await press('2 件事有结果了');
    expect(screen.queryByText('改好了三处')).toBeNull();
    await press('登录页白屏');
    expect(screen.getByText('改好了三处')).toBeOnTheScreen();
    expect(screen.queryByText('换了')).toBeNull();
    await press('打开任务「登录」');
    expect(screen).toHavePathname('/task/nA/t_a1');
  });
});
