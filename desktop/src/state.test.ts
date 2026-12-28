import { describe, expect, it } from 'vitest';
import {
  askText,
  activeAt,
  awaitingReply,
  conversation,
  dirName,
  editDiff,
  feed,
  initialState,
  isLive,
  pendingRequests,
  queueOf,
  permissionTitle,
  reduce,
  runText,
  requestDetail,
  requestField,
  resolvedText,
  groupLine,
  loneStep,
  rowState,
  type StepGroup,
  stepsSummary,
  thoughtLine,
  toolLabel,
  withCarried,
  type State,
  type AgentCard,
  type Block,
} from '../../shared/state';
import { pack, unpack } from '../../shared/lastseen';
import type { DeviceNotice } from '../../shared/notice';
import type { Event, Task } from '../../shared/types';

const task = (over: Partial<Task>): Task => ({
  id: 't1',
  title: 't',
  agent: 'claude-code',
  workdir: '/w',
  permission_mode: 'ask',
  status: 'idle',
  agent_session_id: 's',
  model: '',
  created_at: '2026-12-14T08:00:00Z',
  updated_at: '2026-12-14T08:00:00Z',
  last_seq: 0,
  last_error: '',
  ...over,
});

let seq = 0;
const ev = (type: Event['type'], over: Partial<Event> = {}): Event => ({
  task_id: 't1',
  seq: ++seq,
  ts: '',
  type,
  ...over,
});

describe('reduce', () => {
  it('appends events in order and ignores replays', () => {
    let s: State = initialState;
    const a = ev('user_message');
    const b = ev('text_delta');
    for (const e of [a, b, a, b])
      s = reduce(s, {
        type: 'notice',
        notice: { kind: 'event', event: e, device: '' },
      });
    expect(s.events.t1.map((e) => e.seq)).toEqual([a.seq, b.seq]);
  });

  it('keeps the newer task snapshot', () => {
    let s = reduce(initialState, {
      type: 'notice',
      notice: {
        kind: 'task',
        task: task({ last_seq: 5, status: 'idle' }),
        device: '',
      },
    });
    s = reduce(s, {
      type: 'notice',
      notice: {
        kind: 'task',
        task: task({ last_seq: 3, status: 'running' }),
        device: '',
      },
    });
    expect(s.tasks.t1.status).toBe('idle');
    s = reduce(s, {
      type: 'notice',
      notice: {
        kind: 'task',
        task: task({ last_seq: 5, permission_mode: 'all' }),
        device: '',
      },
    });
    expect(s.tasks.t1.permission_mode).toBe('all');
  });

  describe('when a task was last active', () => {
    const on = (s: State, notice: DeviceNotice) =>
      reduce(s, { type: 'notice', notice });
    const says = (s: State, over: Partial<Task>) =>
      on(s, { kind: 'task', task: task(over), device: 'nB' });
    const at = (n: number) => `2026-12-24T08:0${n}:00Z`;
    const active = (s: State) => activeAt(s.tasks['nB/t1']);

    it('is what its device says, and moves with input and answers only', () => {
      let s = says(initialState, { updated_at: at(3), active_at: at(1) });
      expect(active(s)).toBe(at(1));
      const step = (over: Partial<Event>, n: number) => {
        const { type, ...rest } = over;
        s = on(s, {
          kind: 'event',
          event: ev(type!, { ...rest, ts: at(n) }),
          device: 'nB',
        });
        return active(s);
      };
      expect(step({ type: 'user_message' }, 2)).toBe(at(2));
      expect(step({ type: 'assistant_text' }, 3)).toBe(at(2));
      expect(step({ type: 'permission_resolved' }, 3)).toBe(at(2));
      expect(step({ type: 'turn_done', parent_tool_use_id: 'x' }, 3)).toBe(
        at(2),
      );
      expect(
        step({ type: 'permission_resolved', answers: { q: 'a' } }, 4),
      ).toBe(at(4));
      expect(
        step(
          { type: 'queue', queue: [{ id: 'q', text: '', created_at: at(5) }] },
          6,
        ),
      ).toBe(at(5));
      expect(step({ type: 'turn_done' }, 7)).toBe(at(7));
      expect(step({ type: 'status', status: 'idle' }, 8)).toBe(at(7));
      expect(step({ type: 'status', status: 'error' }, 9)).toBe(at(9));
      // One that comes again does not take it back.
      expect(step({ type: 'user_message' }, 2)).toBe(at(9));
    });

    it('is kept through a turn, also over a restart, where the device is too old to say', () => {
      let s = says(initialState, { status: 'running', updated_at: at(2) });
      s = says(s, { status: 'waiting', updated_at: at(3) });
      const kept = unpack(
        pack('u1', Object.values(s.tasks), {}, () => 'box'),
        'u1',
      );
      s = reduce(initialState, { type: 'restore', tasks: kept!.tasks });
      s = says(s, { status: 'running', updated_at: at(4) });
      expect(active(s)).toBe(at(2));
      s = says(s, { status: 'idle', updated_at: at(5) });
      expect(active(s)).toBe(at(5));
      s = says(s, { status: 'running', updated_at: at(6) });
      expect(active(s)).toBe(at(6));
    });
  });

  it('keeps the same task id on different devices apart', () => {
    let s = initialState;
    for (const device of ['', 'nB']) {
      s = reduce(s, {
        type: 'notice',
        notice: { kind: 'task', task: task({ title: device || 'me' }), device },
      });
      s = reduce(s, {
        type: 'notice',
        notice: { kind: 'event', event: ev('user_message'), device },
      });
    }
    expect(s.tasks.t1).toMatchObject({ title: 'me', device: '', key: 't1' });
    expect(s.tasks['nB/t1']).toMatchObject({ title: 'nB', device: 'nB' });
    expect(s.events.t1).toHaveLength(1);
    expect(s.events['nB/t1']).toHaveLength(1);
  });

  it('renames the task on a title event and keeps it out of the conversation', () => {
    let s = reduce(initialState, {
      type: 'notice',
      notice: { kind: 'task', task: task({ title: '旧名字' }), device: 'nB' },
    });
    const rename = ev('title', { text: '新名字' });
    s = reduce(s, {
      type: 'notice',
      notice: { kind: 'event', event: rename, device: 'nB' },
    });
    expect(s.tasks['nB/t1'].title).toBe('新名字');
    expect(s.events['nB/t1']).toEqual([rename]);
    expect(feed([rename])).toEqual([]);
    expect(conversation([rename])).toEqual([]);
    const orphan = reduce(initialState, {
      type: 'notice',
      notice: { kind: 'event', event: ev('title', { text: 'x' }), device: '' },
    });
    expect(orphan.tasks).toEqual({});
  });

  it('puts loaded history before the live tail, once', () => {
    const at = (n: number) => ({
      task_id: 't1',
      seq: n,
      ts: '',
      type: 'text_delta' as const,
    });
    let s = initialState;
    for (const n of [7, 8])
      s = reduce(s, {
        type: 'notice',
        notice: { kind: 'event', event: at(n), device: 'nB' },
      });
    expect(s.loaded['nB/t1']).toBeUndefined();
    s = reduce(s, {
      type: 'notice',
      notice: {
        kind: 'history',
        task_id: 't1',
        events: [1, 2, 3, 7].map(at),
        complete: false,
        device: 'nB',
      },
    });
    expect(s.events['nB/t1'].map((e) => e.seq)).toEqual([1, 2, 3, 7, 8]);
    expect(s.loaded['nB/t1']).toBe(true);
    s = reduce(s, {
      type: 'notice',
      notice: { kind: 'event', event: at(9), device: 'nB' },
    });
    expect(s.events['nB/t1'].map((e) => e.seq)).toEqual([1, 2, 3, 7, 8, 9]);
  });

  it('takes what a page joined in place of the pieces that came in live', () => {
    const piece = (seq: number, text: string) => ({
      task_id: 't1',
      seq,
      ts: '',
      type: 'thinking_delta' as const,
      text,
    });
    let s = initialState;
    for (const e of [piece(3, 'c'), piece(4, 'd'), piece(5, 'e')])
      s = reduce(s, {
        type: 'notice',
        notice: { kind: 'event', event: e, device: '' },
      });
    s = reduce(s, {
      type: 'notice',
      notice: {
        kind: 'history',
        task_id: 't1',
        events: [piece(1, 'a'), piece(4, 'bcd')],
        complete: true,
        device: '',
      },
    });
    expect(s.events.t1.map((e) => e.text).join('')).toBe('abcde');
  });

  it('keeps what the latest page carried apart, until it is loaded or out of date', () => {
    const at = (seq: number, over: Partial<Event> = {}): Event => ({
      task_id: 't1',
      seq,
      ts: '',
      type: 'assistant_text',
      ...over,
    });
    const queue = at(3, {
      type: 'queue',
      carried: true,
      queue: [{ id: 'q1', text: '再看看', created_at: '' }],
    });
    const load = (kind: 'history' | 'earlier', events: Event[]) =>
      ({
        type: 'notice',
        notice: { kind, task_id: 't1', events, complete: false, device: '' },
      }) as const;
    const queued = (s: typeof initialState) =>
      queueOf(withCarried(s.carried.t1, s.events.t1)).items.map((q) => q.id);
    let s = reduce(initialState, load('history', [queue, at(7), at(8)]));
    expect(s.events.t1.map((e) => e.seq)).toEqual([7, 8]);
    expect(queued(s)).toEqual(['q1']);
    s = reduce(s, load('earlier', [at(5), at(6)]));
    expect(queued(s)).toEqual(['q1']);
    const older = reduce(
      s,
      load('earlier', [{ ...queue, carried: undefined }]),
    );
    expect(withCarried(older.carried.t1, older.events.t1)).toBe(
      older.events.t1,
    );
    s = reduce(s, {
      type: 'notice',
      notice: { kind: 'event', event: at(9, { type: 'queue' }), device: '' },
    });
    expect(queued(s)).toEqual([]);
    s = reduce(s, { type: 'notice', notice: { kind: 'reset', device: '' } });
    expect(s.carried.t1).toBeUndefined();
  });

  it('marks a task without history as loaded', () => {
    const s = reduce(initialState, {
      type: 'notice',
      notice: {
        kind: 'history',
        task_id: 't1',
        events: [],
        complete: true,
        device: '',
      },
    });
    expect(s.loaded.t1).toBe(true);
    expect(s.events.t1).toEqual([]);
  });

  it('prepends an older page, merges by seq, and remembers when the start is reached', () => {
    const at = (n: number) => ({
      task_id: 't1',
      seq: n,
      ts: '',
      type: 'text_delta' as const,
    });
    let s = reduce(initialState, {
      type: 'notice',
      notice: {
        kind: 'history',
        task_id: 't1',
        events: [4, 5].map(at),
        complete: false,
        device: '',
      },
    });
    expect(s.events.t1.map((e) => e.seq)).toEqual([4, 5]);
    expect(s.complete.t1).toBeUndefined();
    s = reduce(s, {
      type: 'notice',
      notice: {
        kind: 'earlier',
        task_id: 't1',
        events: [1, 2, 4].map(at),
        complete: false,
        device: '',
      },
    });
    expect(s.events.t1.map((e) => e.seq)).toEqual([1, 2, 4, 5]);
    expect(s.complete.t1).toBeUndefined();
    s = reduce(s, {
      type: 'notice',
      notice: {
        kind: 'earlier',
        task_id: 't1',
        events: [at(1)],
        complete: true,
        device: '',
      },
    });
    expect(s.complete.t1).toBe(true);
    s = reduce(s, { type: 'notice', notice: { kind: 'reset', device: '' } });
    expect(s.complete.t1).toBeUndefined();
  });

  it('ignores a child event whose sub-agent call is not in the window yet', () => {
    const child = ev('text_delta', {
      parent_tool_use_id: 'agent1',
      text: '子 agent 说的话',
    });
    const call = ev('tool_call', {
      tool: 'Agent',
      tool_use_id: 'agent1',
      input: { description: '做事', prompt: '做' },
    });
    expect(conversation([child])).toEqual([]);
    const items = conversation([call, child]);
    expect(items).toHaveLength(1);
    expect(items[0]).toMatchObject({ kind: 'agent', id: 'agent1' });
  });

  it('forgets the events of one device when its stream starts over', () => {
    let s = initialState;
    for (const device of ['', 'nB', 'nC']) {
      s = reduce(s, {
        type: 'notice',
        notice: { kind: 'task', task: task({}), device },
      });
      s = reduce(s, {
        type: 'notice',
        notice: {
          kind: 'history',
          task_id: 't1',
          events: [ev('user_message')],
          complete: true,
          device,
        },
      });
    }
    s = reduce(s, { type: 'notice', notice: { kind: 'reset', device: 'nB' } });
    expect(Object.keys(s.events).sort()).toEqual(['nC/t1', 't1']);
    expect(Object.keys(s.loaded).sort()).toEqual(['nC/t1', 't1']);
    expect(s.tasks['nB/t1']).toBeDefined();
    s = reduce(s, { type: 'notice', notice: { kind: 'reset', device: '' } });
    expect(Object.keys(s.events)).toEqual(['nC/t1']);
    expect(Object.keys(s.loaded)).toEqual(['nC/t1']);
  });

  it('remembers having been connected', () => {
    let s = reduce(initialState, { type: 'connection', connection: 'down' });
    expect(s.everConnected).toBe(false);
    s = reduce(s, { type: 'connection', connection: 'up' });
    s = reduce(s, { type: 'connection', connection: 'down' });
    expect(s).toMatchObject({ connection: 'down', everConnected: true });
  });
});

describe('feed', () => {
  it('replaces streamed text with the final reply', () => {
    const items = feed([
      ev('user_message', { text: '你好' }),
      ev('text_delta', { text: '收' }),
      ev('text_delta', { text: '到' }),
      ev('assistant_text', { text: '收到：你好' }),
      ev('turn_done'),
    ]);
    expect(items.map((i) => [i.kind, 'text' in i ? i.text : ''])).toEqual([
      ['user', '你好'],
      ['say', '收到：你好'],
    ]);
  });

  it('shows text still streaming', () => {
    const items = feed([
      ev('text_delta', { text: '1\n' }),
      ev('text_delta', { text: '2\n' }),
    ]);
    expect(items).toMatchObject([
      { kind: 'say', text: '1\n2\n', streaming: true },
    ]);
  });

  it('attaches results and denials to tool calls', () => {
    const items = feed([
      ev('tool_call', {
        tool: 'Bash',
        tool_use_id: 'u1',
        input: { command: 'make' },
      }),
      ev('permission_request', {
        request_id: 'p1',
        tool_use_id: 'u1',
        tool: 'Bash',
      }),
      ev('permission_resolved', {
        request_id: 'p1',
        decision: 'deny',
        reason: 'user',
      }),
      ev('tool_result', { tool_use_id: 'u1', text: 'denied', is_error: true }),
      ev('tool_call', {
        tool: 'Read',
        tool_use_id: 'u2',
        input: { file_path: '/etc/hosts' },
      }),
      ev('permission_request', {
        request_id: 'p2',
        tool_use_id: 'u2',
        tool: 'Read',
      }),
      ev('permission_resolved', {
        request_id: 'p2',
        decision: 'deny',
        reason: 'auto',
        text: '路径不在工作目录白名单内',
      }),
    ]);
    expect(items).toMatchObject([
      {
        kind: 'tool',
        tool: 'Bash',
        result: 'denied',
        isError: true,
        denied: '你拒绝了',
      },
      {
        kind: 'tool',
        tool: 'Read',
        denied: '已自动拒绝：路径不在工作目录白名单内',
      },
    ]);
  });

  it.each([
    ['auto', undefined, '已自动拒绝'],
    [
      'auto',
      '路径不在工作目录白名单内',
      '已自动拒绝：路径不在工作目录白名单内',
    ],
    ['interrupt', undefined, '任务中断，已拒绝'],
    ['expired', undefined, '审批已作废'],
    ['cancelled', undefined, 'Agent 撤回了这次请求'],
  ] as const)(
    'names why a denied step (%s) was denied',
    (reason, text, want) => {
      const items = feed([
        ev('tool_call', {
          tool: 'Bash',
          tool_use_id: 'u1',
          input: { command: 'make' },
        }),
        ev('permission_request', {
          request_id: 'p1',
          tool_use_id: 'u1',
          tool: 'Bash',
        }),
        ev('permission_resolved', {
          request_id: 'p1',
          decision: 'deny',
          reason,
          text,
        }),
      ]);
      expect(items).toMatchObject([{ kind: 'tool', denied: want }]);
    },
  );

  it('shows errors and interruptions', () => {
    const items = feed([
      ev('error', { text: 'Claude Code 未登录' }),
      ev('status', { status: 'interrupted', text: 'riftd 重启，任务被中断' }),
      ev('status', { status: 'idle' }),
    ]);
    expect(items).toMatchObject([
      { kind: 'error', text: 'Claude Code 未登录' },
      { kind: 'note', text: '已中断：riftd 重启，任务被中断' },
    ]);
  });
});

describe('forked', () => {
  it('marks where a fork left its source, counting the turns before it', () => {
    const events = [
      ev('user_message', { text: '一' }),
      ev('turn_done', { parent_tool_use_id: 'a1' }),
      ev('turn_done'),
      ev('user_message', { text: '二' }),
      ev('turn_done'),
      ev('forked', { text: '修登录' }),
    ];
    const note = { kind: 'note', text: '从「修登录」第 2 轮分叉' };
    expect(feed(events).at(-1)).toMatchObject(note);
    expect(conversation(events).at(-1)).toMatchObject(note);
  });

  it('uses the turn count the fork recorded even when older turns are not loaded', () => {
    const events = [
      ev('user_message', { text: '现在的窗口' }),
      ev('turn_done'),
      ev('forked', { text: '修登录', forked_turns: 5 }),
    ];
    const note = { kind: 'note', text: '从「修登录」第 5 轮分叉' };
    expect(feed(events).at(-1)).toMatchObject(note);
    expect(conversation(events).at(-1)).toMatchObject(note);
  });
});

describe('notice', () => {
  it('shows what riftd tells the user about the start as a note', () => {
    const text = 'old-notes 读不到，本次没有加载：来源已不存在';
    const events = [ev('notice', { text }), ev('user_message', { text: '一' })];
    const note = { kind: 'note', text };
    expect(feed(events)[0]).toMatchObject(note);
    expect(conversation(events)[0]).toMatchObject(note);
  });
});

describe('pendingRequests', () => {
  it('lists unanswered requests in order', () => {
    const p = pendingRequests([
      ev('permission_request', { request_id: 'a' }),
      ev('permission_request', { request_id: 'b' }),
      ev('permission_request', { request_id: 'c' }),
      ev('permission_resolved', { request_id: 'b' }),
      ev('status', { status: 'waiting' }),
    ]);
    expect(p.map((e) => e.request_id)).toEqual(['a', 'c']);
  });

  // riftd logs a request before settling it itself; only a task that waits has something to ask.
  it('leaves out a request until the task waits for an answer', () => {
    const first = ev('permission_request', { request_id: 'a' });
    expect(pendingRequests([first])).toEqual([]);
    const running = [ev('status', { status: 'running' }), first];
    expect(pendingRequests(running)).toEqual([]);
    const waiting = [...running, ev('status', { status: 'waiting' })];
    expect(pendingRequests(waiting)).toEqual([first]);
  });

  it('leaves out a request settled automatically while another one waits', () => {
    const p = pendingRequests([
      ev('permission_request', { request_id: 'a' }),
      ev('status', { status: 'waiting' }),
      ev('permission_request', { request_id: 'b', auto: true }),
      ev('permission_request', { request_id: 'c' }),
    ]);
    expect(p.map((e) => e.request_id)).toEqual(['a', 'c']);
  });
});

describe('approval card', () => {
  it('says in a list what a task waits for', () => {
    const ask = (tool: string) =>
      askText({ type: 'permission_request', tool } as Event);
    expect(ask('Bash')).toBe('想执行命令');
    expect(ask('AskUserQuestion')).toBe('有问题想问你');
    expect(ask('ExitPlanMode')).toBe('计划写好了，等你确认');
    expect(ask('EnterPlanMode')).toBe('想先出计划');
    // Not loaded yet.
    expect(askText(undefined)).toBe('等你处理');
  });

  const req = (tool: string, input: Record<string, unknown>) =>
    ({
      task_id: 't',
      seq: 1,
      ts: '',
      type: 'permission_request',
      tool,
      input,
    }) as const;

  it('names what the agent wants to touch', () => {
    expect([
      requestField('Bash'),
      requestDetail(req('Bash', { command: 'go test' }), '/w'),
    ]).toEqual(['命令', 'go test']);
    expect([
      requestField('Edit'),
      requestDetail(req('Edit', { file_path: '/w/a.go' }), '/w'),
    ]).toEqual(['文件', 'a.go']);
    expect([
      requestField('WebFetch'),
      requestDetail(req('WebFetch', { url: 'https://x' }), '/w'),
    ]).toEqual(['网址', 'https://x']);
    expect(requestField('mcp__x')).toBe('参数');
    expect(requestDetail(req('mcp__x', { a: 1 }), '/w')).toBe('{\n  "a": 1\n}');
    expect(
      requestDetail(
        req('rift_api', {
          what: '修改模型供应商',
          method: 'PUT',
          path: '/v1/providers/p_1',
          device: 'devbox',
          fields: ['models', 'name'],
        }),
        '/w',
      ),
    ).toBe(
      '修改模型供应商（设备：devbox）\nPUT /v1/providers/p_1\n涉及：models、name',
    );
    expect(
      requestDetail(
        req('rift_api', {
          what: '新增或操作任务',
          method: 'POST',
          path: '/v1/tasks',
          permission_mode: 'all',
          fields: ['prompt'],
          text: '跑测试',
        }),
        '/w',
      ),
    ).toBe('新增或操作任务\nPOST /v1/tasks\n权限档位：all\n跑测试');
    expect(
      requestDetail(
        req('mcp__rift__request_env', { name: 'TOKEN', note: '部署博客' }),
        '/w',
      ),
    ).toBe('TOKEN：部署博客');
  });

  it('heads the card with what the agent wants to do', () => {
    expect(
      [
        'Bash',
        'Write',
        'Edit',
        'MultiEdit',
        'NotebookEdit',
        'Read',
        'NotebookRead',
        'Glob',
        'Grep',
        'LS',
        'WebFetch',
        'WebSearch',
      ].map((t) => permissionTitle(t)),
    ).toEqual([
      '想执行命令',
      '想修改文件',
      '想修改文件',
      '想修改文件',
      '想修改文件',
      '想读取文件',
      '想读取文件',
      '想读取文件',
      '想读取文件',
      '想读取文件',
      '想访问网络',
      '想访问网络',
    ]);
    expect(permissionTitle('mcp__gh__search')).toBe('想使用 mcp__gh__search');
    expect(permissionTitle('rift_api')).toBe('想直接操作 Rift');
    expect(permissionTitle('mcp__rift__request_env')).toBe(
      'Agent 需要一个环境变量',
    );
  });

  it('says how a request was settled by someone else', () => {
    expect(resolvedText({ decision: 'allow', reason: 'user' })).toBe(
      '这个请求已经在别处批准了',
    );
    expect(resolvedText({ decision: 'deny', reason: 'user' })).toBe(
      '这个请求已经在别处拒绝了',
    );
    expect(resolvedText({ decision: 'allow', reason: 'auto' })).toBe(
      '这个请求已经自动批准了',
    );
    expect(resolvedText({ decision: 'deny', reason: 'interrupt' })).toBe(
      '任务已中断，这个请求已作废',
    );
    expect(resolvedText({ decision: 'deny', reason: 'expired' })).toBe(
      '这个请求已经过期作废了',
    );
    expect(resolvedText({ decision: 'deny', reason: 'cancelled' })).toBe(
      'Agent 撤回了这个请求',
    );
  });
});

describe('editDiff', () => {
  it('shows an edit as removed then added lines', () => {
    expect(editDiff('Edit', { old_string: 'a\nb', new_string: 'c' })).toEqual([
      { sign: '-', text: 'a' },
      { sign: '-', text: 'b' },
      { sign: '+', text: 'c' },
    ]);
  });

  it('covers every edit of a MultiEdit and a whole written file', () => {
    expect(
      editDiff('MultiEdit', {
        edits: [
          { old_string: 'x', new_string: 'y' },
          { old_string: 'p', new_string: 'q' },
        ],
      })?.map((l) => l.sign + l.text),
    ).toEqual(['-x', '+y', '-p', '+q']);
    expect(editDiff('Write', { content: 'hi' })).toEqual([
      { sign: '+', text: 'hi' },
    ]);
  });

  it('shows a notebook cell as written in full', () => {
    expect(
      editDiff('NotebookEdit', { new_source: 'print(1)\n' })?.map(
        (l) => l.sign + l.text,
      ),
    ).toEqual(['+print(1)', '+']);
  });

  it('has nothing for tools that do not edit', () => {
    expect(editDiff('Bash', { command: 'ls' })).toBeNull();
  });
});

describe('runText', () => {
  it.each([
    ['running', '运行中'],
    ['background', '后台运行中'],
    ['done', '已完成'],
    ['error', '出错'],
    ['stopped', '已终止'],
  ] as const)('%s', (state, want) => {
    expect(runText(state)).toBe(want);
    expect(isLive(state)).toBe(state === 'running' || state === 'background');
  });
});

describe('toolLabel', () => {
  it.each([
    ['Bash', { command: 'go test ./...' }, '运行 go test ./...'],
    ['Read', { file_path: '/w/internal/a.go' }, '读取 internal/a.go'],
    ['Edit', { file_path: '/other/a.go' }, '编辑 /other/a.go'],
    ['MultiEdit', { file_path: '/w/a.go', edits: [] }, '编辑 a.go'],
    ['NotebookEdit', { notebook_path: '/w/n.ipynb' }, '编辑 n.ipynb'],
    ['Write', { file_path: '/w/out/a.txt', content: 'x' }, '写入 out/a.txt'],
    ['NotebookRead', { notebook_path: '/w/n.ipynb' }, '读取 n.ipynb'],
    ['Glob', { pattern: '**/*.go' }, '搜索 **/*.go'],
    [
      'WebFetch',
      { url: 'https://example.com' },
      '打开网页 https://example.com',
    ],
    ['WebSearch', { query: 'rift' }, '搜索网页 rift'],
    ['Grep', { pattern: 'last_seq' }, '搜索 last_seq'],
    ['LS', {}, '列出 工作目录'],
    ['Bash', { command: 'cd a &&\n  make' }, '运行 cd a &&'],
    ['Skill', { skill: 'pdf' }, '使用技能 pdf'],
    ['Agent', { description: '查找入口' }, '子 agent · 查找入口'],
    ['Task', { description: '跑测试' }, '子 agent · 跑测试'],
    ['mcp__gh__search', { query: 'rift', path: 'x' }, 'mcp__gh__search rift'],
    [
      'mcp__rift__send_image',
      { path: 'out/chart.png', alt: '图' },
      '发送图片 out/chart.png',
    ],
    ['mcp__rift__send_image', { path: '/w/out/a.png' }, '发送图片 out/a.png'],
    ['mcp__rift__view_image', { image: 'rift-attachment://a_1' }, '查看图片'],
    [
      'Mystery',
      { n: 1, description: 'x'.repeat(100) },
      `Mystery ${'x'.repeat(60)}…`,
    ],
    ['Mystery', { n: 1 }, 'Mystery'],
  ])('%s', (tool, input, want) => {
    expect(toolLabel(tool, input, '/w')).toBe(want);
  });
});

describe('conversation', () => {
  const call = (
    id: string,
    tool: string,
    input: Record<string, unknown>,
    parent?: string,
  ) =>
    ev('tool_call', {
      tool,
      tool_use_id: id,
      input,
      parent_tool_use_id: parent,
    });
  const result = (id: string, text: string, parent?: string) =>
    ev('tool_result', { tool_use_id: id, text, parent_tool_use_id: parent });

  it('keeps the images a tool result returned', () => {
    const img = {
      id: 'a_1',
      name: 'image-1.png',
      mime: 'image/png',
      size: 9,
      kind: 'image' as const,
    };
    const b = conversation([
      call('u1', 'Read', { file_path: 'shot.png' }),
      ev('tool_result', {
        tool_use_id: 'u1',
        text: '截图',
        attachments: [img],
      }),
      call('u2', 'Bash', { command: 'ls' }),
      result('u2', 'a'),
    ]);
    expect(b).toMatchObject([
      {
        kind: 'steps',
        steps: [
          { id: 'u1', result: '截图', attachments: [img] },
          { id: 'u2', result: 'a' },
        ],
      },
    ]);
    const steps = b[0].kind === 'steps' ? b[0].steps : [];
    expect(steps[1].attachments).toBeUndefined();
    expect(
      feed([
        call('u1', 'Read', { file_path: 'shot.png' }),
        ev('tool_result', { tool_use_id: 'u1', attachments: [img] }),
      ]),
    ).toMatchObject([{ kind: 'tool', attachments: [img] }]);
  });

  it('shows questions and plans on their own with the answer or the note', () => {
    const b = conversation([
      call('u1', 'Bash', { command: 'ls' }),
      result('u1', 'a'),
      call('u2', 'AskUserQuestion', { questions: [] }),
      ev('permission_request', { request_id: 'r2', tool_use_id: 'u2' }),
      ev('permission_resolved', {
        request_id: 'r2',
        decision: 'allow',
        reason: 'user',
        answers: { '用哪种？': 'SQLite' },
      }),
      result('u2', 'User has answered'),
      call('u3', 'Bash', { command: 'make' }),
      call('u4', 'ExitPlanMode', { plan: '## 计划' }),
      ev('permission_request', { request_id: 'r4', tool_use_id: 'u4' }),
      ev('permission_resolved', {
        request_id: 'r4',
        decision: 'deny',
        reason: 'user',
        text: '加上回滚',
      }),
      ev('turn_done'),
    ]);
    const steps = b.map((x) => (x.kind === 'steps' ? x.steps : []));
    expect(steps.map((s) => s.map((x) => x.tool))).toEqual([
      ['Bash'],
      ['AskUserQuestion'],
      ['Bash'],
      ['ExitPlanMode'],
    ]);
    expect(steps[1][0].answers).toEqual({ '用哪种？': 'SQLite' });
    expect(steps[3][0].denied).toBe('你拒绝了');
    expect(steps[3][0].note).toBe('加上回滚');
    expect(toolLabel('AskUserQuestion', {}, '/w')).toBe('提问');
    expect(toolLabel('ExitPlanMode', {}, '/w')).toBe('计划');
  });

  it('shows entering plan mode as its own step', () => {
    const b = conversation([
      ev('user_message', { text: '做个登录' }),
      call('u1', 'Bash', { command: 'ls' }),
      call('u2', 'EnterPlanMode', {}),
      call('u3', 'Read', { file_path: '/w/a.go' }),
      ev('turn_done'),
    ]);
    const steps = b.map((x) => (x.kind === 'steps' ? x.steps : []));
    expect(steps.map((s) => s.map((x) => x.tool))).toEqual([
      [],
      ['Bash'],
      ['EnterPlanMode'],
      ['Read'],
    ]);
    expect(toolLabel('EnterPlanMode', {}, '/w')).toBe('进入计划模式');
  });

  it('folds consecutive steps between replies into one group', () => {
    const b = conversation([
      ev('user_message', { text: '检查一下' }),
      call('u1', 'Bash', { command: 'go vet' }),
      result('u1', 'ok'),
      call('u2', 'Bash', { command: 'go test' }),
      result('u2', 'ok'),
      call('u3', 'Read', { file_path: '/w/a.go' }),
      result('u3', 'package a'),
      ev('assistant_text', { text: '都通过了' }),
      call('u4', 'Grep', { pattern: 'x' }),
      result('u4', ''),
      ev('turn_done'),
    ]);
    expect(b.map((x) => x.kind)).toEqual(['user', 'steps', 'say', 'steps']);
    const g = b[1] as Extract<(typeof b)[number], { kind: 'steps' }>;
    expect(g.steps.map((s) => [s.tool, s.result, s.state])).toEqual([
      ['Bash', 'ok', 'done'],
      ['Bash', 'ok', 'done'],
      ['Read', 'package a', 'done'],
    ]);
    expect(stepsSummary(g.steps)).toBe('运行了 2 条命令，读取 1 个文件');
  });

  it('counts each kind of step', () => {
    const steps = conversation([
      call('a', 'Grep', { pattern: 'x' }),
      call('b', 'Edit', { file_path: 'a' }),
      call('c', 'Write', { file_path: 'b' }),
      call('d', 'WebFetch', { url: 'https://x' }),
      call('e', 'Skill', { skill: 'pdf' }),
      call('f', 'Bash', { command: 'ls' }),
    ]);
    const g = steps[0] as Extract<(typeof steps)[number], { kind: 'steps' }>;
    expect(stepsSummary(g.steps)).toBe(
      '运行了 1 条命令，搜索 1 次，编辑 1 处，写入 1 个文件，访问 1 次网页，使用 1 个技能',
    );
  });

  it('says of each step and thought whether it runs, failed or is over', () => {
    const rows = (events: Event[]) =>
      (conversation(events)[0] as StepGroup).rows.map(rowState);
    const events = [
      call('u1', 'Bash', { command: 'a' }),
      ev('tool_result', { tool_use_id: 'u1', text: '坏了', is_error: true }),
      ev('thinking', { text: '想' }),
      call('u2', 'Bash', { command: 'b' }),
    ];
    expect(rows(events)).toEqual(['error', 'over', 'live']);
    expect(rows([...events, ev('turn_done')])).toEqual([
      'error',
      'over',
      'over',
    ]);
    expect(
      rows([
        call('u1', 'Bash', { command: 'a' }),
        ev('thinking_delta', { text: '想' }),
      ])[1],
    ).toBe('live');
  });

  it.each([
    ['先看目录。再跑测试', '先看目录'],
    ['\n\n## **先看** `main.go`\n然后', '先看 main.go'],
    ['Check v1.2 first. Then run', 'Check v1.2 first'],
    ['- 还没说完', '还没说完'],
    ['', ''],
  ])('opens the thought %j with %j', (text, line) => {
    expect(thoughtLine(text)).toBe(line);
  });

  it('marks only the step still running; the turn ending stops it', () => {
    const events = [
      call('u1', 'Bash', { command: 'go vet' }),
      result('u1', 'ok'),
      call('u2', 'Bash', { command: 'go test' }),
    ];
    const live = conversation(events)[0] as Extract<
      ReturnType<typeof conversation>[number],
      { kind: 'steps' }
    >;
    expect(live.steps.map((s) => s.state)).toEqual(['done', 'running']);
    const ended = conversation([...events, ev('turn_done')])[0] as typeof live;
    expect(ended.steps.map((s) => s.state)).toEqual(['done', 'stopped']);
    const stopped = conversation([
      ...events,
      ev('status', { status: 'interrupted' }),
    ])[0] as typeof live;
    expect(stopped.steps.map((s) => s.state)).toEqual(['done', 'stopped']);
  });

  it('keeps denied steps visible and counts them', () => {
    const b = conversation([
      call('u1', 'Bash', { command: 'rm -rf build' }),
      ev('permission_request', { request_id: 'p1', tool_use_id: 'u1' }),
      ev('permission_resolved', {
        request_id: 'p1',
        decision: 'deny',
        reason: 'user',
      }),
      result('u1', '用户拒绝了', undefined),
      call('u2', 'Bash', { command: 'ls' }),
    ]);
    const g = b[0] as Extract<(typeof b)[number], { kind: 'steps' }>;
    expect(g.steps[0]).toMatchObject({ denied: '你拒绝了', state: 'done' });
    expect(g.steps[1].state).toBe('running');
    expect(stepsSummary(g.steps)).toBe('运行了 2 条命令，1 步被拒绝');
  });

  it('puts a sub-agent and everything it did into one card', () => {
    const b = conversation([
      ev('user_message', { text: '找入口' }),
      call('a1', 'Agent', { description: '查找入口', prompt: '…' }),
      call('s1', 'Bash', { command: 'ls cmd' }, 'a1'),
      result('s1', 'riftd', 'a1'),
      ev('text_delta', { text: '入口', parent_tool_use_id: 'a1' }),
      ev('assistant_text', {
        text: '入口在 cmd/riftd',
        parent_tool_use_id: 'a1',
      }),
      call('s2', 'Read', { file_path: '/w/cmd/riftd/main.go' }, 'a1'),
      result('s2', 'package main', 'a1'),
      call('s3', 'Grep', { pattern: 'main' }, 'a1'),
    ]);
    expect(b.map((x) => x.kind)).toEqual(['user', 'agent']);
    const card = b[1] as Extract<(typeof b)[number], { kind: 'agent' }>;
    expect(card).toMatchObject({
      description: '查找入口',
      state: 'running',
      steps: 3,
    });
    expect(card.items.map((x) => x.kind)).toEqual(['steps', 'say', 'steps']);
    expect(card.items[1]).toMatchObject({
      text: '入口在 cmd/riftd',
      streaming: false,
    });

    const done = conversation([
      call('a1', 'Task', { description: '跑测试' }),
      call('s1', 'Bash', { command: 'go test' }, 'a1'),
      result('s1', 'ok', 'a1'),
      result('a1', '全部通过'),
      ev('assistant_text', { text: '好了' }),
      call('u9', 'Bash', { command: 'ls' }),
      ev('turn_done'),
    ]);
    expect(done.map((x) => x.kind)).toEqual(['agent', 'say', 'steps']);
    expect(done[0]).toMatchObject({
      state: 'done',
      result: '全部通过',
      steps: 1,
    });
  });

  it('keeps the prompt the main agent gave a sub-agent', () => {
    const b = conversation([
      call('a1', 'Agent', {
        description: '查找入口',
        prompt: '找到 **riftd** 入口',
      }),
      call('a2', 'Task', { description: '跑测试' }),
    ]);
    expect(b[0]).toMatchObject({
      kind: 'agent',
      prompt: '找到 **riftd** 入口',
    });
    expect(b[1]).toMatchObject({ kind: 'agent', prompt: '' });
  });

  it('nests a sub-agent started by another sub-agent inside its card', () => {
    const b = conversation([
      call('a1', 'Agent', { description: '外层', prompt: '查' }),
      call('a2', 'Agent', { description: '内层', prompt: '细查' }, 'a1'),
      call('s1', 'Bash', { command: 'ls' }, 'a2'),
      result('s1', 'x', 'a2'),
      result('a2', '内层出错了', 'a1'),
      ev('assistant_text', { text: '外层结论', parent_tool_use_id: 'a1' }),
    ]);
    expect(b).toHaveLength(1);
    const outer = b[0] as Extract<(typeof b)[number], { kind: 'agent' }>;
    expect(outer.items.map((x) => x.kind)).toEqual(['agent', 'say']);
    expect(outer.steps).toBe(1);
    const inner = outer.items[0] as typeof outer;
    expect(inner).toMatchObject({
      description: '内层',
      prompt: '细查',
      state: 'done',
      result: '内层出错了',
      steps: 1,
    });
    expect(inner.items.map((x) => x.kind)).toEqual(['steps']);
  });

  it('stops a sub-agent card when the turn ends without its result', () => {
    const b = conversation([
      call('a1', 'Agent', { description: '查找入口' }),
      ev('status', { status: 'interrupted' }),
    ]);
    expect(b[0]).toMatchObject({ kind: 'agent', state: 'stopped' });
  });

  it('treats a result as finished only for steps not in the background', () => {
    const started = (id: string, background = false) =>
      ev('task_started', {
        tool_use_id: id,
        agent_task_id: `t_${id}`,
        background,
      });
    const b = conversation([
      call('u1', 'Bash', { command: 'sleep 30', run_in_background: true }),
      started('u1', true),
      result('u1', '已在后台运行'),
      call('u2', 'Bash', { command: 'go test' }),
      started('u2'),
      result('u2', 'ok'),
      call('u3', 'Bash', { command: 'make' }),
      started('u3'),
      ev('turn_done'),
    ]);
    const g = b[0] as Extract<(typeof b)[number], { kind: 'steps' }>;
    expect(g.steps.map((s) => [s.state, s.taskId])).toEqual([
      ['background', 't_u1'],
      ['done', 't_u2'],
      ['stopped', 't_u3'],
    ]);
  });

  it('remembers that a step or sub-agent ran in the background after it ends, and when it started', () => {
    const b = conversation([
      {
        ...call('u1', 'Bash', { command: 'sleep 30' }),
        ts: '2026-12-15T08:00:00Z',
      },
      ev('task_started', {
        tool_use_id: 'u1',
        agent_task_id: 'b1',
        background: true,
      }),
      ev('task_finished', { tool_use_id: 'u1', step_status: 'completed' }),
      call('u2', 'Bash', { command: 'ls' }),
      result('u2', 'ok'),
      call('a1', 'Agent', { description: '检查' }),
      ev('task_started', {
        tool_use_id: 'a1',
        agent_task_id: 'b2',
        background: true,
      }),
    ]);
    const g = b[0] as Extract<(typeof b)[number], { kind: 'steps' }>;
    expect(g.steps.map((s) => [s.state, s.background, s.startedAt])).toEqual([
      ['done', true, '2026-12-15T08:00:00Z'],
      ['done', undefined, undefined],
    ]);
    expect(b[1]).toMatchObject({
      kind: 'agent',
      state: 'background',
      background: true,
    });
  });

  it('moves a running step to the background when task_started says so again', () => {
    const b = conversation([
      call('u1', 'Bash', { command: 'sleep 30' }),
      ev('task_started', { tool_use_id: 'u1', agent_task_id: 'b1' }),
      result('u1', '已转到后台运行'),
      ev('task_started', {
        tool_use_id: 'u1',
        agent_task_id: 'b1',
        background: true,
      }),
      ev('turn_done'),
    ]);
    const g = b[0] as Extract<(typeof b)[number], { kind: 'steps' }>;
    expect(g.steps[0].state).toBe('background');
  });

  it('ends steps by task_finished: completed, failed or stopped', () => {
    const finished = (id: string, step_status: Event['step_status']) =>
      ev('task_finished', { tool_use_id: id, step_status, text: '摘要' });
    const events = [
      call('u1', 'Bash', { command: 'a', run_in_background: true }),
      ev('task_started', { tool_use_id: 'u1', background: true }),
      result('u1', '已在后台运行'),
      call('u2', 'Bash', { command: 'b', run_in_background: true }),
      ev('task_started', { tool_use_id: 'u2', background: true }),
      result('u2', '已在后台运行'),
      call('a1', 'Agent', { description: '后台检查' }),
      ev('task_started', { tool_use_id: 'a1', background: true }),
      result('a1', '已在后台启动'),
      ev('turn_done'),
    ];
    const before = conversation(events);
    expect((before[1] as AgentCard).state).toBe('background');
    const b = conversation([
      ...events,
      finished('u1', 'completed'),
      finished('u2', 'failed'),
      finished('a1', 'stopped'),
    ]);
    const g = b[0] as Extract<(typeof b)[number], { kind: 'steps' }>;
    expect(g.steps.map((s) => s.state)).toEqual(['done', 'error']);
    expect(b[1]).toMatchObject({ kind: 'agent', state: 'stopped' });
  });

  it('keeps a background sub-agent and its steps running after the turn ends', () => {
    const events = [
      call('a1', 'Agent', { description: '后台检查' }),
      ev('task_started', { tool_use_id: 'a1', background: true }),
      result('a1', '已在后台启动'),
      call('s1', 'Bash', { command: 'go test' }, 'a1'),
      ev('turn_done'),
      ev('status', { status: 'idle' }),
      call('s2', 'Read', { file_path: '/w/a.go' }, 'a1'),
    ];
    const card = conversation(events)[0] as AgentCard;
    expect(card.state).toBe('background');
    const inner = card.items[0] as Extract<Block, { kind: 'steps' }>;
    expect(inner.steps.map((s) => s.state)).toEqual(['running', 'running']);
    const after = conversation([
      ...events,
      ev('task_finished', { tool_use_id: 'a1', step_status: 'completed' }),
    ])[0] as AgentCard;
    expect(after.state).toBe('done');
    const steps = (after.items[0] as Extract<Block, { kind: 'steps' }>).steps;
    expect(steps.map((s) => s.state)).toEqual(['stopped', 'stopped']);
  });

  // Claude Code 2.1.327 starts a sub-agent in the background: the Agent call answers at once with a receipt
  // from launching it, and the sub-agent's conclusion arrives later with task_finished.
  const ack =
    'Async agent launched successfully. agentId: a1 (internal ID - do not mention to user)';

  it("shows a background sub-agent's conclusion, not the receipt from launching it", () => {
    const events = [
      call('a1', 'Agent', { description: '后台检查' }),
      ev('task_started', { tool_use_id: 'a1', background: true }),
      result('a1', ack),
    ];
    const running = conversation(events)[0] as AgentCard;
    expect(running.result).toBeUndefined();
    expect(running.state).toBe('background');
    const done = conversation([
      ...events,
      ev('task_finished', {
        tool_use_id: 'a1',
        step_status: 'completed',
        text: '入口在 cmd/riftd',
      }),
    ])[0] as AgentCard;
    expect(done).toMatchObject({ result: '入口在 cmd/riftd', state: 'done' });
  });

  it('drops the receipt when it arrives before task_started too', () => {
    const card = conversation([
      call('a1', 'Agent', { description: '后台检查' }),
      result('a1', ack),
      ev('task_started', { tool_use_id: 'a1', background: true }),
    ])[0] as AgentCard;
    expect(card.result).toBeUndefined();
  });

  it('keeps what a synchronous sub-agent handed back, and a receipt that is an error', () => {
    const sync = conversation([
      call('a1', 'Agent', { description: '检查' }),
      result('a1', '同步子 agent 的结论'),
    ])[0] as AgentCard;
    expect(sync).toMatchObject({
      result: '同步子 agent 的结论',
      state: 'done',
    });
    const failed = conversation([
      call('a2', 'Agent', { description: '检查' }),
      ev('task_started', { tool_use_id: 'a2', background: true }),
      ev('tool_result', {
        tool_use_id: 'a2',
        text: '没能启动',
        is_error: true,
      }),
    ])[0] as AgentCard;
    expect(failed).toMatchObject({ result: '没能启动', isError: true });
  });

  it('leaves the result empty when a background sub-agent ends without a message', () => {
    const card = conversation([
      call('a1', 'Agent', { description: '后台检查' }),
      ev('task_started', { tool_use_id: 'a1', background: true }),
      result('a1', ack),
      ev('task_finished', { tool_use_id: 'a1', step_status: 'stopped' }),
    ])[0] as AgentCard;
    expect(card).toMatchObject({ state: 'stopped' });
    expect(card.result).toBeUndefined();
  });

  it('streams replies and keeps notes like feed', () => {
    const b = conversation([
      ev('user_message', { text: '你好' }),
      ev('text_delta', { text: '收' }),
      ev('error', { text: '出错了' }),
    ]);
    expect(b).toMatchObject([
      { kind: 'user', text: '你好' },
      { kind: 'say', text: '收', streaming: true },
      { kind: 'error', text: '出错了' },
    ]);
  });

  it('builds a thought from its deltas and settles it on the whole text', () => {
    const think = (text: string, parent?: string) =>
      ev('thinking_delta', { text, parent_tool_use_id: parent });
    const live = conversation([
      ev('user_message', { text: '查一下' }),
      think('先看'),
      think('再改'),
    ]);
    expect(live[1]).toMatchObject({
      kind: 'think',
      text: '先看再改',
      streaming: true,
    });
    const done = conversation([
      think('先看'),
      ev('thinking', { text: '先看，再改' }),
      ev('text_delta', { text: '好' }),
    ]);
    expect(done).toMatchObject([
      { kind: 'think', text: '先看，再改', streaming: false },
      { kind: 'say', text: '好', streaming: true },
    ]);
  });

  it('closes a thought that ends without its whole text', () => {
    const cases: [string, Event[]][] = [
      ['reply', [ev('text_delta', { text: '好' })]],
      ['step', [call('u1', 'Bash', { command: 'ls' })]],
      ['turn end', [ev('turn_done')]],
      ['stop', [ev('status', { status: 'interrupted' })]],
    ];
    for (const [name, rest] of cases) {
      const b = conversation([ev('thinking_delta', { text: '想' }), ...rest]);
      const at = b[0].kind === 'steps' ? b[0].rows[0] : b[0];
      expect(at, name).toMatchObject({
        kind: 'think',
        text: '想',
        streaming: false,
      });
    }
  });

  it("keeps each stretch of thinking apart and puts a sub-agent's inside its card", () => {
    const b = conversation([
      ev('thinking', { text: '一' }),
      call('a1', 'Agent', { description: '查找入口' }),
      ev('thinking_delta', { text: '子', parent_tool_use_id: 'a1' }),
      ev('thinking', { text: '二' }),
    ]);
    expect(b.map((x) => x.kind)).toEqual(['think', 'agent', 'think']);
    expect((b[1] as AgentCard).items).toMatchObject([
      { kind: 'think', text: '子', streaming: true },
    ]);
  });

  // What models that think out loud send: a thought before nearly every step.
  const thoughtful = [
    ev('user_message', { text: '查一下' }),
    ev('thinking', { text: '先看' }),
    call('u1', 'Bash', { command: 'ls' }),
    result('u1', 'a'),
    ev('thinking', { text: '再看' }),
    call('u2', 'Skill', { skill: 'x' }),
    result('u2', 'b'),
    ev('thinking', { text: '够了' }),
  ];
  const groupOf = (b: Block) => b as StepGroup;

  it('folds thinking and the steps around it into one group, in order', () => {
    const b = conversation([
      ...thoughtful,
      ev('assistant_text', { text: '好' }),
    ]);
    expect(b.map((x) => x.kind)).toEqual(['user', 'steps', 'say']);
    const g = groupOf(b[1]);
    expect(g.rows.map((r) => (r.kind === 'think' ? r.text : r.id))).toEqual([
      '先看',
      'u1',
      '再看',
      'u2',
      '够了',
    ]);
    expect(g.steps.map((s) => s.id)).toEqual(['u1', 'u2']);
    expect(g.key).toBe(g.rows[0].key);
    expect(groupLine(g, '/w')).toBe(
      '运行了 1 条命令，使用 1 个技能，思考 3 次',
    );
  });

  it('says on that one line what the agent is doing now', () => {
    const line = (...more: Event[]) => {
      const b = conversation([...thoughtful, ...more]);
      return groupLine(groupOf(b[1]), '/w');
    };
    expect(line(ev('thinking_delta', { text: '还' }))).toBe('思考中');
    expect(line(call('u3', 'Bash', { command: 'pwd' }))).toBe('运行 pwd');
    expect(
      line(
        call('u3', 'Bash', { command: 'pwd' }),
        ev('status', { status: 'interrupted' }),
      ),
    ).toBe('运行了 2 条命令，使用 1 个技能，思考 3 次');
  });

  it('names a single step instead of counting it', () => {
    const one = [
      ev('thinking', { text: '看' }),
      call('u1', 'Bash', { command: 'ls' }),
      result('u1', 'a'),
    ];
    const g = groupOf(conversation(one)[0]);
    expect([groupLine(g, '/w'), loneStep(g)?.id]).toEqual(['运行 ls', 'u1']);
    const on = groupOf(
      conversation([...one, ev('thinking_delta', { text: '再' })])[0],
    );
    expect([groupLine(on, '/w'), loneStep(on)]).toEqual(['思考中', null]);
  });

  it('never folds a reply, a question, a plan or a sub-agent in', () => {
    const kinds = (...mid: Event[]) =>
      conversation([
        ...thoughtful,
        ...mid,
        ev('thinking', { text: '接着' }),
        call('u9', 'Bash', { command: 'ls' }),
      ]).map((b) => (b.kind === 'steps' ? b.rows.length : b.kind));
    expect(kinds(ev('assistant_text', { text: '说一句' }))).toEqual([
      'user',
      5,
      'say',
      2,
    ]);
    expect(kinds(call('q', 'AskUserQuestion', {}))).toEqual(['user', 5, 1, 2]);
    expect(kinds(call('a', 'Agent', {}))).toEqual(['user', 5, 'agent', 2]);
    // The thought before a question stays apart from it: the question must not be hidden in a fold.
    expect(
      conversation([
        ev('thinking', { text: '问' }),
        call('q', 'AskUserQuestion', {}),
      ]).map((b) => b.kind),
    ).toEqual(['think', 'steps']);
  });
});

describe('awaitingReply', () => {
  const tail = (events: Event[], status: Task['status'] = 'running') =>
    awaitingReply(conversation(events), status);
  it('says the agent is working on its answer only when nothing else shows it', () => {
    const cases: [string, Event[], Task['status'], boolean][] = [
      ['just sent', [ev('user_message', { text: '你好' })], 'running', true],
      [
        'between steps',
        [
          ev('tool_call', { tool: 'Bash', tool_use_id: 'u1' }),
          ev('tool_result', { tool_use_id: 'u1', text: 'ok' }),
        ],
        'running',
        true,
      ],
      ['after a thought', [ev('thinking', { text: '想' })], 'running', true],
      [
        'thinking streaming after a step',
        [
          ev('tool_call', { tool: 'Bash', tool_use_id: 'u1' }),
          ev('tool_result', { tool_use_id: 'u1', text: 'ok' }),
          ev('thinking_delta', { text: '想' }),
        ],
        'running',
        false,
      ],
      ['reply streaming', [ev('text_delta', { text: '好' })], 'running', false],
      [
        'thinking streaming',
        [ev('thinking_delta', { text: '想' })],
        'running',
        false,
      ],
      [
        'step running',
        [ev('tool_call', { tool: 'Bash', tool_use_id: 'u1' })],
        'running',
        false,
      ],
      [
        'sub-agent running',
        [ev('tool_call', { tool: 'Agent', tool_use_id: 'a1' })],
        'running',
        false,
      ],
      ['init script running', [ev('init_script_start')], 'running', false],
      [
        'init script done',
        [ev('init_script_start'), ev('init_script_done')],
        'running',
        true,
      ],
      [
        'waiting for approval',
        [ev('user_message', { text: '你好' })],
        'waiting',
        false,
      ],
      ['stopped', [ev('user_message', { text: '你好' })], 'idle', false],
    ];
    for (const [name, events, status, want] of cases)
      expect(tail(events, status), name).toBe(want);
  });
});

describe('dirName', () => {
  it.each([
    ['/Users/me/rift', 'rift'],
    ['/Users/me/rift/', 'rift'],
    ['C:\\code\\web', 'web'],
    ['/', '/'],
    ['', '未知目录'],
  ])('%s -> %s', (path, want) => {
    expect(dirName(path)).toBe(want);
  });
});
