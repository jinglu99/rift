import { joinMessage, splitMessage } from '@shared/pasted';
import type { Event } from '@shared/types';
import { act, fireEvent, screen } from 'expo-router/testing-library';
import { ScrollView, StyleSheet } from 'react-native';

import { copyOf } from '@/rift/files';
import { dev, task } from '@/test-utils/fixtures';
import { openApp, openInW, wait } from '@/test-utils/open-app';

jest.mock('@/rift/files', () => ({
  ...jest.requireActual('@/rift/files'),
  copyOf: jest.fn((name: string, mime: string, bytes: Uint8Array) => ({
    uri: 'file:///cache/x',
    name,
    mime,
    size: bytes.length,
  })),
  dropFile: jest.fn(),
}));

let seq = 0;
const ev = (over: Partial<Event>): Event => ({
  task_id: 't1',
  seq: ++seq,
  ts: `2026-12-28T06:${String(seq).padStart(2, '0')}:00Z`,
  type: 'user_message',
  ...over,
});
const turn = (task_id: string, asked: string, said: string): Event[] => [
  ev({ task_id, text: asked }),
  ev({ task_id, type: 'assistant_text', text: said }),
  ev({ task_id, type: 'turn_done' }),
];
beforeEach(() => {
  seq = 0;
  jest.useFakeTimers();
});
afterEach(() => void jest.useRealTimers());

const THREE =
  '有三件事：\n\n1. 登录修好了\n2. 会员页叫「星光会员」行不行？\n3. 短信月底到期';

const open = async (events = turn('t1', '今天怎么样？', THREE)) => {
  const f = await openInW({
    url: '/task/nA/t1',
    prep: (f) => f.history('nA', 't1', events),
  });
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
  );
  return f;
};
const press = (name: string) => fireEvent.press(screen.getByLabelText(name));
const type = (text: string) =>
  fireEvent.changeText(screen.getByLabelText('消息'), text);
const sent = (f: Awaited<ReturnType<typeof open>>) => {
  const [, , req] = f.client.send.mock.lastCall as unknown as [
    string,
    string,
    { text: string; attachment_ids?: string[] },
  ];
  return { ...splitMessage(req.text), ids: req.attachment_ids };
};

describe('quoting in the conversation', () => {
  it('takes a whole answer from the line with its time, and sends it with the words', async () => {
    const f = await open();
    await press('引用这次回复');
    expect(screen.getByLabelText('要发送的引用')).toBeOnTheScreen();
    // A quote alone says nothing.
    expect(screen.queryByLabelText('发送')).toBeNull();
    await type('都行');
    await press('发送');
    expect(sent(f)).toMatchObject({
      text: '都行',
      quotes: [{ by: 'Claude Code', seq: 2, text: THREE }],
    });
    expect(screen.queryByLabelText('要发送的引用')).toBeNull();
  });

  it('takes what the user said themselves, and can be left out again', async () => {
    const f = await open();
    await press('引用这条消息');
    await press('引用这次回复');
    await fireEvent.press(screen.getAllByLabelText('取消引用')[1]);
    await type('接着这个说');
    await press('发送');
    expect(sent(f).quotes).toMatchObject([
      { by: '用户', text: '今天怎么样？' },
    ]);
  });

  it('takes one part of an answer that is held', async () => {
    const f = await open();
    await fireEvent(screen.getByText(/登录修好了/), 'longPress');
    await fireEvent.press(screen.getByText('选一段引用'));
    await fireEvent.press(
      screen.getByLabelText('2. 会员页叫「星光会员」行不行？'),
    );
    await fireEvent.press(screen.getByText('引用这一段'));
    await type('换个名字');
    await press('发送');
    expect(sent(f).quotes).toMatchObject([
      { text: '2. 会员页叫「星光会员」行不行？' },
    ]);
  });

  it('takes three at most', async () => {
    await open([...turn('t1', '一', '甲'), ...turn('t1', '二', '乙')]);
    const own = screen.getAllByLabelText('引用这条消息');
    const answers = screen.getAllByLabelText('引用这次回复');
    for (const b of [own[0], own[1], answers[0], answers[1]])
      await fireEvent.press(b);
    expect(screen.getAllByLabelText('取消引用')).toHaveLength(3);
    expect(screen.getByText(/最多引用 3 条/)).toBeOnTheScreen();
  });

  it('leads from a quote to where it was said, and back', async () => {
    const quoted = joinMessage({
      text: '换个名字',
      pastes: [],
      quotes: [{ by: 'Claude Code', seq: 2, text: '会员页叫「星光会员」' }],
    });
    await open([
      ...turn('t1', '今天怎么样？', THREE),
      ...turn('t1', quoted, '好'),
    ]);
    // The tags are for the agent.
    expect(screen.queryByText(/quoted_message/)).toBeNull();
    await press('引用，Claude Code：会员页叫「星光会员」');
    expect(screen.getByTestId('target')).toHaveTextContent(/登录修好了/);
    await fireEvent(screen.getByTestId('target'), 'layout', {
      nativeEvent: { layout: { x: 0, y: 0, width: 390, height: 100 } },
    });
    // They were at the end, and go along with what comes in again.
    expect(screen.getByText('回到最新')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('回到刚才的位置'));
    expect(screen.queryByText('回到最新')).toBeNull();
    expect(screen.queryByText('回到刚才的位置')).toBeNull();
  });

  // On a phone, one that may grow is made as high as the whole conversation. Heights are not worked out here.
  it.each([
    ['a long answer', { text: THREE.repeat(40) }],
    [
      'an answer with pictures',
      {
        text: `${THREE}\n\n![图一](rift-attachment://a_1)`,
        images: ['a_1', 'a_2', 'a_3'],
      },
    ],
    ['a part of an answer', { text: '2. 会员页叫「星光会员」行不行？' }],
    [
      'a whole conversation',
      { kind: 'chat' as const, chat: '会员怎么收费', count: 2, text: THREE },
    ],
  ])('keeps the quote of %s as high as what is in it', async (_, q) => {
    const quoted = joinMessage({
      text: '可以',
      pastes: [],
      quotes: [{ by: 'Claude Code', seq: 2, ...q }],
    });
    await open([
      ...turn('t1', '今天怎么样？', THREE),
      ...turn('t1', quoted, '好'),
    ]);
    const style = StyleSheet.flatten(
      screen.getByLabelText(/^引用，/).props.style,
    );
    expect(style).toMatchObject({ minHeight: 50 });
    expect(style.flexGrow ?? 0).toBe(0);
    expect(style.flex).toBeUndefined();
    expect(style.height).toBeUndefined();
  });

  it('goes back to what was in sight, not to the message with the quote', async () => {
    const quoted = joinMessage({
      text: '换个名字',
      pastes: [],
      quotes: [{ by: 'Claude Code', at: '6', text: '会员页', seq: 2 }],
    });
    await open([
      ...turn('t1', '今天怎么样？', THREE),
      ...turn('t1', quoted, '好'),
    ]);
    const feed = screen.getByTestId('feed');
    const lay = (y: number, height: number) => ({
      nativeEvent: { layout: { x: 0, y, width: 390, height } },
    });
    const at = (y: number) => ({
      nativeEvent: {
        contentOffset: { x: 0, y },
        contentSize: { width: 390, height: 3000 },
        layoutMeasurement: { width: 390, height: 600 },
      },
    });
    await fireEvent(screen.getByText('今天怎么样？'), 'layout', lay(0, 100));
    await fireEvent(screen.getByText(/登录修好了/), 'layout', lay(100, 900));
    await fireEvent(screen.getByText(/换个名字/), 'layout', lay(1000, 100));
    await fireEvent.scroll(feed, at(2400));
    await fireEvent.scroll(feed, at(700));
    const go = jest
      .spyOn(ScrollView.prototype, 'scrollTo')
      .mockImplementation(() => {});
    await press('引用，Claude Code：会员页');
    // Older messages come in above meanwhile.
    await fireEvent(screen.getByTestId('target'), 'layout', lay(600, 900));
    go.mockClear();
    await fireEvent.press(screen.getByText('回到刚才的位置'));
    expect(go).toHaveBeenCalledWith({ y: 1200, animated: false });
    expect(screen.getByText('回到最新')).toBeOnTheScreen();
    go.mockRestore();
  });

  it('loads the beginning of a long answer before it quotes all of it', async () => {
    const steps = Array.from({ length: 130 }, (_, i) =>
      ev({
        type: 'tool_call',
        tool: 'Bash',
        tool_use_id: `u${i}`,
        input: { command: 'ls' },
      }),
    );
    const start = [
      ev({ text: '做吧' }),
      ev({ type: 'assistant_text', text: '先看一下。' }),
    ];
    const rest = [
      ...steps.map((e) => ({ ...e, seq: ++seq })),
      ev({ type: 'status', status: 'running' }),
      ev({ type: 'assistant_text', text: '做好了。' }),
      ev({ type: 'turn_done' }),
    ];
    const f = await open([...start, ...rest]);
    await press('引用这次回复');
    await wait();
    await type('好');
    await press('发送');
    expect(sent(f).quotes).toMatchObject([{ text: '先看一下。\n\n做好了。' }]);
  });

  it('unfolds what was gone back on to show what is quoted of it', async () => {
    const quoted = joinMessage({
      text: '还是按这个',
      pastes: [],
      quotes: [{ by: 'Claude Code', seq: 2, text: '第一种' }],
    });
    const gone = turn('t1', '怎么做？', '第一种做法');
    await open([
      ...gone,
      ev({
        type: 'rewound',
        text: '怎么做？',
        rewind: { to_seq: 1, conversation: true, turns: 1 },
      }),
      ...turn('t1', quoted, '好'),
    ]);
    expect(screen.queryByText('第一种做法')).toBeNull();
    await press('引用，Claude Code：第一种');
    await wait();
    expect(screen.getByTestId('target')).toHaveTextContent(/第一种做法/);
  });

  it('shows what was kept when the other conversation is gone', async () => {
    const quoted = joinMessage({
      text: '按这个写',
      pastes: [],
      quotes: [
        {
          by: '小北',
          chat: '会员怎么收费',
          task: 't_gone',
          seq: 9,
          text: '每月 18 元',
        },
      ],
    });
    await open(turn('t1', quoted, '好'));
    await press('引用，来自「会员怎么收费」 · 小北：每月 18 元');
    // Nobody said that it was deleted, and nobody has it.
    expect(
      screen.getByText(/找不到原来的对话，可能已经删除/),
    ).toBeOnTheScreen();
  });
});

describe('quoting from another conversation', () => {
  const both = async (said = '默认按年 ![价目](rift-attachment://a_1)') => {
    const f = await openApp({
      devices: [dev('nA', 'Mac', true), dev('nB', '客厅电脑', true)],
      prep: (f) => {
        f.history('nA', 't1', turn('t1', '加一段收费说明', '按月还是按年？'));
        f.history('nB', 't2', turn('t2', '怎么收费？', said));
        Object.assign(f.client, {
          readAttachment: jest.fn(async () => ({
            mime: 'image/png',
            bytes: new Uint8Array([1]),
          })),
          upload: jest.fn(async () => ({
            id: 'a_new',
            name: 'x.png',
            mime: 'image/png',
            size: 1,
            kind: 'image',
          })),
        });
      },
      url: '/task/nA/t1',
    });
    await act(async () => {
      f.emit('nA', { kind: 'task', task: task('t1', 'idle') });
      f.emit('nB', {
        kind: 'task',
        task: task('t2', 'idle', { title: '会员怎么收费' }),
      });
    });
    await wait();
    return f;
  };
  const pick = async () => {
    await press('附件和设置');
    await fireEvent.press(screen.getByText('引用'));
    await wait();
  };

  it('chooses messages there, takes their pictures along and says where they are from', async () => {
    const f = await both();
    await pick();
    await fireEvent.press(screen.getByText('会员怎么收费'));
    await wait();
    await press('Claude Code：默认按年 图片：价目');
    await fireEvent.press(screen.getByText('引用 1 条'));
    await wait();
    await type('按这个写');
    await press('发送');
    expect(copyOf).toHaveBeenCalled();
    const got = sent(f);
    expect(got.quotes).toMatchObject([
      {
        by: 'Claude Code',
        chat: '会员怎么收费',
        task: 't2',
        images: ['a_new'],
        text: '默认按年 ![价目](rift-attachment://a_new)',
      },
    ]);
    expect(got.ids).toEqual(['a_new']);
  });

  it('says that a conversation is too long before anything is sent ahead', async () => {
    const f = await both('长'.repeat(2_000_000));
    await pick();
    await fireEvent.press(screen.getByText('会员怎么收费'));
    await wait();
    await fireEvent.press(screen.getByLabelText('整个对话'));
    await wait();
    await fireEvent.press(screen.getByText('引用整个对话'));
    await wait();
    await type('按这个写');
    await press('发送');
    expect(screen.getByText(/^这个对话太长/)).toBeOnTheScreen();
    expect(f.client.upload).not.toHaveBeenCalled();
    expect(f.client.send).not.toHaveBeenCalled();
  });

  it('takes all of a conversation along, as it is when the message is sent', async () => {
    const f = await both();
    await pick();
    await fireEvent.press(screen.getByText('会员怎么收费'));
    await wait();
    await fireEvent.press(screen.getByLabelText('整个对话'));
    await wait();
    expect(screen.getByText(/^2 条消息，\d+ 字$/)).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('引用整个对话'));
    await wait();
    expect(screen.getByText('2 条消息，全文都带上了')).toBeOnTheScreen();
    // Something is said there before it goes.
    await act(async () =>
      f.emit('nB', {
        kind: 'event',
        event: ev({ task_id: 't2', text: '再加一档' }),
      }),
    );
    await type('按这个写');
    await press('发送');
    const got = sent(f);
    expect(got.quotes).toMatchObject([
      { kind: 'chat', chat: '会员怎么收费', task: 't2', count: 3 },
    ]);
    expect(got.quotes![0].text).toContain('再加一档');
    expect(got.ids).toBeUndefined();
  });

  it('sends a long one as an outline with its full text in a file', async () => {
    const long = '很长的理由。'.repeat(2000);
    const f = await both(long);
    await pick();
    await fireEvent.press(screen.getByText('会员怎么收费'));
    await wait();
    await fireEvent.press(screen.getByLabelText('整个对话'));
    await wait();
    expect(screen.getByText(/完整原文存成一份文件/)).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('引用整个对话'));
    await wait();
    await type('按这个写');
    await press('发送');
    await wait();
    const [name, , bytes] = jest.mocked(copyOf).mock.lastCall!;
    expect(name).toBe('整个对话-会员怎么收费.md');
    expect(new TextDecoder().decode(bytes)).toContain(long);
    const got = sent(f);
    expect(got.quotes).toMatchObject([{ kind: 'chat', file: 'a_new' }]);
    expect(got.quotes![0].text).toContain('这是目录，不是全文');
    expect(got.ids).toEqual(['a_new']);
  });

  it('says so when the full text cannot be sent along, and keeps the message', async () => {
    const f = await both('很长的理由。'.repeat(2000));
    await pick();
    await fireEvent.press(screen.getByText('会员怎么收费'));
    await wait();
    await fireEvent.press(screen.getByLabelText('整个对话'));
    await wait();
    await fireEvent.press(screen.getByText('引用整个对话'));
    await wait();
    await type('按这个写');
    jest.mocked(copyOf).mockImplementationOnce(() => {
      throw new Error('没有空间');
    });
    await press('发送');
    await wait();
    expect(screen.getByText(/的原文没能带上：没有空间/)).toBeOnTheScreen();
    expect(f.client.send).not.toHaveBeenCalled();
    expect(screen.getByLabelText('消息').props.value).toBe('按这个写');
    expect(screen.getByLabelText('发送')).toBeOnTheScreen();
  });

  it('leads there from a quote of it, and back', async () => {
    const f = await both();
    const quoted = joinMessage({
      text: '按那边说的',
      pastes: [],
      quotes: [
        {
          by: 'Claude Code',
          chat: '会员怎么收费',
          task: 't2',
          seq: 5,
          text: '默认按年',
        },
      ],
    });
    await act(async () =>
      f.emit('nA', {
        kind: 'event',
        event: ev({ task_id: 't1', text: quoted }),
      }),
    );
    await press('引用，来自「会员怎么收费」 · Claude Code：默认按年');
    await wait();
    expect(screen).toHavePathname('/task/nB/t2');
    expect(screen.getByTestId('target')).toHaveTextContent(/默认按年/);
    await fireEvent.press(screen.getByText('回到任务 t1的对话'));
    await wait();
    expect(screen).toHavePathname('/task/nA/t1');
  });

  it('cannot open one on a device that is away', async () => {
    const f = await both();
    await f.setDevices([dev('nA', 'Mac', true), dev('nB', '客厅电脑', false)]);
    await pick();
    expect(screen.getByText('现在打不开')).toBeOnTheScreen();
    expect(
      screen.getByLabelText('会员怎么收费，「客厅电脑」离线'),
    ).toBeDisabled();
  });
});
