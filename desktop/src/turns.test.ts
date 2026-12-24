import { describe, expect, it } from 'vitest';
import {
  type AgentCard,
  awaitingReply,
  conversation,
} from '../../shared/state';
import {
  agentRecentRows,
  agentStepsEnded,
  endedSteps,
  recentRows,
  turnEnds,
  turnTimes,
} from '../../shared/turns';
import type { Event } from '../../shared/types';

let seq = 0;
const at = (sec: number) =>
  new Date(Date.UTC(2026, 11, 16, 6, 0, sec)).toISOString();
const ev = (type: Event['type'], sec: number, over: Partial<Event> = {}) =>
  ({ task_id: 't1', seq: ++seq, ts: at(sec), type, ...over }) as Event;

describe('turnTimes', () => {
  it('times each turn from its first message to how it ended', () => {
    seq = 0;
    const events = [
      ev('user_message', 0, { text: '一' }),
      ev('status', 0, { status: 'running' }),
      ev('assistant_text', 5, { text: '好' }),
      ev('turn_done', 6),
      ev('status', 6, { status: 'idle' }),
      ev('user_message', 10, { text: '二' }),
      ev('status', 10, { status: 'running' }),
      ev('status', 30, { status: 'interrupted' }),
      ev('user_message', 40, { text: '三' }),
      ev('error', 41, { text: '坏了' }),
      ev('status', 42, { status: 'error' }),
    ];
    expect(turnTimes(events)).toEqual({
      ended: [
        {
          start: at(0),
          end: at(6),
          endSeq: 4,
          ms: 6000,
          outcome: 'done',
          fork: { seq: 4, ok: false },
        },
        {
          start: at(10),
          end: at(30),
          endSeq: 8,
          ms: 20000,
          outcome: 'interrupted',
        },
        { start: at(40), end: at(42), endSeq: 11, ms: 2000, outcome: 'error' },
      ],
    });
  });

  it('keeps timing through a steer, an approval and a sub-agent', () => {
    seq = 0;
    const events = [
      ev('user_message', 0, { text: '一' }),
      ev('status', 0, { status: 'running' }),
      ev('status', 3, { status: 'waiting' }),
      ev('status', 4, { status: 'running' }),
      ev('user_message', 8, { text: '插一句' }),
      ev('turn_done', 9, { parent_tool_use_id: 'a1' }),
      ev('turn_done', 12),
    ];
    expect(turnTimes(events).ended).toEqual([
      {
        start: at(0),
        end: at(12),
        endSeq: 7,
        ms: 12000,
        outcome: 'done',
        fork: { seq: 7, ok: false },
      },
    ]);
  });

  it('lets a turn be forked where its turn_done names the agent message', () => {
    seq = 0;
    const events = [
      ev('user_message', 0, { text: '一' }),
      ev('turn_done', 2, { agent_msg_id: 'u1', is_error: true }),
      ev('status', 2, { status: 'error' }),
      ev('user_message', 4, { text: '二' }),
      ev('status', 5, { status: 'interrupted' }),
    ];
    expect(turnTimes(events).ended.map((t) => t.fork)).toEqual([
      { seq: 2, ok: true },
      undefined,
    ]);
  });

  it('says when the running turn started', () => {
    seq = 0;
    const events = [
      ev('user_message', 0),
      ev('turn_done', 2),
      ev('user_message', 7),
      ev('status', 7, { status: 'running' }),
    ];
    expect(turnTimes(events)).toEqual({
      ended: [
        {
          start: at(0),
          end: at(2),
          endSeq: 2,
          ms: 2000,
          outcome: 'done',
          fork: { seq: 2, ok: false },
        },
      ],
      running: at(7),
    });
  });

  it('starts the first turn at its init script', () => {
    seq = 0;
    const events = [
      ev('init_script_start', 0, { text: '一' }),
      ev('init_script_done', 20),
      ev('user_message', 20, { text: '一' }),
      ev('turn_done', 25),
    ];
    expect(turnTimes(events).ended[0]).toMatchObject({
      start: at(0),
      ms: 25000,
    });
  });

  it('ignores an ending with no turn and a turn with no time', () => {
    seq = 0;
    expect(turnTimes([ev('turn_done', 1)]).ended).toEqual([]);
    seq = 0;
    const blank = [
      { ...ev('user_message', 0), ts: '' },
      ev('turn_done', 3),
    ] as Event[];
    expect(turnTimes(blank).ended).toEqual([
      {
        start: '',
        end: at(3),
        endSeq: 2,
        ms: undefined,
        outcome: 'done',
        fork: { seq: 2, ok: false },
      },
    ]);
  });
});

describe('turnEnds', () => {
  it('puts each turn end after the last block it covers', () => {
    seq = 0;
    const events = [
      ev('user_message', 0, { text: '一' }),
      ev('tool_call', 1, { tool: 'Bash', tool_use_id: 'u1', input: {} }),
      ev('tool_result', 2, { tool_use_id: 'u1', text: 'ok' }),
      ev('tool_call', 3, { tool: 'Read', tool_use_id: 'u2', input: {} }),
      ev('tool_result', 4, { tool_use_id: 'u2', text: 'ok' }),
      ev('turn_done', 5),
      ev('user_message', 10, { text: '二' }),
      ev('status', 11, { status: 'interrupted' }),
      ev('user_message', 20, { text: '三' }),
    ];
    const items = conversation(events);
    const ends = turnEnds(items, turnTimes(events).ended);
    // The two steps fold into the block keyed by the first one (seq 2).
    expect([...ends.keys()]).toEqual(['2', '8']);
    expect(ends.get('2')?.outcome).toBe('done');
    expect(ends.get('8')?.outcome).toBe('interrupted');
  });

  it('skips the init block and turns with nothing to follow', () => {
    seq = 0;
    const events = [
      ev('init_script_start', 0),
      ev('init_script_done', 1, { is_error: true, text: '脚本失败' }),
      ev('status', 1, { status: 'error' }),
    ];
    const items = conversation(events);
    expect(turnEnds(items, turnTimes(events).ended).size).toBe(0);
  });
});

describe('endedSteps', () => {
  // Two commands in one group, keyed by the first (seq 2).
  const run = () => [
    ev('user_message', 0, { text: '检查' }),
    ev('tool_call', 1, { tool: 'Bash', tool_use_id: 'u1', input: {} }),
    ev('tool_result', 2, { tool_use_id: 'u1', text: 'ok' }),
    ev('tool_call', 3, { tool: 'Bash', tool_use_id: 'u2', input: {} }),
  ];
  const over = (events: Event[]) => [
    ...endedSteps(conversation(events), turnTimes(events).ended),
  ];

  it('lists nothing while the turn runs, also while it waits for an answer', () => {
    seq = 0;
    expect(
      over([
        ...run(),
        ev('permission_request', 4, { request_id: 'r2', tool_use_id: 'u2' }),
      ]),
    ).toEqual([]);
  });

  it.each([
    ['a reply', () => [ev('assistant_text', 5), ev('turn_done', 6)]],
    ['an interruption', () => [ev('status', 5, { status: 'interrupted' })]],
    [
      'an error',
      () => [
        ev('error', 5, { text: '坏了' }),
        ev('status', 6, { status: 'error' }),
      ],
    ],
  ] as const)('ends the steps of a turn that ended with %s', (_, ending) => {
    seq = 0;
    expect(over([...run(), ...ending()])).toEqual(['2']);
  });

  it('keeps the steps of earlier turns ended and those of the running turn open', () => {
    seq = 0;
    expect(
      over([
        ...run(),
        ev('turn_done', 5),
        ev('user_message', 10, { text: '再查' }),
        ev('tool_call', 11, { tool: 'Read', tool_use_id: 'u3', input: {} }),
      ]),
    ).toEqual(['2']);
  });

  it('ends a thought without steps with its turn', () => {
    seq = 0;
    const events = [
      ev('user_message', 0, { text: '想想' }),
      ev('thinking', 1, { text: '想' }),
    ];
    expect(over(events)).toEqual([]);
    expect(over([...events, ev('turn_done', 2)])).toEqual(['2']);
  });

  it('counts a group by its newest step, so one the agent adds to is still open', () => {
    seq = 0;
    expect(
      over([
        ...run(),
        ev('turn_done', 5),
        ev('tool_call', 6, { tool: 'Read', tool_use_id: 'u3', input: {} }),
      ]),
    ).toEqual([]);
    seq = 0;
    expect(
      over([...run(), ev('turn_done', 5), ev('thinking', 6, { text: '想' })]),
    ).toEqual([]);
  });
});

describe('recentRows', () => {
  const cmd = (id: string, sec = 1) => [
    ev('tool_call', sec, { tool: 'Bash', tool_use_id: id, input: {} }),
    ev('tool_result', sec, { tool_use_id: id, text: 'ok' }),
  ];
  const recent = (events: Event[]) => [
    ...recentRows(conversation(events), turnTimes(events)),
  ];

  it('is the newest steps and thoughts, counted across the replies between them, with a place left for the next', () => {
    seq = 0;
    const events = [
      ev('user_message', 0, { text: '查' }),
      ...cmd('u1'), // 2
      ...cmd('u2'), // 4
      ev('thinking', 1, { text: '想' }), // 6
      ...cmd('u3'), // 7
      ev('assistant_text', 2, { text: '查到了' }),
      ...cmd('u4'), // 10
    ];
    expect(recent(events)).toEqual(['10', '7', '6', '4']);
    const [call] = cmd('u5'); // 12
    expect(recent([...events, call])).toEqual(['12', '10', '7', '6', '4']);
  });

  // What is on screen: the rows, and the line that says the agent thinks when no row does.
  const shown = (events: Event[], count: number) => {
    const items = conversation(events);
    return (
      recentRows(items, turnTimes(events), count).size +
      (awaitingReply(items, 'running') ? 1 : 0)
    );
  };

  it.each([5, 3])('never goes over %i lines, nor back and forth', (count) => {
    seq = 0;
    const events = [ev('user_message', 0, { text: '查' })];
    const seen = [shown(events, count)];
    const add = (e: Event) => {
      events.push(e);
      seen.push(shown(events, count));
    };
    for (let i = 0; i < 8; i++) {
      add(ev('thinking_delta', 1, { text: '想' }));
      add(ev('thinking', 1, { text: '想好了' }));
      const call = { tool: 'Bash', input: {} };
      add(ev('tool_call', 1, { ...call, tool_use_id: `a${i}` }));
      add(ev('tool_call', 1, { ...call, tool_use_id: `b${i}` }));
      // The later one is done first.
      add(ev('tool_result', 1, { tool_use_id: `b${i}`, text: 'ok' }));
      add(ev('tool_result', 1, { tool_use_id: `a${i}`, text: 'ok' }));
    }
    expect(Math.max(...seen)).toBe(count);
    expect(seen).toEqual([...seen].sort((a, b) => a - b));
  });

  it('counts a thought that has no step yet', () => {
    seq = 0;
    expect(
      recent([
        ev('user_message', 0, { text: '查' }),
        ev('thinking_delta', 1, { text: '想' }),
      ]),
    ).toEqual(['2']);
  });

  it('leaves out questions, which are never folded', () => {
    seq = 0;
    const events = [
      ev('user_message', 0, { text: '查' }),
      ...cmd('u1'), // 2
      ev('tool_call', 1, {
        tool: 'AskUserQuestion',
        tool_use_id: 'q1',
        input: {},
      }),
      ev('tool_result', 1, { tool_use_id: 'q1', text: '好' }),
      ...cmd('u2'), // 6
    ];
    expect(recent(events)).toEqual(['6', '2']);
  });

  it('never reaches back into an earlier turn, and is empty once the turn is over', () => {
    seq = 0;
    const events = [
      ev('user_message', 0, { text: '一' }),
      ...cmd('u1'),
      ev('turn_done', 2),
      ev('user_message', 3, { text: '二' }),
      ...cmd('u2', 4), // 6
    ];
    expect(recent(events)).toEqual(['6']);
    expect(recent([...events, ev('turn_done', 5)])).toEqual([]);
    expect(
      recent([...events, ev('status', 5, { status: 'interrupted' })]),
    ).toEqual([]);
  });
});

describe('agentRecentRows', () => {
  it('keeps the newest five of a sub-agent until it ends', () => {
    seq = 0;
    const events = [
      ev('tool_call', 0, {
        tool: 'Agent',
        tool_use_id: 'a1',
        input: { description: '检查' },
      }),
      ...[1, 2, 3, 4, 5, 6].map((n) =>
        ev('tool_call', n, {
          tool: 'Bash',
          tool_use_id: `s${n}`,
          input: {},
          parent_tool_use_id: 'a1',
        }),
      ),
    ];
    const card = (list: Event[]) => conversation(list)[0] as AgentCard;
    expect([...agentRecentRows(card(events))]).toEqual([
      '7',
      '6',
      '5',
      '4',
      '3',
    ]);
    expect([
      ...agentRecentRows(
        card([
          ...events,
          ev('tool_result', 7, { tool_use_id: 'a1', text: '好' }),
        ]),
      ),
    ]).toEqual([]);
  });
});

describe('agentStepsEnded', () => {
  it('ends the steps of a sub-agent with the sub-agent, after the main turn', () => {
    seq = 0;
    const events = [
      ev('tool_call', 0, {
        tool: 'Agent',
        tool_use_id: 'a1',
        input: { description: '后台检查' },
      }),
      ev('task_started', 1, { tool_use_id: 'a1', background: true }),
      ev('tool_result', 2, { tool_use_id: 'a1', text: '已在后台启动' }),
      ev('tool_call', 3, {
        tool: 'Bash',
        tool_use_id: 's1',
        input: {},
        parent_tool_use_id: 'a1',
      }),
      ev('turn_done', 4),
    ];
    const card = (list: Event[]) => conversation(list)[0] as AgentCard;
    expect(card(events).state).toBe('background');
    expect([...agentStepsEnded(card(events))]).toEqual([]);
    const ended = card([
      ...events,
      ev('task_finished', 5, {
        tool_use_id: 'a1',
        step_status: 'completed',
      }),
    ]);
    expect([...agentStepsEnded(ended)]).toEqual(['4']);
  });
});
