import { describe, expect, it } from 'vitest';
import {
  checkProviderForm,
  emptyProviderForm,
  pickQuota,
  quotaProblem,
  formOf,
  type ProviderForm,
  providerRequest,
  providerTaskFields,
  quotaChoices,
  routeLabel,
  routeOf,
  routeValue,
} from '../../shared/providers';
import type { ProviderView, ProvidersView } from '../../shared/types';

const form = (over: Partial<ProviderForm>): ProviderForm => ({
  ...emptyProviderForm(),
  name: '公司网关',
  baseUrl: 'https://gw.example.com',
  models: 'claude-sonnet\nclaude-opus',
  apiKey: 'sk-1',
  ...over,
});

const view = (over: Partial<ProviderView> = {}): ProviderView => ({
  provider: {
    id: 'p_1',
    kind: 'api_anthropic',
    name: '公司网关',
    base_url: 'https://gw.example.com',
    models: [{ id: 'claude-sonnet' }, { id: 'claude-opus' }],
    home_device_id: 'd_a',
    revision: 3,
  },
  has_key: true,
  self: { device_id: 'd_a', mode: 'direct', explicit: false, ready: true },
  devices: [],
  ...over,
});

describe('checkProviderForm', () => {
  it.each([
    ['ok', form({}), true, ''],
    ['no name', form({ name: ' ' }), true, '名字'],
    ['long name', form({ name: '长'.repeat(41) }), true, '40'],
    ['bad url', form({ baseUrl: 'gw.example.com' }), true, 'http'],
    ['ftp', form({ baseUrl: 'ftp://gw.example.com' }), true, 'http'],
    [
      'userinfo',
      form({ baseUrl: 'https://u:p@gw.example.com' }),
      true,
      '不要带账号',
    ],
    ['query', form({ baseUrl: 'https://gw.example.com/?key=x' }), true, '参数'],
    ['plain http', form({ baseUrl: 'http://gw.example.com' }), true, 'https'],
    ['http on loopback', form({ baseUrl: 'http://127.0.0.1:8080' }), true, ''],
    [
      'local off loopback',
      form({ kind: 'local_model', baseUrl: 'http://10.0.0.2:11434' }),
      true,
      '这台电脑',
    ],
    [
      'local no key',
      form({
        kind: 'local_model',
        baseUrl: 'http://localhost:11434',
        apiKey: '',
      }),
      true,
      '',
    ],
    ['no models', form({ models: ' , ' }), true, '至少'],
    ['dup models', form({ models: 'a, a' }), true, '重复'],
    ['no key on create', form({ apiKey: '' }), true, '密钥'],
    ['no key on edit', form({ apiKey: '' }), false, ''],
  ])('%s', (_n, f, creating, want) => {
    const got = checkProviderForm(f, creating);
    if (want) expect(got).toContain(want);
    else expect(got).toBe('');
  });
});

describe('providerRequest', () => {
  it('splits models and sends the key only when typed', () => {
    expect(providerRequest(form({ models: 'a, b\nc' }), 0)).toEqual({
      kind: 'api_anthropic',
      name: '公司网关',
      base_url: 'https://gw.example.com',
      models: [{ id: 'a' }, { id: 'b' }, { id: 'c' }],
      api_key: 'sk-1',
      revision: 0,
    });
    const edit = providerRequest(form({ apiKey: '' }), 3);
    expect(edit).not.toHaveProperty('api_key');
    expect(edit.revision).toBe(3);
  });

  it('clearing the key never sends one', () => {
    const r = providerRequest(form({ clearKey: true }), 3);
    expect(r.clear_key).toBe(true);
    expect(r).not.toHaveProperty('api_key');
  });

  it('editing starts from the saved values without the key', () => {
    const f = formOf(view());
    expect(f.models).toBe('claude-sonnet\nclaude-opus');
    expect(f.apiKey).toBe('');
  });
});

describe('routes', () => {
  const name = (id: string) => ({ d_a: 'Mac', d_b: '服务器' })[id] ?? id;
  it.each([
    [{ mode: 'direct', explicit: true }, '直接连接'],
    [{ mode: 'direct', explicit: false }, '直接连接（自动）'],
    [
      { mode: 'via', via_device_id: 'd_a', explicit: false },
      '借用 Mac 的连接（自动）',
    ],
    [{ mode: 'off', explicit: true }, '不使用'],
  ] as const)('%o', (st, want) => {
    expect(routeLabel({ device_id: 'd_b', ready: true, ...st }, name)).toBe(
      want,
    );
  });

  it('round-trips the menu value', () => {
    const via = {
      device_id: 'd_b',
      mode: 'via' as const,
      via_device_id: 'd_a',
      explicit: true,
      ready: true,
    };
    expect(routeOf(routeValue(via))).toEqual({
      mode: 'via',
      via_device_id: 'd_a',
    });
    expect(routeValue({ ...via, explicit: false })).toBe('');
    expect(routeOf('')).toEqual({ mode: '' });
    expect(routeOf('off')).toEqual({ mode: 'off' });
  });
});

describe('new task quota', () => {
  const list: ProvidersView = {
    synced: true,
    providers: [
      view(),
      view({
        provider: { ...view().provider, id: 'p_2', name: '坏的' },
        self: {
          device_id: 'd_a',
          mode: 'direct',
          explicit: false,
          ready: false,
          reason: '这台设备还没有填写密钥',
        },
      }),
    ],
  };

  it('offers the sign-in first, and unready providers disabled with the reason', () => {
    const qs = quotaChoices(list);
    expect(qs.map((q) => [q.id, q.enabled, q.note])).toEqual([
      ['', true, ''],
      ['p_1', true, ''],
      ['p_2', false, '这台设备还没有填写密钥'],
    ]);
    expect(quotaChoices(null)).toHaveLength(1);
  });

  it('builds the request: claude code, the provider, a model it offers', () => {
    const q = quotaChoices(list)[1];
    expect(providerTaskFields(q, 'claude-opus')).toEqual({
      provider_id: 'p_1',
      agent: 'claude-code',
      model: 'claude-opus',
    });
    expect(providerTaskFields(q, 'gpt-x').model).toBe('claude-sonnet');
  });
});

describe('a chosen provider that stops being usable', () => {
  const ready: ProvidersView = {
    synced: true,
    providers: [view()],
  };
  const broken: ProvidersView = {
    synced: true,
    providers: [
      view({
        self: {
          device_id: 'd_a',
          mode: 'off',
          explicit: true,
          ready: false,
          reason: '这台设备已关闭这个供应商',
        },
      }),
    ],
  };

  it('stays chosen and blocks starting instead of falling back to the sign-in', () => {
    expect(pickQuota(quotaChoices(ready), 'p_1').id).toBe('p_1');
    expect(quotaProblem(pickQuota(quotaChoices(ready), 'p_1'))).toBe('');
    const off = pickQuota(quotaChoices(broken), 'p_1');
    expect(off.id).toBe('p_1');
    expect(quotaProblem(off)).toBe(
      '「公司网关」现在用不了：这台设备已关闭这个供应商',
    );
    // Gone from the list, or not read yet.
    const gone = pickQuota(quotaChoices(null), 'p_1');
    expect(gone.id).toBe('p_1');
    expect(quotaProblem(gone)).toContain('用不了');
  });

  it('nothing chosen is the sign-in', () => {
    expect(pickQuota(quotaChoices(broken), '').id).toBe('');
    expect(quotaProblem(pickQuota(quotaChoices(broken), ''))).toBe('');
  });
});
