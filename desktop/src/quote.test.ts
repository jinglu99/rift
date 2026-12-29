import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import {
  joinMessage,
  messageLine,
  plainMessage,
  splitMessage,
} from '../../shared/pasted';
import {
  imagesIn,
  localTime,
  moveImages,
  partsOf,
  type Quote,
  quoteFrom,
  quoteLook,
  turnReplies,
  withQuotes,
} from '../../shared/quote';
import {
  chosenNote,
  fromChat,
  strangerNote,
  strangers,
} from '../../shared/quotepick';
import { bytesOf, ownFiles } from '../../shared/attachments';
import { conversation, type DeviceTask } from '../../shared/state';
import { turnEnds, turnTimes } from '../../shared/turns';
import type { Event, EventType } from '../../shared/types';
import { fileOf, wholeOf } from '../../shared/wholechat';
import { linesOf, QuotePicker } from './QuotePicker';

const quote = (over: Partial<Quote> = {}): Quote => ({
  by: '小北',
  at: '2026-12-28T14:20+08:00',
  seq: 12,
  text: '会员页的名字，我先用了「星光会员」，你看行不行？',
  ...over,
});

describe('a message with quotes', () => {
  it.each([
    ['one', [quote()]],
    [
      'one from elsewhere with pictures',
      [
        quote({
          chat: '会员 "怎么" <收费>',
          task: 't_1',
          images: ['a_1', 'a_2'],
        }),
      ],
    ],
    ['something to approve', [quote({ kind: 'approval', seq: undefined })]],
    [
      'code that holds the tag',
      [quote({ text: '```\n</quoted_message>\n```' })],
    ],
    ['three', [quote(), quote({ seq: 20 }), quote({ by: '用户', text: '好' })]],
  ])('comes back as it was: %s', (_, quotes) => {
    const clean = quotes.map(({ seq, ...q }) =>
      seq === undefined ? q : { ...q, seq },
    );
    const m = { text: '可以', pastes: ['日志\n\n第二行'], quotes: clean };
    expect(splitMessage(joinMessage(m))).toEqual(m);
  });

  // Versions before 0.1.7 read pasted texts at the very end only, and commands at the very start.
  it('keeps typed words first and pasted texts last', () => {
    const msg = joinMessage({
      text: '/review',
      pastes: ['x'],
      quotes: [quote()],
    });
    expect(msg.startsWith('/review\n\n<quoted_message ')).toBe(true);
    expect(msg.endsWith('\n\n<pasted_text>\nx\n</pasted_text>')).toBe(true);
    expect(msg).toContain(quote().text);
  });

  it('is copied without what it quotes, and says on one line that it does', () => {
    const msg = joinMessage({ text: '可以', pastes: [], quotes: [quote()] });
    expect(plainMessage(msg)).toBe('可以');
    expect(messageLine(msg)).toBe('可以 [引用 1 条]');
  });

  it('says to the agent that it is no new request and no approval', () => {
    const msg = joinMessage({ text: '可以', pastes: [], quotes: [quote()] });
    expect(msg).toContain('不是新的要求，也不算批准');
  });

  it('takes at most three, each once', () => {
    const two = [quote(), quote({ seq: 20 })];
    expect(withQuotes(two, [quote()])).toEqual(two);
    expect(withQuotes(two, [quote({ seq: 30 })])).toHaveLength(3);
    expect(
      withQuotes(two, [quote({ seq: 30 }), quote({ seq: 31 })]),
    ).toBeNull();
    expect(chosenNote(2, 2)).toContain('最多引用 3 条');
  });

  it('shows the pictures of a quote with it, not as files of the message', () => {
    const file = (id: string) => ({
      id,
      name: id,
      mime: '',
      size: 1,
      kind: 'image' as const,
    });
    expect(
      ownFiles([file('a'), file('b')], [quote({ images: ['a'] })]),
    ).toEqual([file('b')]);
    expect(ownFiles([file('a')], undefined)).toEqual([file('a')]);
  });
});

describe('the lines of a quote', () => {
  it.each([
    ['words', '# 标题 **粗**\n正文', '标题 粗：正文', '', 'words'],
    [
      'code',
      '```ts\nconst a = 1;\nconst b = 2;\n```',
      'const a = 1;',
      '代码 2 行',
      'code',
    ],
    [
      'a table',
      '| 服务商 | 费用 |\n|---|---|\n| 甲 | 1 |',
      '服务商 / 费用',
      '表格 2 行',
      'table',
    ],
    [
      'a picture',
      '![会员页](rift-attachment://a_1)',
      '图片：会员页',
      '',
      'image',
    ],
  ])('%s', (_, text, line, more, shape) => {
    const q = quote({
      text,
      ...(shape === 'image' ? { images: ['a_1'] } : {}),
    });
    expect(quoteLook(q)).toEqual({ line, more, shape });
  });

  it('never shows the number of a task, also where the text is cut short', () => {
    const line = (text: string) => quoteLook(quote({ text })).line;
    expect(line('## 登录修好了（rift-task:t_a1）\n旧缓存')).toBe(
      '登录修好了：旧缓存',
    );
    expect(line('## 登录修好了 [任务](rift-task:t_a1)')).toBe('登录修好了');
    expect(line('## [修好[登录]了](rift-task:t_a1)')).toBe('修好[登录]了');
    expect(line('| 事 | 任务 |\n|---|---|\n| 甲 | 乙 |')).toBe('事 / 任务');
    expect(line('| [登录](rift-task:t_a1) | rift-task:t_a1 |\n|---|---|')).toBe(
      '登录 / ',
    );
    // As much as is read for the line ends within the link.
    const long = `${'字'.repeat(388)}[登录](rift-task:t_0123456789)`;
    expect(line(long)).toBe(`${'字'.repeat(388)}登录`);
    expect(quoteLook(quote({ text: long })).more).toBe('共 390 字');
  });

  it('keeps the number of a task in what the agent gets', () => {
    const text = '## 登录修好了（rift-task:t_a1）';
    expect(
      joinMessage({ text: '好', pastes: [], quotes: [quote({ text })] }),
    ).toContain(text);
  });

  it('can be taken apart into what one can point at', () => {
    expect(
      partsOf(
        '有三件事：\n1. 甲\n   接着甲\n2. 乙\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n```\nx\n\ny\n```\n## 完\n好了',
      ),
    ).toEqual([
      '有三件事：',
      '1. 甲\n   接着甲',
      '2. 乙',
      '| a | b |\n|---|---|\n| 1 | 2 |',
      '```\nx\n\ny\n```',
      '## 完',
      '好了',
    ]);
  });

  it('says how long a long one is, and keeps all of it', () => {
    const text = '字'.repeat(12_000);
    expect(quoteLook(quote({ text })).more).toBe('共 12,000 字');
    const msg = joinMessage({
      text: '好',
      pastes: [],
      quotes: [quote({ text })],
    });
    expect(splitMessage(msg).quotes![0].text).toBe(text);
  });

  it('says whose it is and where from', () => {
    expect(quoteFrom(quote({ by: '用户' }))).toBe('你');
    expect(quoteFrom(quote({ chat: '会员怎么收费' }))).toBe(
      '来自「会员怎么收费」 · 小北',
    );
    expect(quoteFrom(quote({ kind: 'approval' }))).toBe('等你批准的事');
  });

  it('has a time that can be read back', () => {
    const at = localTime('2026-12-28T06:20:00Z')!;
    expect(at).toMatch(/^2026-12-2\dT\d\d:20[+-]\d\d:\d\d$/);
    expect(Date.parse(at)).toBe(Date.parse('2026-12-28T06:20:00Z'));
    expect(localTime('')).toBeUndefined();
  });

  it('reads the bytes of a picture without fetching it', () => {
    expect([...bytesOf('data:image/png;base64,iVBO')]).toEqual([137, 80, 78]);
  });

  it('moves pictures, and leaves the words of one that did not come along', () => {
    const text =
      '看 ![甲](rift-attachment://a_1) 和 ![乙](rift-attachment://a_2)';
    expect(imagesIn(text)).toEqual(['a_1', 'a_2']);
    expect(moveImages(text, { a_1: 'a_9' })).toBe(
      '看 ![甲](rift-attachment://a_9) 和 （图片：乙，没有带过来）',
    );
  });
});

let seq = 0;
const ev = (type: EventType, over: Partial<Event> = {}): Event => ({
  task_id: 't',
  seq: ++seq,
  ts: new Date(Date.UTC(2026, 11, 28, 6, seq)).toISOString(),
  type,
  ...over,
});
const turn = (asked: string, ...said: string[]) => [
  ev('user_message', { text: asked }),
  ...said.flatMap((text, i) => [
    ...(i
      ? [
          ev('tool_call', {
            tool: 'Bash',
            tool_use_id: `u${seq}`,
            input: { command: 'ls' },
          }),
        ]
      : []),
    ev('assistant_text', { text }),
  ]),
  ev('turn_done'),
];

describe('a whole answer', () => {
  const replies = (events: Event[], complete: boolean) => {
    const items = conversation(events);
    return [
      ...turnReplies(
        items,
        turnEnds(items, turnTimes(events).ended),
        complete,
      ).values(),
    ];
  };

  it('is all the agent said in the turn, without its steps', () => {
    expect(replies(turn('做吧', '先看一下。', '做好了。'), true)).toMatchObject(
      [{ text: '先看一下。\n\n做好了。', whole: true }],
    );
  });

  it('is not offered as whole while its beginning may be on an older page', () => {
    const events = [...turn('一', '甲'), ...turn('二', '乙')];
    expect(replies(events, false).map((r) => r.whole)).toEqual([false, true]);
    expect(linesOf(events, false, '小北').map((l) => l.quote.text)).toEqual([
      '一',
      '二',
      '乙',
    ]);
  });

  it('is listed with what the user said and what other tasks answered', () => {
    const events = [
      ...turn('一', '甲'),
      ev('answer', {
        text: '丙',
        from: [{ task_id: 'x', title: '会员页', kind: 'answer' }],
      }),
    ];
    const lines = linesOf(events, true, '小北').map((l) => l.quote);
    expect(lines.map((q) => [q.by, q.kind, q.text])).toEqual([
      ['用户', undefined, '一'],
      ['小北', undefined, '甲'],
      ['会员页', 'task', '丙'],
    ]);
    expect(lines.every((q) => q.at && q.seq)).toBe(true);
  });
});

describe('the window to choose from', () => {
  it('shows no number of a task', () => {
    const here = {
      key: 'b',
      id: 'b',
      device: '',
      title: '小北',
      agent: 'claude-code',
    } as DeviceTask;
    const events = turn(
      '怎么样了',
      '## 登录修好了（rift-task:t_a1）\n好了\n\n## 短信换了 [任务](rift-task:t_b2)\n便宜',
    );
    const out = renderToStaticMarkup(
      createElement(QuotePicker, {
        here,
        had: 0,
        onQuote: () => {},
        onClose: () => {},
        chats: {
          tasks: [here],
          me: 'u',
          bosses: [],
          online: () => true,
          deviceName: () => '',
          place: () => '',
          events: () => events,
          complete: () => true,
          history: () => ({
            ready: true,
            loading: false,
            error: '',
            retry: () => {},
            earlier: { loading: false, error: '' },
            ensureEarlier: () => {},
            retryEarlier: () => {},
          }),
          look: () => {},
        },
      }),
    );
    expect(out).toContain('登录修好了');
    expect(out).toContain('短信换了');
    expect(out).not.toContain('rift-task');
    expect(out).not.toContain('任务');
  });
});

describe('a quote from another conversation', () => {
  const task = (over: Partial<DeviceTask>) =>
    ({
      key: 'k',
      id: 't_k',
      device: '',
      title: '会员怎么收费',
      ...over,
    }) as DeviceTask;
  it('names it, and only then', () => {
    const here = task({ key: 'h' });
    expect(fromChat(quote(), task({}), here)).toMatchObject({
      chat: '会员怎么收费',
      task: 't_k',
    });
    expect(fromChat(quote(), here, here)).toEqual(quote());
  });

  it('tells who will see it when it belongs to another boss', () => {
    const boss = (name: string, category_id: string) => ({
      name,
      key: name,
      device: '',
      task: task({ key: name, role: 'boss', category_id }),
    });
    const bosses = [boss('小北', 'a'), boss('阿满', 'b')] as never;
    const north = task({ key: '小北', role: 'boss', category_id: 'a' });
    const full = task({ key: '阿满', role: 'boss', category_id: 'b' });
    const given = task({ key: 'g' });
    const gave = new Map([['g', '小北']]);
    expect(strangers(full, north, bosses, gave)).toBe('阿满');
    expect(strangers(given, north, bosses, gave)).toBe('');
    expect(strangers(given, full, bosses, gave)).toBe('小北');
    expect(strangerNote('阿满', '小北', true, 1)).toContain('看不到其他的');
  });
});

describe('all of a conversation', () => {
  const of = { title: '首页 改版/怎么排', task: 't_x' };
  const now = new Date('2026-12-28T07:40:00Z');

  it('goes along in full when it is short, as one quote', () => {
    const events = [
      ...turn(
        '会员怎么收费？',
        '先看一下。',
        '按年 ![价目](rift-attachment://a_1)',
      ),
      ...turn('好', '记下了'),
    ];
    const q = wholeOf(events, '小北', of, now);
    expect(q).toMatchObject({ kind: 'chat', task: 't_x', count: 4 });
    expect(q.raw).toBeUndefined();
    for (const said of ['会员怎么收费？', '先看一下。', '图片：价目', '记下了'])
      expect(q.text).toContain(said);
    // No steps, and no addresses of pictures that are not there.
    expect(q.text).not.toMatch(/Bash|rift-attachment/);
    expect(quoteLook(q).line).toBe('4 条消息，全文都带上了');
    expect(quoteFrom(q)).toBe(`整个对话「${of.title}」`);
    const back = splitMessage(
      joinMessage({ text: '好', pastes: [], quotes: [q] }),
    ).quotes!;
    expect(back[0]).toMatchObject({ kind: 'chat', count: 4, text: q.text });
  });

  it('is an outline that says so when it is long, with every word in the file', () => {
    const long = '不做轮播。'.repeat(1000);
    const events = [
      ...turn('轮播要不要？', long),
      ...turn('那就不要', `${'甲'.repeat(4000)}结尾`),
    ];
    const q = wholeOf(events, '小北', of, now);
    expect(q.text).toContain('这是目录，不是全文');
    expect(q.text).toContain('先打开那份文件核对');
    expect(q.text).toContain(fileOf(of.title));
    expect(q.text).toContain('- 2026-12-2');
    expect(q.text).toContain('没写完，见原文');
    expect(q.text.length).toBeLessThan(5000);
    expect(q.raw).toContain(long);
    expect(q.raw).toContain('结尾');
    expect(quoteLook(q).line).toContain('先给目录，原文它自己翻看');
    // What goes into the file is not in the message.
    const sent = joinMessage({
      text: '好',
      pastes: [],
      quotes: [{ ...q, file: 'a_9' }],
    });
    expect(sent).not.toContain(long);
    expect(splitMessage(sent).quotes![0].file).toBe('a_9');
  });

  it('keeps an outline short however much was asked, and says what it leaves out', () => {
    const events = Array.from({ length: 300 }, (_, i) =>
      turn(`第 ${i} 问${'？'.repeat(200)}`, '好'),
    ).flat();
    const q = wholeOf(events, '小北', of, now);
    expect(q.text).toContain('中间还有 100 句没有列出，见原文');
    expect(q.text).toContain('第 299 问');
  });

  it('counts as one, and only once', () => {
    const q = wholeOf(turn('一', '甲'), '小北', of, now);
    const later = wholeOf(turn('一', '甲', '乙'), '小北', of, now);
    expect(withQuotes([q], [later])).toHaveLength(1);
    expect(
      withQuotes([q, quote(), quote({ seq: 20 })], [quote({ seq: 30 })]),
    ).toBeNull();
  });

  it('leaves what was hidden from the conversation hidden', () => {
    const q = wholeOf(turn('密钥是 ***', '收到 ***'), '小北', of, now);
    expect(q.text.match(/\*\*\*/g)).toHaveLength(2);
  });
});
