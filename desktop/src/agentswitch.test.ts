import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import type { AgentHost } from '../../shared/agentchoice';
import type { ModelPick, PickPlace } from '../../shared/agentpick';
import {
  lastSwitch,
  others,
  outside,
  speakers,
  speakerAt,
  switchesIn,
  type Way,
  wayTo,
} from '../../shared/agentswitch';
import { rewindTargets } from '../../shared/rewind';
import { conversation, feed } from '../../shared/state';
import type {
  AgentAct,
  AgentCard,
  AgentKind,
  Category,
  Event,
  Info,
  ProvidersView,
  Task,
} from '../../shared/types';
import { talkIn } from '../../shared/wholechat';

const all: AgentAct[] = [
  'command',
  'write',
  'write_temp',
  'read_outside',
  'web',
  'mcp',
];
const claude: AgentCard = {
  name: 'Claude Code',
  company: 'Anthropic',
  opens_files: true,
  keeps_keys: true,
  rewinds: true,
  forks: true,
  asks: { ask: all, auto: all },
};
const agy: AgentCard = {
  name: 'Antigravity',
  company: 'Google',
  opens_files: true,
  keeps_keys: true,
  asks: {
    ask: ['command', 'write', 'read_outside', 'mcp'],
    auto: ['command', 'write', 'read_outside', 'mcp'],
  },
};

const host = (over: Partial<AgentCard> | null = {}, info: object = {}) =>
  ({
    id: '',
    name: '同执行设备',
    info: {
      switches_agent: true,
      agents: [
        { kind: 'claude-code', installed: true, logged_in: true, card: claude },
        {
          kind: 'agy',
          installed: true,
          logged_in: true,
          ...(over && { card: { ...agy, ...over } }),
          ...info,
        },
      ],
    } as unknown as Info,
  }) as AgentHost;

const providers = {
  providers: [
    ['p_glm', '智谱', 'https://open.example.cn/api'],
    ['p_glm2', '智谱二', 'https://open.example.cn/v2'],
    ['p_ds', '深度', 'https://api.ds.example'],
    ['p_local', '本地', 'http://127.0.0.1:11434', 'local_model'],
    ['p_gate', '网关', 'http://localhost:8080/v1', 'api_anthropic'],
  ].map(([id, name, base_url, kind]) => ({
    provider: { id, name, base_url, kind, models: [] },
  })),
} as unknown as ProvidersView;

const place = (h = host()): PickPlace => ({
  execName: '客厅电脑',
  hosts: [h],
  providers,
  web: false,
});

const task = (over: Partial<Task> = {}) =>
  ({
    agent: 'claude-code',
    status: 'idle',
    permission_mode: 'auto',
    model: 'opus',
    ...over,
  }) as Task;

const pick = (over: Partial<ModelPick>): ModelPick => ({
  agent: 'claude-code',
  host: '',
  provider_id: '',
  model: 'm',
  effort: '',
  ...over,
});
const other = pick({ agent: 'agy' });

const says = (w: Way) =>
  w.go === 'ask'
    ? w.facts.map((f) => (f.strong ?? '') + f.text)
    : w.go === 'no'
      ? [w.title, w.note]
      : [];

describe('wayTo another agent', () => {
  it('says who gets the conversation, what stays and what changes', () => {
    const w = wayTo(task(), other, place());
    expect(w).toMatchObject({
      go: 'ask',
      title: '换成 Antigravity 接着做？',
      agent: true,
    });
    expect(says(w)).toEqual([
      '前面的对话会发给 Google，包括你贴过的内容',
      '对话、改过的文件、权限档位都留着',
      '临时同意过的命令会重新问你',
      '它在临时文件夹里写文件、联网搜索前不会先问你',
      '用 Antigravity 时不能回退和分叉',
    ]);
  });

  it('names what is less careful only where it matters', () => {
    const open = says(
      wayTo(task({ permission_mode: 'all' }), other, place()),
    ).join();
    expect(open).not.toContain('不会先问你');
    const back = wayTo(task({ agent: 'agy' as AgentKind }), pick({}), place());
    expect(says(back).join()).not.toMatch(/不会先问你|不能/);
    expect(says(back)[0]).toBe('前面的对话会发给 Anthropic，包括你贴过的内容');
  });

  // Decision 0265: a login may be set to go elsewhere than to its maker.
  it('names who really gets it when the login goes elsewhere, or says that nobody knows', () => {
    const at = (sends_to: { to?: string }) => {
      const h = host();
      h.info!.agents![0].sends_to = sends_to;
      return h;
    };
    const back = (h: AgentHost) =>
      says(wayTo(task({ agent: 'agy' as AgentKind }), pick({}), place(h)))[0];
    expect(back(at({ to: 'gw.example.com:8443' }))).toBe(
      '前面的对话会发给 gw.example.com:8443，包括你贴过的内容',
    );
    expect(back(at({}))).toBe(
      '不知道内容会发给谁，前面的对话和你贴过的内容都会发过去',
    );
    // Going on with a provider at the very same server tells nobody new.
    expect(
      says(
        wayTo(
          task(),
          pick({ agent: 'agy' as AgentKind, provider_id: 'p_glm' }),
          place(at({ to: 'open.example.cn:443' })),
        ),
      )[0],
    ).toBe('对话、改过的文件、权限档位都留着');
  });

  it('says that a program on the device passes it on, and that only that knows to whom', () => {
    const back = (to: string) => {
      const h = host();
      h.info!.agents![0].sends_to = { to };
      return says(
        wayTo(task({ agent: 'agy' as AgentKind }), pick({}), place(h)),
      )[0];
    };
    for (const at of ['127.0.0.1:8080', 'localhost:8080', '[::1]:8080'])
      expect(back(at)).toBe(
        `前面的对话会交给同一台设备上的转发程序（${at}），最后发给谁 Rift 不知道，包括你贴过的内容`,
      );
    // A name that only looks like it is somebody else.
    expect(back('localhost.example.com')).toBe(
      '前面的对话会发给 localhost.example.com，包括你贴过的内容',
    );
    const by = (provider_id: string) =>
      says(
        wayTo(
          task(),
          pick({ agent: 'agy' as AgentKind, provider_id }),
          place(),
        ),
      )[0];
    expect(by('p_gate')).toBe(
      '前面的对话会交给同一台设备上的转发程序（localhost:8080），最后发给谁 Rift 不知道，包括你贴过的内容',
    );
    // A model that runs there does keep it there.
    expect(by('p_local')).toBe('前面的对话留在那台设备上，不发到外面');
  });

  it('takes what a card leaves out as the careful answer', () => {
    const p = (over: Partial<AgentCard> | null) =>
      wayTo(task(), other, place(host(over)));
    expect(says(p(null))[0]).toBe('不能中途换成它');
    expect(says(p({ keeps_keys: undefined }))[0]).toBe('不能中途换成它');
    expect(says(p({ asks: undefined }))[0]).toBe(
      'Antigravity 做事前不会先问你',
    );
    expect(says(p({ company: undefined }))[0]).toBe(
      '不知道内容会发给谁，前面的对话和你贴过的内容都会发过去',
    );
    expect(says(p({ opens_files: undefined })).join()).toContain(
      '只带得过去要点和最近几段',
    );
    expect(
      says(
        p({
          name: '只会聊',
          talks_only: true,
          keeps_keys: undefined,
          asks: undefined,
        }),
      ).join(),
    ).toContain('它只能聊，不能改文件和运行命令');
  });

  it.each<[string, Partial<Task>, AgentHost, string, string | undefined]>([
    ['answers', { status: 'running' }, host(), 'Claude Code 正在回答', 'stop'],
    ['waits', { status: 'waiting' }, host(), '有一件事在等你批准', 'answer'],
    [
      'left something running',
      { background_running: 2 },
      host(),
      '后台还有 2 个命令在跑',
      'background',
    ],
    [
      'has no login there',
      {},
      host({}, { logged_in: false }),
      '这台设备上还没登录 Antigravity',
      'login',
    ],
    [
      'is shared',
      { created_by: 'u' },
      host(),
      '分享来的任务不能中途换',
      undefined,
    ],
    ['is a boss', { role: 'boss' }, host(), '总管不能中途换 Agent', undefined],
    [
      'is on an old device',
      {},
      { ...host(), info: { agents: [] } as unknown as Info },
      '「客厅电脑」上的 Rift 要先更新',
      undefined,
    ],
  ])('is refused where the task %s', (_n, over, h, title, act) => {
    const w = wayTo(task(over), other, place(h));
    expect(w).toMatchObject({ go: 'no', title });
    expect(w.go === 'no' && w.act).toBe(act);
  });

  it('can be done where the task broke down or was stopped', () => {
    for (const status of ['error', 'interrupted'] as const)
      expect(wayTo(task({ status }), other, place()).go).toBe('ask');
    expect(others(task(), place())).toEqual(['agy']);
    expect(others(task({ role: 'boss' }), place())).toEqual([]);
    expect(others(task(), place(host(null)))).toEqual([]);
  });

  it('knows no agent by name', () => {
    const text = ['agentswitch', 'recipient']
      .map((f) =>
        readFileSync(new URL(`../../shared/${f}.ts`, import.meta.url), 'utf8'),
      )
      .join('');
    expect(text).not.toMatch(/claude|agy|antigravity|google|anthropic/i);
  });
});

// Decision 0268: what a boss may not use comes before everything else that is said.
describe('wayTo where a boss is held to some models', () => {
  const limits = (...sources: string[]) =>
    [
      {
        id: 'work',
        ways: { name: '小北' },
        models: { on: true, sources: sources.map((source) => ({ source })) },
      },
    ] as unknown as Category[];
  const its = task({ kept_by: ['work'], provider_id: 'p_ds', model: 'd' });
  const LOGIN = 'login:agy';

  it('refuses what is outside, and leads to the limit', () => {
    const w = wayTo(
      { ...its, status: 'running' },
      other,
      place(),
      limits('login:claude-code'),
    );
    expect(w).toMatchObject({
      go: 'no',
      title: '不在小北的名单里',
      category: 'work',
    });
    expect(outside(w)).toBe('不在小北的名单里');
    expect(outside(wayTo(its, other, place(), []))).toBeUndefined();
  });

  it('lets a task whose own model is outside leave it', () => {
    expect(wayTo(its, other, place(), limits(LOGIN)).go).toBe('ask');
    expect(
      wayTo(its, pick({ provider_id: 'p_ds' }), place(), limits(LOGIN)).go,
    ).toBe('no');
  });

  it('offers no agent all of whose models are outside', () => {
    expect(others(its, place(), limits(LOGIN))).toEqual(['agy']);
    expect(others(its, place(), limits('provider:p_ds'))).toEqual([]);
    // One that a provider within the limit can answer for is there.
    const back = task({ agent: 'agy' as AgentKind, kept_by: ['work'] });
    const full = place();
    full.providers = {
      providers: full.providers!.providers.map((v) => ({
        provider: { ...v.provider, models: [{ id: 'm' }] },
        self: { ready: true },
        devices: [],
      })),
    } as unknown as ProvidersView;
    expect(others(back, full, limits('provider:p_ds'))).toEqual([
      'claude-code',
    ]);
  });
});

describe('wayTo with the same agent', () => {
  const glm = task({ provider_id: 'p_glm', model: 'g' });

  it('takes another model at once', () => {
    expect(wayTo(task(), pick({}), place()).go).toBe('now');
    expect(
      wayTo(glm, pick({ provider_id: 'p_glm', model: 'x' }), place()).go,
    ).toBe('now');
  });

  it('says who gets the conversation before another provider does, also while it works', () => {
    const w = wayTo(
      { ...glm, status: 'running' },
      pick({ provider_id: 'p_ds' }),
      place(),
    );
    expect(w).toMatchObject({
      go: 'ask',
      title: '换成「深度」？',
      agent: false,
    });
    expect(says(w)).toEqual([
      '前面的对话会发给「深度」（api.ds.example），包括你贴过的内容',
    ]);
  });

  it('says nothing where it stays with the same company or on the device', () => {
    expect(wayTo(glm, pick({ provider_id: 'p_glm2' }), place()).go).toBe('now');
    expect(wayTo(glm, pick({ provider_id: 'p_local' }), place()).go).toBe(
      'now',
    );
    expect(wayTo(glm, pick({ provider_id: 'p_gate' }), place()).go).toBe('now');
  });

  it.each<[string, Task, ModelPick, string]>([
    [
      'other device',
      task(),
      pick({ host: 'd_2' }),
      '换到别的设备上的账号，要新开任务',
    ],
    [
      'login to provider',
      task(),
      pick({ provider_id: 'p_ds' }),
      '登录的账号和模型供应商之间切换，要新开任务',
    ],
    [
      'provider to login',
      glm,
      pick({}),
      '登录的账号和模型供应商之间切换，要新开任务',
    ],
    ['default model', task(), pick({ model: '' }), '对话中不能换回默认模型'],
  ])('refuses %s', (_n, t, p, note) => {
    expect(wayTo(t, p, place())).toEqual({ go: 'no', note });
  });
});

const rec = (agent: string, name: string) => ({
  agent: agent as AgentKind,
  name,
  session_id: 's',
});
const A = rec('claude-code', 'Claude Code');
const B = rec('agy', 'Antigravity');
let n = 0;
const ev = (e: Partial<Event>): Event =>
  ({ task_id: 't', seq: ++n, ts: '2026-12-30T04:05:06Z', ...e }) as Event;
const to = (from: typeof A, next: typeof A) =>
  ev({
    type: 'notice',
    text: `从这里起由 ${next.name} 接着做`,
    switched: { from, to: next },
  });

describe('a conversation another agent went on with', () => {
  const file = {
    id: 'h_1',
    name: '交接内容.md',
    mime: '',
    size: 1,
    kind: 'file',
  };
  const events = () => {
    n = 0;
    return [
      ev({ type: 'user_message', text: '一' }),
      ev({ type: 'assistant_text', text: '甲说' }),
      ev({ type: 'turn_done', agent_msg_id: 'm' }),
      to(A, B),
      ev({ type: 'user_message', text: '二', handover: [file as never] }),
      ev({ type: 'assistant_text', text: '乙说' }),
      ev({ type: 'turn_done' }),
      ev({ type: 'user_message', text: '三' }),
    ];
  };

  it('has a line where that was, with what was handed over', () => {
    for (const items of [conversation(events()), feed(events())])
      expect(items.filter((b) => b.kind === 'switched')).toEqual([
        { kind: 'switched', key: '4', from: A, to: B, handover: [file] },
      ]);
  });

  it('names whoever said it', () => {
    const who = speakers(events(), 'Antigravity');
    expect([speakerAt(who, 3), speakerAt(who, 7)]).toEqual([
      'Claude Code',
      'Antigravity',
    ]);
    expect(speakers([ev({ type: 'user_message' })], '小北')).toBe('小北');
    expect(talkIn(events(), 'Antigravity').map((s) => s.by)).toEqual([
      '用户',
      'Claude Code',
      '用户',
      'Antigravity',
      '用户',
    ]);
  });

  it('leads back no further than the message after the first since', () => {
    expect([...rewindTargets(events())]).toEqual(['8']);
    expect(lastSwitch(events())).toBe(4);
  });

  it('shows one line for switches nothing was said between, and none when they lead back', () => {
    n = 0;
    const C = rec('third', '第三家');
    const first = ev({ type: 'user_message', text: '一' });
    expect(switchesIn([first, to(A, B), to(B, C)])).toEqual([
      { key: '3', from: A, to: C },
    ]);
    expect(switchesIn([first, to(A, B), to(B, A)])).toEqual([]);
    const again = switchesIn([
      first,
      to(A, B),
      to(B, A),
      to(A, B),
      ev({ type: 'user_message' }),
      to(B, A),
    ]);
    expect(again.map((s) => s.to.name)).toEqual(['Antigravity', 'Claude Code']);
  });
});
