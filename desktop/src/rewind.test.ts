import { describe, expect, it } from 'vitest';
import {
  hiddenSeqs,
  retryFrom,
  rewindTargets,
  rewoundText,
  visibleEvents,
} from '../../shared/rewind';
import { conversation } from '../../shared/state';
import { turnTimes } from '../../shared/turns';
import type { Event, RewindInfo } from '../../shared/types';

let seq = 0;
const ev = (type: Event['type'], over: Partial<Event> = {}) =>
  ({
    task_id: 't1',
    seq: ++seq,
    ts: new Date(Date.UTC(2026, 11, 23, 6, 0, seq)).toISOString(),
    type,
    ...over,
  }) as Event;
const turn = (text: string) => [
  ev('user_message', { text, agent_msg_id: `u-${text}` }),
  ev('status', { status: 'running' }),
  ev('assistant_text', { text: `收到：${text}` }),
  ev('turn_done', { agent_msg_id: `a-${text}` }),
  ev('status', { status: 'idle' }),
];
const rewound = (to: number, rewind: Partial<RewindInfo>, text = '二') =>
  ev('rewound', { text, rewind: { to_seq: to, ...rewind } });

describe('rewinds', () => {
  it('hide the turns a conversation rewind went back on', () => {
    seq = 0;
    const events = [...turn('一'), ...turn('二'), ...turn('三')];
    const back = rewound(6, { conversation: true, turns: 2 });
    const all = [...events, back, ...turn('四')];
    expect([...hiddenSeqs(all)]).toEqual([6, 7, 8, 9, 10, 11, 12, 13, 14, 15]);
    const vis = visibleEvents(all);
    expect(conversation(vis).map((b) => b.kind)).toEqual([
      'user',
      'say',
      'rewound',
      'user',
      'say',
    ]);
    expect(turnTimes(vis).ended).toHaveLength(2);
    // Shown, the turns come back, the line still closing them.
    expect(visibleEvents(all, new Set([back.seq]))).toEqual(all);
  });

  it('keep a rewind inside a later one hidden until both are shown', () => {
    seq = 0;
    const events = [...turn('一'), ...turn('二')];
    const inner = rewound(6, { conversation: true, turns: 1 });
    const more = turn('三');
    const outer = rewound(1, { conversation: true, turns: 2 }, '一');
    const all = [...events, inner, ...more, outer];
    expect(visibleEvents(all).map((e) => e.seq)).toEqual([outer.seq]);
    const once = visibleEvents(all, new Set([outer.seq])).map((e) => e.seq);
    expect(once).toContain(inner.seq);
    expect(once).not.toContain(6);
  });

  it('only of the code hides nothing', () => {
    seq = 0;
    const all = [...turn('一'), rewound(1, { code: true, files: ['a.txt'] })];
    expect(hiddenSeqs(all).size).toBe(0);
    expect(conversation(all).at(-1)).toMatchObject({
      kind: 'rewound',
      conversation: false,
      text: '已把 1 个文件恢复到「二」发出之前',
    });
  });

  it('describe themselves', () => {
    expect(
      rewoundText(
        ev('rewound', {
          rewind: {
            to_seq: 1,
            conversation: true,
            code: true,
            turns: 2,
            files: ['a', 'b'],
          },
        }),
      ),
    ).toBe('已回退 2 轮，恢复了 2 个文件');
    expect(
      rewoundText(
        ev('rewound', { rewind: { to_seq: 1, conversation: true, turns: 1 } }),
      ),
    ).toBe('已回退 1 轮');
    expect(
      rewoundText(
        ev('rewound', {
          text: '把这个很长很长的需求一口气全部都做完然后再告诉我结果',
          rewind: { to_seq: 1, code: true, files: ['a'] },
        }),
      ),
    ).toBe(
      '已把 1 个文件恢复到「把这个很长很长的需求一口气全部都做完然后…」发出之前',
    );
  });
});

describe('rewindTargets', () => {
  it('are the messages that opened a turn, not steers or sub-agent messages', () => {
    seq = 0;
    const first = turn('一');
    const steer = [
      ev('user_message', { text: '二' }),
      ev('status', { status: 'running' }),
      ev('user_message', { text: '插话' }),
      ev('user_message', { text: '子', parent_tool_use_id: 'call' }),
      ev('turn_done'),
      ev('status', { status: 'idle' }),
    ];
    const afterCrash = [
      ev('user_message', { text: '三' }),
      ev('status', { status: 'error' }),
      ev('user_message', { text: '四' }),
    ];
    const got = rewindTargets([...first, ...steer, ...afterCrash]);
    expect([...got]).toEqual(['1', '6', '12', '14']);
  });

  it('does not take the first message of a partial window as opening a turn', () => {
    seq = 0;
    const steer = ev('user_message', { text: '窗口里的第一条' });
    const rest = [
      ev('user_message', { text: '插话' }),
      ev('turn_done'),
      ev('user_message', { text: '下一轮' }),
      ev('turn_done'),
    ];
    const events = [steer, ...rest];
    expect([...rewindTargets(events, false)]).toEqual([String(rest[2].seq)]);
  });
});

describe('retrying a changed message', () => {
  const run = async (back: string | null, send: string | null) => {
    const did: string[] = [];
    const step = (name: string, answer: string | null) => async () => {
      did.push(name);
      return answer;
    };
    const r = await retryFrom(step('back', back), step('send', send));
    return { ...r, did };
  };

  it.each([
    [null, null, { went: true, error: null, did: ['back', 'send'] }],
    [
      '任务正在运行',
      null,
      { went: false, error: '任务正在运行', did: ['back'] },
    ],
    [null, '连不上', { went: true, error: '连不上', did: ['back', 'send'] }],
  ])('goes back: %s, sends: %s', async (back, send, want) => {
    expect(await run(back, send)).toEqual(want);
  });
});
