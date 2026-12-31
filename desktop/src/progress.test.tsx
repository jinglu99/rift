import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import {
  foldProgress,
  gist,
  goesFurther,
  hiddenIn,
  lineOpen,
  listed,
  noneOpened,
  openAt,
  type Opened,
  openReply,
  type ProgressBlock,
  progressLine,
  rowOf,
  toggleEarlier,
  toggleLine,
  toggleTurn,
  withoutPassed,
} from '../../shared/progress';
import {
  cutShort,
  laterParts,
  laterText,
  replyParts,
  replyTurns,
} from '../../shared/bossreply';
import { conversation, type DeviceTask } from '../../shared/state';
import { turnEnds, turnTimes } from '../../shared/turns';
import type { Event, MessageFrom, TurnWord } from '../../shared/types';
import { firstUnseen, readOn } from '../../shared/unseen';
import { OtherTasks } from './Bosses';
import { Blocks } from './TaskView';
import { aTask } from './testtask';

let seq = 0;
const at = (n: number) => new Date(Date.UTC(2026, 11, 31, 6, n)).toISOString();
const ev = (type: Event['type'], over: Partial<Event> = {}) =>
  ({ task_id: 'b1', seq: ++seq, ts: at(seq), type, ...over }) as Event;
const from = (
  task_id: string,
  title: string,
  kind: MessageFrom['kind'] = 'done',
): MessageFrom => ({ task_id, title, kind });
const login = from('t_a1', '登录页白屏');
const page = from('t_a2', '首页提速');
const told = (
  word: TurnWord | undefined,
  says: string,
  ...by: MessageFrom[]
) => [
  ev('user_message', { text: '结果', from: by.length ? by : [login] }),
  ...(says ? [ev('assistant_text', { text: says })] : []),
  ev('turn_done', word ? { word } : {}),
];
const asks = (text: string, says: string) => [
  ev('user_message', { text }),
  ev('assistant_text', { text: says }),
  ev('turn_done'),
];
const start = () => {
  seq = 0;
  return asks('白屏修一下，首页太慢', '都派出去了，好了叫你试。');
};
const fold = (events: Event[]) => foldProgress(conversation(events), events);
const kinds = (events: Event[]) => fold(events).map((b) => b.kind);
const lines = (events: Event[]) =>
  fold(events).filter((b): b is ProgressBlock => b.kind === 'progress');

describe('what a boss does that asks nothing of the user', () => {
  it('is one line for as many turns as follow one another', () => {
    const events = [
      ...start(),
      ...told('progress', '白屏的原因找到了，已经改好。接下来合并。'),
      ...told('progress', '首页从 4 秒降到 2 秒。', page),
      ...told('progress', '', from('t_a3', '合并这两件')),
    ];
    expect(kinds(events)).toEqual(['user', 'say', 'progress']);
    const [line] = lines(events);
    expect(line.turns.map((t) => t.text)).toEqual([
      '白屏的原因找到了，已经改好',
      '首页从 4 秒降到 2 秒',
      '「合并这两件」这一轮做完了',
    ]);
    expect(progressLine(line)).toBe('3 条，最近：「合并这两件」这一轮做完了');
    expect(line.turns.map((t) => t.tasks)).toEqual([
      ['t_a1'],
      ['t_a2'],
      ['t_a3'],
    ]);
    // Kept up in place: with more in it, it is the same one.
    expect(lines(events.slice(0, 6))[0].key).toBe(line.key);
    expect(progressLine(lines(events.slice(0, 6))[0])).toBe(
      '白屏的原因找到了，已经改好',
    );
  });

  it('begins anew below whatever is said in between', () => {
    const events = [
      ...start(),
      ...told('progress', '改好了'),
      ...told('ready', '登录页好了，多刷新几次'),
      ...told('progress', '合好了'),
      ...asks('首页也快', '好'),
      ...told('progress', '在接付款'),
    ];
    expect(kinds(events)).toEqual(
      'user say progress user say progress user say progress'.split(' '),
    );
    expect(lines(events).map(progressLine)).toEqual([
      '改好了',
      '合好了',
      '在接付款',
    ]);
  });

  it('is as it was from a riftd that says nothing of it, or something not known here', () => {
    for (const word of [undefined, 'later' as TurnWord]) {
      const events = [...start(), ...told(word, '改好了')];
      expect(fold(events)).toEqual(conversation(events));
    }
  });

  it('hides nothing that is not made to go out of sight, whatever riftd says', () => {
    const result = () => ev('user_message', { text: '结果', from: [login] });
    const over = () => ev('turn_done', { word: 'progress' });
    const cases: Record<string, () => Event[]> = {
      'what the user wrote': () => [
        ev('user_message', { text: '先别合' }),
        ev('assistant_text', { text: '好' }),
      ],
      'word of a task': () => [
        ev('user_message', { text: 'x', from: [{ ...login, kind: 'note' }] }),
      ],
      'an error': () => [result(), ev('error', { text: '模型忙' })],
      'an answer of a task': () => [
        result(),
        ev('answer', { text: '因为到期了', from: [login] }),
      ],
      'a line for the user': () => [
        result(),
        ev('notice', { text: '没有加载记忆' }),
      ],
      'a question to the user': () => [
        result(),
        ev('tool_call', { tool: 'AskUserQuestion', tool_use_id: 'q' }),
      ],
      'what went from the board': () => [
        result(),
        ev('settled', { settled: { todos: [] } } as unknown as Partial<Event>),
      ],
    };
    for (const [name, turn] of Object.entries(cases)) {
      const events = [...start(), ...turn(), over()];
      expect(fold(events), name).toEqual(conversation(events));
    }
  });

  it('leaves what came up between two turns where it is', () => {
    const events = [
      ...start(),
      ...told('progress', '改好了'),
      ev('notice', {
        text: '「首页提速」被打断了，等你决定要不要继续',
        from: [{ ...page, kind: 'cut' }],
      }),
      ...told('progress', '合好了'),
      ev('notice', {
        text: '「会员页」排到了，已经开始',
        from: [{ ...page, kind: 'note' }],
      }),
      ...told('progress', '检查过了'),
    ];
    expect(kinds(events)).toEqual([
      'user',
      'say',
      'progress',
      'note',
      'progress',
    ]);
    expect(lines(events)[1].turns).toHaveLength(2);
  });

  it('takes nothing of the turn before when older messages are not loaded yet', () => {
    const all = [
      ...start(),
      ...told('progress', '改好了'),
      ...told('progress', '合好了'),
    ];
    // The page begins in the middle of what the user was answered.
    expect(kinds(all.slice(1))).toEqual(['say', 'progress']);
    // And here in the middle of one of these.
    expect(lines(all.slice(4))[0].turns).toHaveLength(2);
  });

  it('is there turn by turn, and all it said once it is opened', () => {
    const events = [
      ...start(),
      ...told('progress', '改好了'),
      ...told('progress', '合好了'),
    ];
    const rows = fold(events);
    const line = lines(events)[0];
    const [one, two] = line.turns;
    expect(line.turns.flatMap((t) => t.items)).toEqual(
      conversation(events).slice(2),
    );
    let o: Opened = noneOpened;
    expect(lineOpen(o, line)).toBe(false);
    expect([...hiddenIn(rows, o)]).toEqual(['4', '5', '7', '8']);
    o = toggleTurn(toggleLine(o, line), two.seq);
    expect(lineOpen(o, line)).toBe(true);
    expect([...hiddenIn(rows, o)]).toEqual(['4', '5']);
    expect(lineOpen(toggleLine(o, line), line)).toBe(false);
    // One who is led to it finds it open.
    const led = openAt(noneOpened, rows, 5);
    expect([lineOpen(led, line), led.turns.has(one.seq)]).toEqual([true, true]);
    expect(openAt(led, rows, 5)).toBe(led);
    expect(openAt(noneOpened, rows, 2)).toBe(noneOpened);
    expect(rowOf(rows, '5')).toBe(line.key);
    expect(rowOf(rows, '2')).toBe('2');
  });

  it('is no news to one who comes back, and what comes after it is', () => {
    const events = [...start(), ...told('progress', '改好了')];
    const until = Date.parse(at(3));
    const loud = (all: Event[]) => withoutPassed(all, fold(all));
    expect(firstUnseen(loud(events), until, true)).toBeNull();
    expect(firstUnseen(events, until, true)).not.toBeNull();
    // Read to the end counts as all of it.
    expect(readOn(loud(events), fold(events), until, false, () => false)).toBe(
      until,
    );
    const more = [...events, ...told('ready', '可以试了')];
    expect(firstUnseen(loud(more), until, true)).toEqual({
      seq: 7,
      more: false,
    });
  });

  it('says the first thing of a reply, in plain words', () => {
    const says: [string, string][] = [
      ['**两件合好了**，没有冲突。\n\n细节：……', '两件合好了，没有冲突'],
      ['## [登录页好了](rift-task:t_a1)\n改了缓存', '登录页好了'],
      [
        '## [登录页好了](rift-task:t_a1)\n改了\n\n## [首页快了](rift-task:t_a2)\n压图',
        '登录页好了；首页快了',
      ],
      ['都好了。\n\n## 登录\n改了\n\n## 首页\n压图', '都好了'],
      ['```\nmake\n```\n跑完了', 'make'],
      ['首页从 4.2 秒降到 2.1 秒', '首页从 4.2 秒降到 2.1 秒'],
      ['', ''],
    ];
    for (const [text, want] of says) expect(gist(text)).toBe(want);
    expect(gist('长'.repeat(200))).toHaveLength(81);
  });
});

describe('when there is a lot of it', () => {
  const now = new Date(2026, 11, 31, 16, 0);
  // Turns at these times, of which the first few were the day before.
  const line = (times: Date[]): ProgressBlock => ({
    kind: 'progress',
    key: 'progress:1',
    turns: times.map((t, i) => ({
      seq: 10 * i + 5,
      from: 10 * i + 1,
      at: t.toISOString(),
      text: `第 ${i} 条`,
      tasks: [],
      items: [],
    })),
  });
  const hour = (h: number, day = 31) => new Date(2026, 11, day, h, 40);
  const said = (b: ProgressBlock, o = noneOpened) => {
    const { earlier, days } = listed(o, b, now);
    return [
      earlier?.text,
      ...days.flatMap((d) => [d.day, ...d.turns.map((t) => t.text)]),
    ].filter(Boolean);
  };

  it('begins with the latest five, and says how many came before and since when', () => {
    const five = [9, 10, 11, 12, 13].map((h) => hour(h));
    expect(said(line(five))).toEqual([0, 1, 2, 3, 4].map((i) => `第 ${i} 条`));
    const more = line([hour(21, 30), hour(23, 30), hour(1), ...five]);
    expect(said(more)).toEqual([
      '更早的 3 条，从昨天 21:40 起',
      ...[3, 4, 5, 6, 7].map((i) => `第 ${i} 条`),
    ]);
    // All of it, with a line for each day.
    const all = toggleEarlier(noneOpened, more);
    expect(said(more, all)).toEqual([
      '更早的 3 条，从昨天 21:40 起',
      '昨天',
      '第 0 条',
      '第 1 条',
      '今天',
      ...[2, 3, 4, 5, 6, 7].map((i) => `第 ${i} 条`),
    ]);
    expect(said(more, toggleEarlier(all, more))).toHaveLength(6);
    expect(said(line([hour(8), ...five]))[0]).toBe('更早的 1 条，从 08:40 起');
  });

  it('says the day of what is all from another', () => {
    expect(said(line([hour(9, 30), hour(10, 30)]))[0]).toBe('昨天');
    expect(said(line([hour(9, 12)]))[0]).toBe('12月12日');
  });

  it('asks for what is before it until its beginning is there', () => {
    const all = [...start(), ...told('progress', '改好了')];
    expect(goesFurther(fold(all.slice(4)), false)).toBe(true);
    expect(goesFurther(fold(all.slice(4)), true)).toBe(false);
    expect(goesFurther(fold(all.slice(1)), false)).toBe(false);
  });

  it('opens as far as it takes for one who is led to it', () => {
    const b = line([7, 8, 9, 10, 11, 12, 13].map((h) => hour(h)));
    const late = openAt(noneOpened, [b], 62);
    expect([late.lines.size, late.earlier.size]).toEqual([1, 0]);
    const early = openAt(noneOpened, [b], 3);
    expect(said(b, early)).toHaveLength(8);
    expect(openAt(early, [b], 3)).toBe(early);
  });

  const things = (n: number, ask = -1) =>
    Array.from(
      { length: n },
      (_, i) => `## 第 ${i} 件好了\n${i === ask ? '用哪张？' : '试一下'}`,
    ).join('\n\n');
  const later = (text: string) => {
    const { parts } = replyParts(text)!;
    return {
      gone: [...laterParts(parts)],
      says: laterText(parts, laterParts(parts)),
    };
  };

  it('puts all but three of many things behind a line, never first what asks something', () => {
    expect(later(things(3)).gone).toEqual([]);
    expect(later(things(7))).toEqual({ gone: [3, 4, 5, 6], says: '还有 4 件' });
    expect(later(things(4))).toEqual({ gone: [3], says: '还有：第 3 件好了' });
    expect(later(things(7, 5)).gone).toEqual([2, 3, 4, 6]);
    const all = Array.from({ length: 5 }, (_, i) => `## 第 ${i} 件\n要不要？`);
    expect(later(all.join('\n\n')).says).toBe('还有 2 件，要你定');
  });

  it('counts nothing as seen that is behind it, until it is shown', () => {
    const marks = (events: Event[], o = noneOpened) => {
      const items = conversation(events);
      const ends = turnEnds(items, turnTimes(events).ended);
      return [...cutShort(items, replyTurns(items, ends).marks, o)];
    };
    const many = [...start(), ...told('ready', things(7))];
    expect(marks(many)).toEqual(['5']);
    expect(marks(many, openReply(noneOpened, '5'))).toEqual([]);
    expect(marks([...start(), ...told('ready', things(3))])).toEqual([]);
    // What the user asked for is answered in full.
    expect(marks([...start(), ...asks('都怎么样了', things(7))])).toEqual([]);
  });
});

describe('how it looks', () => {
  const tasks: Record<string, DeviceTask> = {
    t_a1: {
      ...aTask({ id: 't_a1', title: '登录页白屏' }),
      device: '',
      key: 't_a1',
    },
  };
  const none = () => {};
  const show = (events: Event[], opened: Opened = noneOpened) => {
    const items = conversation(events);
    return renderToStaticMarkup(
      <OtherTasks.Provider
        value={{
          find: (_, id) => tasks[id],
          deviceName: () => '',
          online: () => true,
          open: none,
        }}
      >
        <Blocks
          items={foldProgress(items, events)}
          workdir="/w"
          device=""
          onOpen={none}
          onStep={none}
          ends={turnEnds(items, turnTimes(events).ended)}
          boss={{ name: '小北' }}
          opened={opened}
          onOpened={none}
        />
      </OtherTasks.Provider>,
    );
  };

  it('is a line, then a line for each turn with the way to its task, then all of one', () => {
    const events = [
      ...start(),
      ...told('progress', '改好了。原因是缓存没清'),
      ...told('progress', '合好了'),
    ];
    const line = lines(events)[0];
    let out = show(events);
    expect(out).toContain('2 条，最近：合好了');
    expect(out).toContain('aria-expanded="false"');
    expect(out).not.toContain('改好了');
    out = show(events, toggleLine(noneOpened, line));
    expect(out).toContain('改好了');
    expect(out).toContain('看任务');
    expect(out).not.toContain('原因是缓存没清');
    const all = toggleTurn(toggleLine(noneOpened, line), line.turns[0].seq);
    out = show(events, all);
    expect(out).toContain('原因是缓存没清');
    expect(out).toContain('「登录页白屏」这一轮做完了');
  });

  it('has the rest of many things behind a line that stands out', () => {
    const text = [0, 1, 2, 3, 4]
      .map((i) => `## 第 ${i} 件好了\n试一下`)
      .join('\n\n');
    const many = [...start(), ...told('ready', text)];
    const out = show(many);
    expect(out).toContain('还有 2 件');
    expect(out).toContain('第 2 件好了');
    expect(out).not.toContain('第 3 件好了');
    const all = show(many, openReply(noneOpened, '5'));
    expect(all).toContain('第 4 件好了');
    expect(all).not.toContain('还有 2 件');
    expect(show([...start(), ...asks('都怎么样了', text)])).toContain(
      '第 4 件好了',
    );
  });

  it('says above the rest why the user hears of it, and nothing above an answer to them', () => {
    const marks: [TurnWord, string][] = [
      ['decide', '要你定'],
      ['ready', '可以试了'],
      ['read', '可以看了'],
      ['asked', '你说过要告诉你的'],
      ['stuck', '出了问题，我解决不了'],
      ['failed', '出了问题'],
    ];
    for (const [word, mark] of marks) {
      const out = show([...start(), ...told(word, '看这里')]);
      expect(out).toContain(`${mark}</div>`);
      // Its face is only above the answer before that.
      expect(out.split('reply-who').length - 1).toBe(1);
    }
    const plain = show([...start(), ...told(undefined, '看这里')]);
    expect(plain).not.toContain('reply-mark');
    expect(plain.split('reply-who').length - 1).toBe(2);
  });
});
