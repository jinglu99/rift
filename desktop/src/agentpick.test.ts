import { describe, expect, it } from 'vitest';
import type { AgentHost } from '../../shared/agentchoice';
import {
  type ModelPick,
  type PickPlace,
  initialPick,
  groupShown,
  isHidden,
  prefsForm,
  prefsGroups,
  withGroupHidden,
  withHidden,
  menuGroups,
  pickAvailability,
  pickLabel,
  pickTaskFields,
  taskPick,
  taskSwitch,
} from '../../shared/agentpick';
import type {
  AgentPrefs,
  Info,
  ModelProtocol,
  ProvidersView,
  Task,
} from '../../shared/types';

const info = (name: string, agents: Info['agents']): Info =>
  ({ device_id: name, name, agents }) as unknown as Info;

const claude = (models: string[], logged_in = true) => ({
  kind: 'claude-code' as const,
  installed: true,
  logged_in,
  models: models.map((id) => ({ id, name: id.toUpperCase() })),
});

const exec: AgentHost = {
  id: '',
  name: '同执行设备',
  info: info('这台电脑', [
    claude(['opus', 'sonnet', 'haiku']),
    { kind: 'agy', installed: true, logged_in: true, models: [{ id: 'g' }] },
  ]),
};
const astra: AgentHost = {
  id: 'd_astra',
  name: 'Astra',
  info: info('Astra', [claude(['opus', 'sonnet'])]),
};

const providers: ProvidersView = {
  synced: true,
  providers: [
    {
      provider: {
        id: 'p_api',
        kind: 'api_anthropic',
        name: '公司 API',
        base_url: 'https://x',
        models: [{ id: 'm1' }, { id: 'm2' }],
        home_device_id: 'd',
        revision: 1,
        key_revision: 1,
      },
      has_key: true,
      self: { device_id: 'd', mode: 'direct', explicit: false, ready: true },
      devices: [],
    },
    {
      provider: {
        id: 'p_off',
        kind: 'local_model',
        name: '本地 Ollama',
        base_url: 'http://127.0.0.1',
        models: [{ id: 'llama' }],
        home_device_id: 'd',
        revision: 1,
        key_revision: 0,
      },
      has_key: false,
      self: {
        device_id: 'd',
        mode: 'off',
        explicit: true,
        ready: false,
        reason: '这台设备上关掉了',
      },
      devices: [],
    },
  ],
};

const place: PickPlace = {
  execName: '这台电脑',
  hosts: [exec, astra],
  providers,
  web: false,
};

const pick = (over: Partial<ModelPick>): ModelPick => ({
  agent: 'claude-code',
  host: '',
  provider_id: '',
  model: 'sonnet',
  effort: '',
  ...over,
});

const prefs = (over: Partial<AgentPrefs>): AgentPrefs => ({
  agent: 'claude-code',
  default_provider_id: '',
  default_model: '',
  default_effort: '',
  hidden_models: [],
  revision: 1,
  ...over,
});

// Decision 0265: the menu never lets a login pass for its maker's when the device says otherwise.
describe('who a login sends conversations to', () => {
  const host = (sends_to?: { to?: string }): AgentHost => ({
    ...exec,
    info: info('这台电脑', [{ ...claude(['opus']), sends_to }]),
  });
  const titles = (h: AgentHost) =>
    menuGroups(
      'claude-code',
      { execName: '这台电脑', hosts: [h], providers: null, web: false },
      undefined,
      null,
    ).map((g) => g.title);

  it('names the place, or says it is not known', () => {
    expect(titles(host({ to: 'gw.example.com' }))).toEqual([
      '这台电脑上登录的账号（内容发给 gw.example.com）',
    ]);
    expect(titles(host({}))).toEqual([
      '这台电脑上登录的账号（不知道内容会发给谁）',
    ]);
    expect(
      prefsGroups('claude-code', host({ to: 'Amazon Bedrock' }).info, null)[0]
        .title,
    ).toBe('设备上登录的账号（内容发给 Amazon Bedrock）');
  });

  it('adds nothing for the maker, an older device or another agent', () => {
    expect(titles(host())).toEqual(['这台电脑上登录的账号']);
    expect(prefsGroups('agy', host({ to: 'x' }).info, null)[0].title).toBe(
      '设备上登录的账号',
    );
  });
});

describe('menuGroups', () => {
  it('groups Claude Code models by quota: this device, other devices folded, then providers', () => {
    const g = menuGroups('claude-code', place, undefined, pick({}));
    expect(g.map((x) => [x.title, x.collapsed, x.usable.ok])).toEqual([
      ['这台电脑上登录的账号', false, true],
      ['Astra 上登录的账号', true, true],
      ['公司 API', false, true],
      ['本地 Ollama', false, false],
    ]);
    expect(g[0].models.map((m) => m.label)).toEqual([
      'OPUS',
      'SONNET',
      'HAIKU',
    ]);
    expect(g[3].usable.note).toBe('这台设备上关掉了');
  });

  it('leaves out a provider that does not speak what Claude Code does', () => {
    const [api] = providers.providers;
    const as = (protocols: ModelProtocol[]): ProvidersView => ({
      synced: true,
      providers: [{ ...api, provider: { ...api.provider, protocols } }],
    });
    const offered = (list: ProvidersView) => [
      menuGroups(
        'claude-code',
        { ...place, providers: list },
        undefined,
        null,
      ).some((g) => g.provider_id === 'p_api'),
      prefsGroups('claude-code', null, list).some(
        (g) => g.provider_id === 'p_api',
      ),
    ];
    expect(offered(as(['openai_responses']))).toEqual([false, false]);
    expect(offered(as(['openai_responses', 'anthropic']))).toEqual([
      true,
      true,
    ]);
    expect(offered(as([]))).toEqual([true, true]);
  });

  it("leaves out another device's private provider, unless a task is on it", () => {
    const off = providers.providers[1];
    const closed: PickPlace = {
      ...place,
      providers: {
        synced: true,
        providers: [
          { ...off, provider: { ...off.provider, sharing: 'private' } },
        ],
      },
    };
    const ids = (current: ModelPick | null) =>
      menuGroups('claude-code', closed, undefined, current).map(
        (x) => x.provider_id,
      );
    expect(ids(null)).not.toContain('p_off');
    expect(ids(pick({ provider_id: 'p_off', model: 'llama' }))).toContain(
      'p_off',
    );
  });

  it('opens the group the current pick is in', () => {
    const g = menuGroups(
      'claude-code',
      place,
      undefined,
      pick({ host: 'd_astra' }),
    );
    expect(g[1].collapsed).toBe(false);
  });

  it('gives agy only the execution device and no providers', () => {
    const g = menuGroups('agy', place, undefined, null);
    expect(g.map((x) => x.title)).toEqual(['这台电脑上登录的账号']);
    expect(g[0].models.map((m) => m.id)).toEqual(['g']);
  });

  it('leaves hidden models out but keeps the current and the default', () => {
    const p = prefs({
      default_model: 'haiku',
      hidden_models: [
        { provider_id: '', model: 'opus' },
        { provider_id: '', model: 'haiku' },
        { provider_id: '', model: 'sonnet' },
        { provider_id: 'p_api', model: 'm1' },
      ],
    });
    const g = menuGroups('claude-code', place, p, pick({ model: 'sonnet' }));
    expect(g[0].models.map((m) => m.id)).toEqual(['sonnet', 'haiku']);
    // Hidden under the login quota hides it on every device.
    expect(g[1].models.map((m) => m.id)).toEqual(['sonnet']);
    expect(g[2].models.map((m) => m.id)).toEqual(['m2']);
  });

  it('drops a group whose every model is hidden', () => {
    const p = prefs({
      hidden_models: [{ provider_id: 'p_off', model: 'llama' }],
    });
    const g = menuGroups('claude-code', place, p, pick({}));
    expect(g.map((x) => x.title)).not.toContain('本地 Ollama');
  });

  it('offers the default model when a device lists none', () => {
    const bare: PickPlace = {
      ...place,
      hosts: [{ id: '', name: '', info: null }],
    };
    const g = menuGroups('claude-code', bare, undefined, null);
    expect(g[0].models).toEqual([{ id: '', label: '默认模型' }]);
  });
});

describe('pickAvailability', () => {
  it.each<[string, ModelPick, boolean, string]>([
    ['own login', pick({}), true, ''],
    ['other device', pick({ host: 'd_astra' }), true, ''],
    ['device gone offline', pick({ host: 'd_gone' }), false, '那台设备不在线'],
    ['provider ready', pick({ provider_id: 'p_api', model: 'm1' }), true, ''],
    [
      'provider off here',
      pick({ provider_id: 'p_off' }),
      false,
      '这台设备上关掉了',
    ],
    ['provider deleted', pick({ provider_id: 'p_x' }), false, '供应商已删除'],
    [
      'agy elsewhere',
      pick({ agent: 'agy', host: 'd_astra' }),
      false,
      'agy 跨设备暂不支持',
    ],
  ])('%s', (_n, p, ok, note) => {
    expect(pickAvailability(p, place)).toEqual({ ok, note });
  });

  it('cannot tell about providers when it cannot read them', () => {
    const r = pickAvailability(pick({ provider_id: 'p_api' }), {
      ...place,
      providers: null,
      web: true,
    });
    expect(r.ok).toBe(false);
  });
});

describe('initialPick', () => {
  it('keeps the last pick when it still works', () => {
    const last = pick({ host: 'd_astra', effort: 'high' });
    expect(initialPick(last, [], place)).toEqual({ pick: last, notice: '' });
  });

  it('falls back to the agent default and says so', () => {
    const last = pick({ provider_id: 'p_x', model: 'm9' });
    const r = initialPick(
      last,
      [prefs({ default_model: 'opus', default_effort: 'max' })],
      place,
    );
    expect(r.pick).toEqual(pick({ model: 'opus', effort: 'max' }));
    expect(r.notice).toBe(
      '上次用的「Claude Code · m9 · 模型供应商」现在用不了：供应商已删除；已换成「Claude Code · OPUS」',
    );
  });

  it('does not pick anything else when the default cannot run either', () => {
    const last = pick({ provider_id: 'p_x' });
    const r = initialPick(
      last,
      [prefs({ default_provider_id: 'p_off', default_model: 'llama' })],
      place,
    );
    expect(r.pick).toBeNull();
    expect(r.notice).toContain('这台设备上关掉了');
  });

  it('starts from the default when nothing was picked before', () => {
    expect(initialPick(null, [], place).pick).toEqual(pick({ model: '' }));
    const agy = initialPick(
      null,
      [prefs({ agent: 'agy', default_model: 'g' })],
      place,
      'agy',
    );
    expect(agy.pick).toEqual(pick({ agent: 'agy', model: 'g' }));
  });
});

describe('pickTaskFields and pickLabel', () => {
  it.each<[ModelPick, Record<string, unknown>, string]>([
    [
      pick({ effort: 'high' }),
      { agent: 'claude-code', model: 'sonnet', effort: 'high' },
      'Claude Code · SONNET',
    ],
    [
      pick({ host: 'd_astra' }),
      { agent: 'claude-code', model: 'sonnet', agent_device_id: 'd_astra' },
      'Claude Code · SONNET · Astra',
    ],
    [
      pick({ provider_id: 'p_api', model: 'm1' }),
      { agent: 'claude-code', provider_id: 'p_api', model: 'm1' },
      'Claude Code · m1 · 公司 API',
    ],
    [
      pick({ agent: 'agy', model: 'g', effort: 'high' }),
      { agent: 'agy', model: 'g' },
      'Antigravity · g',
    ],
    [pick({ model: '' }), { agent: 'claude-code' }, 'Claude Code · 默认模型'],
  ])('%j', (p, fields, label) => {
    expect(pickTaskFields(p)).toEqual(fields);
    expect(pickLabel(p, place)).toBe(label);
  });
});

describe('task page', () => {
  const task = {
    agent: 'claude-code',
    provider_id: '',
    agent_device_id: '',
    model: 'opus',
    effort: 'low',
  } as Task;

  it('reads the task back as a pick', () => {
    expect(taskPick(task)).toEqual(pick({ model: 'opus', effort: 'low' }));
  });

  it.each<[string, ModelPick, boolean, string]>([
    ['same quota', pick({ model: 'haiku' }), true, ''],
    [
      'other device',
      pick({ host: 'd_astra' }),
      false,
      '换到别的设备上的账号，要新开任务',
    ],
    [
      'login to provider',
      pick({ provider_id: 'p_api' }),
      false,
      '登录的账号和模型供应商之间切换，要新开任务',
    ],
    [
      'other agent',
      pick({ agent: 'agy', model: 'g' }),
      false,
      '换 Agent 要新开任务',
    ],
  ])('%s', (_n, p, ok, note) => {
    expect(taskSwitch(task, p)).toEqual({ ok, note });
  });

  it('moves between model providers, but not back to a login', () => {
    const glm = { ...task, provider_id: 'p_glm', model: 'glm-5' } as Task;
    const to = (p: ModelPick) => taskSwitch(glm, p).ok;
    expect(to(pick({ provider_id: 'p_ds', model: 'deepseek-4' }))).toBe(true);
    expect(to(pick({ provider_id: 'p_glm', model: 'glm-6' }))).toBe(true);
    expect(to(pick({ model: 'opus' }))).toBe(false);
  });
});

describe('model settings', () => {
  it('lists every model by quota, the login quota not tied to a device', () => {
    const g = prefsGroups('claude-code', exec.info, providers);
    expect(g.map((x) => [x.title, x.models.map((m) => m.id)])).toEqual([
      ['设备上登录的账号', ['opus', 'sonnet', 'haiku']],
      ['公司 API', ['m1', 'm2']],
      ['本地 Ollama', ['llama']],
    ]);
    expect(
      prefsGroups('agy', exec.info, providers).map((x) => x.title),
    ).toEqual(['设备上登录的账号']);
  });

  it('hides and shows one model, keeping the rest', () => {
    const p = prefs({ hidden_models: [{ provider_id: 'p_api', model: 'm1' }] });
    const hid = withHidden(
      p.hidden_models,
      { provider_id: '', model: 'opus' },
      true,
    );
    expect(hid).toEqual([
      { provider_id: 'p_api', model: 'm1' },
      { provider_id: '', model: 'opus' },
    ]);
    expect(
      withHidden(hid, { provider_id: 'p_api', model: 'm1' }, false),
    ).toEqual([{ provider_id: '', model: 'opus' }]);
    expect(isHidden(hid, { provider_id: '', model: 'opus' })).toBe(true);
  });

  it('hides and shows a whole group, keeping other groups', () => {
    const other = { provider_id: '', model: 'm1' };
    const refs = [
      { provider_id: 'p_api', model: 'm1' },
      { provider_id: 'p_api', model: 'm2' },
    ];
    expect(groupShown([other], refs)).toBe('all');
    // One was hidden already; it is not listed twice.
    const some = [refs[0], other];
    expect(groupShown(some, refs)).toBe('some');
    const none = withGroupHidden(some, refs, true);
    expect(none).toEqual([other, ...refs]);
    expect(groupShown(none, refs)).toBe('none');
    expect(withGroupHidden(some, refs, false)).toEqual([other]);
    expect(groupShown([], [])).toBe('none');
  });

  it('turns prefs into a save request', () => {
    expect(prefsForm(undefined, 'agy')).toEqual({
      default_provider_id: '',
      default_model: '',
      default_effort: '',
      hidden_models: [],
      revision: 0,
    });
    expect(
      prefsForm(prefs({ default_model: 'opus', revision: 3 }), 'claude-code'),
    ).toMatchObject({ default_model: 'opus', revision: 3 });
  });
});
