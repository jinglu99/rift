import { describe, expect, it } from 'vitest';
import {
  addModel,
  allChecked,
  checkProviderForm,
  devicesOfflineNote,
  emptyProviderForm,
  filterRows,
  leftOut,
  modelRows,
  onLoopback,
  pickSharing,
  pickFetched,
  probeDevice,
  probeReady,
  probeRequest,
  probesHere,
  shownFetch,
  startFetch,
  splitMessage,
  testSummary,
  toggleAll,
  toggleModel,
  pickQuota,
  quotaProblem,
  formOf,
  keyless,
  type ProviderForm,
  providerRequest,
  providerTaskFields,
  providerReader,
  quotaChoices,
  routeChoices,
  routeLabel,
  routeOf,
  routeValue,
  serverViews,
  setupProblem,
  sharingNote,
} from '../../shared/providers';
import type {
  Device,
  ModelInfo,
  ProviderView,
  ProvidersView,
} from '../../shared/types';

const form = (over: Partial<ProviderForm>): ProviderForm => ({
  ...emptyProviderForm(),
  name: '公司网关',
  baseUrl: 'https://gw.example.com',
  models: ['claude-sonnet', 'claude-opus'],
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
    key_revision: 0,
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
    ['no models', form({ models: [] }), true, '至少'],
    ['dup models', form({ models: ['a', 'a'] }), true, '重复'],
    [
      'too many models',
      form({ models: Array.from({ length: 51 }, (_, i) => `m${i}`) }),
      true,
      '50',
    ],
    ['no key on create', form({ apiKey: '' }), true, '密钥'],
    ['no key on edit', form({ apiKey: '' }), false, ''],
  ])('%s', (_n, f, creating, want) => {
    const got = checkProviderForm(f, creating);
    if (want) expect(got).toContain(want);
    else expect(got).toBe('');
  });
});

describe('providerRequest', () => {
  it('sends the chosen models and the key only when typed', () => {
    expect(providerRequest(form({ models: ['a', 'b', 'c'] }), 0)).toEqual({
      kind: 'api_anthropic',
      name: '公司网关',
      base_url: 'https://gw.example.com',
      models: [{ id: 'a' }, { id: 'b' }, { id: 'c' }],
      api_key: 'sk-1',
      sharing: 'private',
      revision: 0,
    });
    const edit = providerRequest(form({ apiKey: '' }), 3);
    expect(edit).not.toHaveProperty('api_key');
    expect(edit.revision).toBe(3);
  });

  it('names how the key is sent only when it is not the default', () => {
    expect(providerRequest(form({}), 0)).not.toHaveProperty('key_header');
    expect(probeRequest(form({}), null)).not.toHaveProperty('key_header');
    const f = form({ keyHeader: 'x_api_key' });
    expect(providerRequest(f, 0).key_header).toBe('x_api_key');
    expect(probeRequest(f, null, 'm').key_header).toBe('x_api_key');
    const v = view();
    expect(formOf(v).keyHeader).toBe('');
    v.provider.key_header = 'authorization';
    expect(formOf(v).keyHeader).toBe('authorization');
  });

  it('clearing the key never sends one', () => {
    const r = providerRequest(form({ clearKey: true }), 3);
    expect(r.clear_key).toBe(true);
    expect(r).not.toHaveProperty('api_key');
  });

  it('editing starts from the saved values without the key', () => {
    const f = formOf(view());
    expect(f.models).toEqual(['claude-sonnet', 'claude-opus']);
    expect(f.apiKey).toBe('');
  });
});

describe('who can use a provider', () => {
  it('is only the device it is set up on for a new one, and stays unsaid for one from before', () => {
    expect(emptyProviderForm().sharing).toBe('private');
    const old = formOf(view());
    expect(old.sharing).toBe('');
    expect(providerRequest(old, 1)).not.toHaveProperty('sharing');
    const v = view();
    v.provider.sharing = 'relay';
    expect(providerRequest(formOf(v), 1).sharing).toBe('relay');
  });

  it('leaves a provider from before alone when 自定义 is picked back', () => {
    expect(pickSharing(undefined, 'custom')).toBe('');
    expect(pickSharing('', 'shared')).toBe('shared');
    expect(pickSharing('private', 'custom')).toBe('custom');
  });

  it('cannot be everyone at an address only its own device reaches', () => {
    const shared = (over: Partial<ProviderForm>) =>
      checkProviderForm(form({ sharing: 'shared', ...over }), true);
    expect(shared({})).toBe('');
    expect(shared({ baseUrl: 'http://127.0.0.1:8080' })).toContain(
      '不能选共享',
    );
    expect(
      shared({ kind: 'local_model', baseUrl: 'http://localhost:11434' }),
    ).toContain('不能选共享');
    expect(shared({ sharing: 'relay', baseUrl: 'http://127.0.0.1:8080' })).toBe(
      '',
    );
  });

  it('says where the key goes, and nothing about one for a local model', () => {
    expect(sharingNote('private', 'api_anthropic', 'gpu-box')).toBe(
      '只有 gpu-box 能用；密钥不同步到其他设备',
    );
    expect(sharingNote('private', 'local_model', '这台电脑')).toBe(
      '只有这台电脑能用',
    );
    expect(sharingNote('relay', 'local_model', 'gpu-box')).toBe(
      '你的电脑和服务器都能用，其他设备经 gpu-box 转发',
    );
  });

  it('offers no other device a private provider', () => {
    const v = view({
      self: { device_id: 'd_b', mode: 'off', explicit: false, ready: false },
    });
    expect(leftOut(v)).toBe(false);
    v.provider.sharing = 'private';
    expect(leftOut(v)).toBe(true);
    expect(leftOut({ ...v, self: { ...v.self, mode: 'direct' } })).toBe(false);
    const list = quotaChoices({ providers: [v], synced: true });
    expect(list.map((q) => q.id)).toEqual(['']);
  });
});

describe('routes', () => {
  const name = (id: string) => ({ d_a: 'Mac', d_b: '服务器' })[id] ?? id;
  it.each([
    [{ mode: 'direct', explicit: true }, '本机直连'],
    [{ mode: 'direct', explicit: false }, '本机直连'],
    [{ mode: 'via', via_device_id: 'd_a', explicit: false }, '经 Mac 转发'],
    [{ mode: 'via', via_device_id: 'd_a', explicit: true }, '经 Mac 转发'],
    [{ mode: 'off', explicit: true }, '不使用'],
  ] as const)('%o', (st, want) => {
    expect(routeLabel({ device_id: 'd_b', ready: true, ...st }, name)).toBe(
      want,
    );
  });

  it('offers each way once, and always the one in use', () => {
    const at = (device_id: string, over: object = {}) => ({
      device_id,
      mode: 'direct' as const,
      explicit: false,
      ready: true,
      ...over,
    });
    const all = [at('d_a'), at('d_b')];
    expect(routeChoices(at('d_b'), all, name)).toEqual([
      { value: 'direct', label: '本机直连' },
      { value: 'via:d_a', label: '经 Mac 转发' },
      { value: 'off', label: '不使用' },
    ]);
    // Through a device that is no longer among the account's.
    const gone = at('d_b', { mode: 'via', via_device_id: 'd_gone' });
    expect(routeChoices(gone, all, name)).toContainEqual({
      value: routeValue(gone),
      label: '经 d_gone 转发',
    });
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
    // What nobody chose is shown as what it comes to.
    expect(routeValue({ ...via, explicit: false })).toBe('via:d_a');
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

describe('model checklist', () => {
  const listed = (n: number): ModelInfo[] =>
    Array.from({ length: n }, (_, i) => ({ id: `m${i}`, name: `M${i}` }));

  it('a form without models takes everything listed, up to 50', () => {
    expect(pickFetched([], listed(3))).toEqual({
      models: ['m0', 'm1', 'm2'],
      capped: false,
    });
    const big = pickFetched([], listed(60));
    expect(big.models).toHaveLength(50);
    expect(big.models[49]).toBe('m49');
    expect(big.capped).toBe(true);
  });

  it('a form with models keeps exactly those', () => {
    expect(pickFetched(['m2', 'x'], listed(3))).toEqual({
      models: ['m2', 'x'],
      capped: false,
    });
  });

  it('keeps chosen models the provider did not list, marked manual', () => {
    const rows = modelRows(['x', 'm1'], listed(2));
    expect(rows.map((r) => [r.id, r.checked, r.manual, r.name])).toEqual([
      ['x', true, true, ''],
      ['m0', false, false, 'M0'],
      ['m1', true, false, 'M1'],
    ]);
    // Without a list nothing is known to be manual.
    expect(modelRows(['x'], null)).toEqual([
      { id: 'x', name: '', checked: true, manual: false },
    ]);
    // A provider without a list: every chosen model was typed in.
    expect(modelRows(['x'], [])[0].manual).toBe(true);
  });

  it('filters by id or display name, ignoring case', () => {
    const rows = modelRows(
      [],
      [
        { id: 'glm-5.4', name: 'GLM-5.4' },
        { id: 'glm-4.6-air', name: 'Air' },
      ],
    );
    expect(filterRows(rows, ' AIR ').map((r) => r.id)).toEqual(['glm-4.6-air']);
    expect(filterRows(rows, '')).toHaveLength(2);
  });

  it('checks and unchecks one model, never past 50', () => {
    expect(toggleModel(['a'], 'b', true)).toEqual(['a', 'b']);
    expect(toggleModel(['a', 'b'], 'a', false)).toEqual(['b']);
    expect(toggleModel(['a'], 'a', true)).toEqual(['a']);
    const full = listed(50).map((m) => m.id);
    expect(toggleModel(full, 'extra', true)).toBe(full);
  });

  it('全选 checks the visible rows, and unchecks them when all are', () => {
    const rows = modelRows(['m0'], listed(3));
    const all = toggleAll(['m0'], rows);
    expect(all).toEqual(['m0', 'm1', 'm2']);
    expect(allChecked(modelRows(all, listed(3)))).toBe(true);
    expect(toggleAll(all, filterRows(modelRows(all, listed(3)), 'm1'))).toEqual(
      ['m0', 'm2'],
    );
    expect(toggleAll(['m0'], modelRows(['m0'], listed(60)))).toHaveLength(50);
  });

  it('adds a typed model once and refuses spaces, commas and the 51st', () => {
    expect(addModel(['a'], ' kimi-k2.5 ')).toEqual({
      models: ['a', 'kimi-k2.5'],
      error: '',
    });
    expect(addModel(['a'], 'a')).toEqual({ models: ['a'], error: '' });
    expect(addModel(['a'], '  ')).toEqual({ models: ['a'], error: '' });
    expect(addModel(['a'], 'b c').error).toContain('空格');
    expect(addModel(['a'], 'b,c').error).toContain('逗号');
    expect(
      addModel(
        listed(50).map((m) => m.id),
        'z',
      ).error,
    ).toContain('50');
  });
});

describe('probing a provider', () => {
  const saved = { id: 'p_1', baseUrl: 'https://gw.example.com', hasKey: true };

  it.each([
    ['typed key', form({}), null, 'ok'],
    ['bad address', form({ baseUrl: 'gw' }), null, 'url'],
    ['new without key', form({ apiKey: '' }), null, 'key'],
    [
      'local without key',
      form({
        kind: 'local_model',
        baseUrl: 'http://127.0.0.1:11434',
        apiKey: '',
      }),
      null,
      'ok',
    ],
    ['saved key', form({ apiKey: '' }), saved, 'ok'],
    [
      'saved key, address changed',
      form({ apiKey: '', baseUrl: 'https://other.example.com' }),
      saved,
      'moved',
    ],
    [
      'address changed, new key typed',
      form({ baseUrl: 'https://other.example.com' }),
      saved,
      'ok',
    ],
    [
      'nothing saved here',
      form({ apiKey: '' }),
      { ...saved, hasKey: false },
      'key',
    ],
  ] as const)('%s', (_n, f, s, want) => {
    expect(probeReady(f, s)).toBe(want);
  });

  it('names the saved provider only when its key is the one to use', () => {
    expect(probeRequest(form({ apiKey: '' }), saved, 'm')).toEqual({
      provider_id: 'p_1',
      kind: 'api_anthropic',
      base_url: 'https://gw.example.com',
      model: 'm',
    });
    expect(probeRequest(form({ apiKey: ' sk-2 ' }), saved)).toEqual({
      kind: 'api_anthropic',
      base_url: 'https://gw.example.com',
      api_key: 'sk-2',
    });
    expect(
      probeRequest(
        form({ apiKey: '', baseUrl: 'https://x.example.com' }),
        saved,
      ),
    ).not.toHaveProperty('provider_id');
  });

  it('only probes where this device reaches the provider itself', () => {
    expect(probesHere(view())).toBe(true);
    expect(
      probesHere(
        view({
          self: {
            device_id: 'd_b',
            mode: 'via',
            via_device_id: 'd_a',
            explicit: false,
            ready: true,
          },
        }),
      ),
    ).toBe(false);
    expect(
      probesHere(
        view({
          self: {
            device_id: 'd_b',
            mode: 'direct',
            explicit: true,
            ready: true,
          },
        }),
      ),
    ).toBe(true);
  });

  it('probes on the device that reaches the provider', () => {
    const self = (over: Partial<ProviderView['self']>) =>
      view({
        self: {
          device_id: 'd_a',
          mode: 'direct',
          explicit: true,
          ready: true,
          ...over,
        },
      });
    expect(probeDevice(self({}))).toBe('');
    // Its home, but told to go through another device: the home's own 127.0.0.1 is the wrong one.
    expect(probeDevice(self({ mode: 'via', via_device_id: 'd_b' }))).toBe(
      'd_b',
    );
    expect(probeDevice(self({ mode: 'off' }))).toBe('');
    expect(probeDevice(self({ device_id: 'd_b', mode: 'off' }))).toBe('d_a');
  });

  it('names the device a request to it failed on, and tells an old riftd', () => {
    const old = '从其他设备或网页版只能获取或测试已添加的供应商';
    for (const r of [
      { status: 405, error: 'x' },
      { status: 400, error: '密钥只能在设备上填写' },
      { status: 400, error: old },
    ])
      expect(setupProblem('gpu-box', r)).toEqual({
        old: true,
        error: 'gpu-box 上的 Rift 版本太旧，升级后才能在这里给它设置供应商。',
      });
    expect(
      setupProblem('gpu-box', { status: 502, error: '这台设备现在离线' }),
    ).toEqual({ old: false, error: 'gpu-box 现在离线' });
    expect(
      setupProblem('gpu-box', { status: 502, error: '密钥被拒绝' }),
    ).toEqual({ old: false, error: '密钥被拒绝' });
  });

  it('knows an address that means the device itself', () => {
    expect(onLoopback('http://127.0.0.1:8080')).toBe(true);
    expect(onLoopback(' http://localhost:1/v1 ')).toBe(true);
    expect(onLoopback('https://a.example.com')).toBe(false);
    expect(onLoopback('127.0.0.1')).toBe(false);
  });

  it('says which other device ran a test', () => {
    expect(testSummary('m', { ok: true, latency_ms: 800 }, 'gpu-box')).toBe(
      'm 可用 · 0.8 秒 · 由 gpu-box 测试',
    );
    expect(testSummary('m', { ok: false, message: '连不上' }, 'gpu-box')).toBe(
      'm 测试失败：连不上 · 由 gpu-box 测试',
    );
  });

  it('splits the sentence from the provider’s words and summarises a test', () => {
    expect(splitMessage('没有这个模型\n供应商原话：x')).toEqual({
      main: '没有这个模型',
      detail: '供应商原话：x',
    });
    expect(splitMessage('连不上')).toEqual({ main: '连不上', detail: '' });
    expect(testSummary('glm-5.4', { ok: true, latency_ms: 1420 })).toBe(
      'glm-5.4 可用 · 1.4 秒',
    );
    expect(
      testSummary('kimi', {
        ok: false,
        reason: 'key_rejected',
        message: '密钥被拒绝，请检查密钥\n供应商原话：x',
      }),
    ).toBe('kimi 测试失败：密钥被拒绝，请检查密钥');
  });
});

describe('refetching the model list', () => {
  const done = {
    state: 'done' as const,
    models: [{ id: 'a' }, { id: 'b' }],
    truncated: false,
  };
  // Leaving the key field to click 测试 refetches; if the list collapsed into a spinner the button would move under the pointer and the click would miss it.
  it('keeps what was on screen while a refetch runs', () => {
    for (const prev of [
      done,
      { state: 'unsupported' as const },
      { state: 'error' as const, message: '连不上这个地址' },
    ]) {
      const f = startFetch(prev, 'gw.example.com');
      expect(f.state).toBe('fetching');
      expect(shownFetch(f)).toEqual(prev);
      // A second refetch before the first answers still shows the same.
      expect(shownFetch(startFetch(f, 'gw.example.com'))).toEqual(prev);
    }
  });
  it('shows the spinner when nothing was fetched yet', () => {
    const f = startFetch({ state: 'idle' }, 'gw.example.com');
    expect(shownFetch(f)).toEqual({
      state: 'fetching',
      host: 'gw.example.com',
    });
  });
});

describe('the device the web reads and edits providers through', () => {
  const d = (id: string, over: Partial<Device> = {}): Device =>
    ({
      info: { device_id: id, name: id },
      online: true,
      local: false,
      mine: true,
      kind: 'computer',
      ...over,
    }) as Device;
  const devices = [
    d('phone', { kind: 'phone' }),
    d('laptop'),
    d('desk'),
    d('rack', { kind: 'server' }),
  ];

  it('is the home device of the most providers, when it is online', () => {
    expect(providerReader(devices, ['desk', 'desk', 'rack', 'laptop'])).toBe(
      'desk',
    );
  });

  it('is the first online own computer or server when none is home to more', () => {
    expect(providerReader(devices, ['laptop', 'rack'])).toBe('laptop');
    expect(providerReader(devices, ['gone', 'phone'])).toBe('laptop');
    expect(providerReader(devices, [])).toBe('laptop');
  });

  it("skips phones, other people's devices, offline ones and ones out of reach", () => {
    expect(
      providerReader(
        [
          d('phone', { kind: 'phone' }),
          d('theirs', { mine: false }),
          d('nobody', { mine: undefined }),
          d('off', { online: false }),
          d('old', { error: '版本不兼容' }),
          d('unnamed', { info: { device_id: '' } as Device['info'] }),
          d('rack', { kind: 'server' }),
        ],
        ['phone', 'off', 'unnamed'],
      ),
    ).toBe('rack');
  });

  it('is nobody when no computer or server of the account is online', () => {
    expect(providerReader([], ['desk'])).toBeNull();
    expect(
      providerReader(
        [d('phone', { kind: 'phone' }), d('off', { online: false })],
        [],
      ),
    ).toBeNull();
    expect(devicesOfflineNote).toContain('都不在线');
  });
});

describe('serverViews', () => {
  it('shows what the server keeps about each provider, and no device part', () => {
    const p = view().provider;
    const got = serverViews({ providers: [p], routes: [] });
    expect(got).toHaveLength(1);
    expect(got[0].provider).toBe(p);
    expect(got[0]).toMatchObject({ has_key: false, devices: [] });
    expect(got[0].self.ready).toBe(false);
    expect(got[0].self.reason).toBe(devicesOfflineNote);
    expect(serverViews({ providers: [], routes: [] })).toEqual([]);
  });
});

describe('keyless', () => {
  it('drops whatever key fields a request has and keeps the rest', () => {
    expect(keyless(providerRequest(form({ apiKey: 'sk-1' }), 3))).toEqual({
      kind: 'api_anthropic',
      name: '公司网关',
      base_url: 'https://gw.example.com',
      models: [{ id: 'claude-sonnet' }, { id: 'claude-opus' }],
      sharing: 'private',
      revision: 3,
    });
    expect(keyless({ provider_id: 'p_1', clear_key: true } as never)).toEqual({
      provider_id: 'p_1',
    });
    const probe = probeRequest(form({ apiKey: 'sk-1' }), null);
    expect(probe).toHaveProperty('api_key', 'sk-1');
    expect(keyless(probe)).toEqual({
      kind: 'api_anthropic',
      base_url: 'https://gw.example.com',
    });
  });
});
