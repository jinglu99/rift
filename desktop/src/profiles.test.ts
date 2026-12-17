import { describe, expect, it } from 'vitest';
import type { AgentHost } from '../../shared/agentchoice';
import {
  availability,
  pickProfile,
  profileSetup,
  profileLabel,
  profileSummary,
  profileTaskFields,
  switchableTo,
  taskProfile,
  unusableProfile,
  withAgent,
  withQuota,
} from '../../shared/profiles';
import type {
  AgentProfile,
  Info,
  ProvidersView,
  Task,
} from '../../shared/types';

const prof = (over: Partial<AgentProfile>): AgentProfile => ({
  id: 'ap_1',
  name: '',
  agent: 'claude-code',
  provider_id: '',
  model: '',
  effort: '',
  revision: 1,
  ...over,
});

const info = (agents: Info['agents']): Info =>
  ({ device_id: 'd', name: 'Mac', agents }) as unknown as Info;

const here = (agents: Info['agents'] = []): AgentHost => ({
  id: '',
  name: '同执行设备',
  info: info(agents),
});

const providers: ProvidersView = {
  synced: true,
  providers: [
    {
      provider: {
        id: 'p_ok',
        kind: 'api_anthropic',
        name: '网关',
        base_url: 'https://gw',
        models: [{ id: 'glm-5' }, { id: 'glm-4' }],
        home_device_id: 'd',
        key_revision: 0,
        revision: 1,
      },
      has_key: true,
      self: { device_id: 'd', mode: 'direct', explicit: false, ready: true },
      devices: [],
    },
    {
      provider: {
        id: 'p_nokey',
        kind: 'api_anthropic',
        name: '没密钥',
        base_url: 'https://gw2',
        models: [],
        home_device_id: 'd',
        key_revision: 0,
        revision: 1,
      },
      has_key: false,
      self: {
        device_id: 'd',
        mode: 'direct',
        explicit: false,
        ready: false,
        reason: '这台设备还没有填写密钥',
      },
      devices: [],
    },
  ],
};

describe('profileLabel / profileSummary', () => {
  it('uses the name, or spells out what runs', () => {
    expect(profileLabel(prof({ name: ' 日常 ' }))).toBe('日常');
    expect(profileLabel(prof({ model: 'opus', effort: 'xhigh' }))).toBe(
      'Claude Code · opus · 很高',
    );
    expect(profileLabel(prof({ agent: 'agy' }))).toBe('Antigravity · 默认模型');
    expect(
      profileSummary(prof({ provider_id: 'p_ok', effort: 'low' }), providers),
    ).toBe('Claude Code · 网关 · 默认模型 · 推理强度低');
    expect(profileSummary(prof({ agent: 'agy' }), null)).toBe(
      'Antigravity · 设备上登录的账号 · 默认模型',
    );
  });
});

describe('profileSetup', () => {
  const place = { host: here(), providers, web: false };
  const claude = (installed: boolean, logged_in: boolean) =>
    here([{ kind: 'claude-code', installed, logged_in }]);
  const agy = (installed: boolean, logged_in: boolean) =>
    here([{ kind: 'agy', installed, logged_in }]);
  it.each([
    [
      'claude missing',
      prof({}),
      place,
      { need: 'install', note: 'Claude Code 未安装' },
    ],
    [
      'claude logged out',
      prof({}),
      { ...place, host: claude(true, false) },
      { need: 'login', note: 'Claude Code 未登录' },
    ],
    ['claude ready', prof({}), { ...place, host: claude(true, true) }, null],
    [
      'agy missing',
      prof({ agent: 'agy' }),
      place,
      { need: 'install', note: 'Antigravity 未安装' },
    ],
    [
      'agy logged out',
      prof({ agent: 'agy' }),
      { ...place, host: agy(true, false) },
      { need: 'login', note: 'Antigravity 未登录' },
    ],
    [
      'a provider profile needs no sign-in',
      prof({ provider_id: 'p_ok' }),
      place,
      null,
    ],
    [
      'the web has no device of its own',
      prof({}),
      { ...place, host: { id: '', name: '同执行设备', info: null } },
      null,
    ],
  ])('%s', (_name, p, at, want) => {
    expect(profileSetup(p, at)).toEqual(want);
  });
});

describe('availability', () => {
  const place = { host: here(), providers, web: false };
  it.each([
    ['login on this device', prof({}), place, true, ''],
    [
      'agy not installed',
      prof({ agent: 'agy' }),
      place,
      false,
      '未安装，去设置里安装',
    ],
    [
      'agy where the device cannot be read, as on the web',
      prof({ agent: 'agy' }),
      { ...place, host: { id: '', name: '同执行设备', info: null } },
      true,
      '',
    ],
    [
      'agy installed',
      prof({ agent: 'agy' }),
      {
        ...place,
        host: here([{ kind: 'agy', installed: true, logged_in: true }]),
      },
      true,
      '',
    ],
    [
      'agy on another device',
      prof({ agent: 'agy' }),
      {
        ...place,
        host: {
          ...here([{ kind: 'agy', installed: true, logged_in: true }]),
          id: 'd_box',
        },
      },
      false,
      'agy 跨设备暂不支持',
    ],
    ['ready provider', prof({ provider_id: 'p_ok' }), place, true, ''],
    [
      'provider without key here',
      prof({ provider_id: 'p_nokey' }),
      place,
      false,
      '这台设备还没有填写密钥',
    ],
    [
      'deleted provider',
      prof({ provider_id: 'p_gone' }),
      place,
      false,
      '供应商已删除',
    ],
    [
      'provider on a shared device',
      prof({ provider_id: 'p_ok' }),
      { ...place, providers: null },
      false,
      '这台设备上用不了模型供应商',
    ],
    [
      'provider on the web, read from the execution device',
      prof({ provider_id: 'p_ok' }),
      { ...place, web: true },
      true,
      '',
    ],
    [
      'provider on the web with every device offline',
      prof({ provider_id: 'p_ok' }),
      { ...place, providers: null, web: true },
      false,
      '你的设备都不在线，暂时看不到这个供应商能不能用',
    ],
  ] as const)('%s', (_, p, at, ok, note) => {
    expect(availability(p, at)).toEqual({ ok, note });
  });
});

describe('unusableProfile', () => {
  it('names the profile and why it cannot run', () => {
    expect(unusableProfile(prof({ name: '网关' }), 'x 关了')).toBe(
      '「网关」现在用不了：x 关了',
    );
    expect(unusableProfile(prof({}), '')).toBe(
      '「Claude Code · 默认模型」现在用不了：请换一条',
    );
  });
});

describe('pickProfile', () => {
  const a = prof({ id: 'a' });
  const b = prof({ id: 'b' });
  const c = prof({ id: 'c' });
  const usable = (p: AgentProfile) => p.id !== 'b';
  it('keeps the one chosen, even when it cannot run here, else the first usable', () => {
    expect(pickProfile([a, b, c], usable, 'c')?.id).toBe('c');
    // Swapping in another quota unasked could spend the wrong account; starting says why instead.
    expect(pickProfile([a, b, c], usable, 'b')?.id).toBe('b');
    expect(pickProfile([b, c], usable, 'gone')?.id).toBe('c');
    expect(pickProfile([b], usable, '')).toBeNull();
    expect(pickProfile([], usable, '')).toBeNull();
  });
});

describe('profileTaskFields', () => {
  it('expands a profile into the task fields', () => {
    expect(
      profileTaskFields(prof({ model: 'opus', effort: 'high' }), null, 'low'),
    ).toEqual({
      agent: 'claude-code',
      model: 'opus',
      effort: 'low',
      profile_id: 'ap_1',
    });
    expect(profileTaskFields(prof({}), null, '')).toEqual({
      agent: 'claude-code',
      profile_id: 'ap_1',
    });
  });
  it('gives a provider profile without a model the provider’s first', () => {
    expect(
      profileTaskFields(prof({ provider_id: 'p_ok' }), providers, ''),
    ).toEqual({
      agent: 'claude-code',
      provider_id: 'p_ok',
      model: 'glm-5',
      profile_id: 'ap_1',
    });
  });
  it('never sends an effort for agy', () => {
    expect(profileTaskFields(prof({ agent: 'agy' }), null, 'high')).toEqual({
      agent: 'agy',
      profile_id: 'ap_1',
    });
  });
});

describe('running task', () => {
  const task = {
    id: 't',
    agent: 'claude-code',
    provider_id: '',
    model: 'opus',
    effort: 'low',
    profile_id: 'ap_mine',
  } as unknown as Task;
  it('switches only within the same agent and quota', () => {
    expect(switchableTo(task, prof({ model: 'sonnet' })).ok).toBe(true);
    expect(switchableTo(task, prof({ agent: 'agy' }))).toEqual({
      ok: false,
      note: '换 Agent 或额度要新开任务',
    });
    expect(switchableTo(task, prof({ provider_id: 'p_ok' })).ok).toBe(false);
  });
  it('shows the profile it started from, ignoring a changed effort', () => {
    const mine = prof({ id: 'ap_mine', model: 'opus', effort: 'high' });
    const other = prof({ id: 'ap_other', model: 'opus' });
    expect(taskProfile(task, [other, mine])?.id).toBe('ap_mine');
    expect(taskProfile({ ...task, model: 'sonnet' }, [other, mine])).toBeNull();
    expect(taskProfile({ ...task, profile_id: '' }, [other, mine])?.id).toBe(
      'ap_other',
    );
  });
});

describe('profile form', () => {
  const f = {
    name: 'x',
    agent: 'claude-code' as const,
    provider_id: 'p_ok',
    model: 'glm-5',
    effort: 'high' as const,
    revision: 2,
  };
  it('resets what no longer fits when the agent or quota changes', () => {
    expect(withAgent(f, 'agy')).toEqual({
      ...f,
      agent: 'agy',
      provider_id: '',
      model: '',
      effort: '',
    });
    expect(withAgent(f, 'claude-code')).toBe(f);
    expect(withQuota(f, '')).toEqual({ ...f, provider_id: '', model: '' });
  });
});
