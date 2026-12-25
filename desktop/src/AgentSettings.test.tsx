import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type {
  AgentPrefs,
  Device,
  Info,
  Project,
  ProvidersView,
} from '../../shared/types';
import { projectsOverriding } from '../../shared/agentenv';
import { ModelPrefsBlock, ownDevices } from './AgentSettings';
import type { PrefsState } from './agentprefs';

const info = {
  device_id: 'd_mbp',
  name: 'mbp',
  agents: [
    {
      kind: 'claude-code',
      installed: true,
      logged_in: true,
      models: [{ id: 'opus' }, { id: 'sonnet' }],
    },
  ],
} as unknown as Info;

const providers = {
  synced: true,
  providers: [
    {
      provider: { id: 'p_api', name: '公司 API', models: [{ id: 'm1' }] },
      self: { ready: true },
    },
  ],
} as unknown as ProvidersView;

const prefs = (over: Partial<AgentPrefs>): AgentPrefs => ({
  agent: 'claude-code',
  default_provider_id: '',
  default_model: '',
  default_effort: '',
  hidden_models: [],
  revision: 2,
  ...over,
});

const render = (
  state: PrefsState | null,
  agent: 'claude-code' | 'agy' = 'claude-code',
) =>
  renderToStaticMarkup(
    <ModelPrefsBlock
      agent={agent}
      state={state}
      info={info}
      providers={providers}
      onSave={async () => ({ ok: false, status: 0, error: '' })}
    />,
  );

// ticks reads each checkbox by its label: on, off, or some of what it covers.
const ticks = (html: string) =>
  Object.fromEntries(
    [...html.matchAll(/<label[^>]*>(.*?)<\/label>/g)].map(([, inner]) => [
      inner.replace(/<svg.*?<\/svg>|<[^>]*>/g, ''),
      inner.includes('checked=""')
        ? 'on'
        : inner.includes('pv-cb-some')
          ? 'some'
          : 'off',
    ]),
  );

describe('ModelPrefsBlock', () => {
  it('shows the saved default and leaves hidden models unticked', () => {
    const html = render({
      ok: true,
      stale: false,
      prefs: [
        prefs({
          default_provider_id: 'p_api',
          default_model: 'm1',
          default_effort: 'high',
          hidden_models: [{ provider_id: '', model: 'opus' }],
        }),
      ],
    });
    expect(html).toMatch(/<option value="p_api\nm1" selected="">m1<\/option>/);
    expect(html).toContain('aria-checked="true" class="on">高</button>');
    expect(ticks(html)).toEqual({
      设备上登录的账号: 'some',
      opus: 'off',
      sonnet: 'on',
      '公司 API': 'on',
      m1: 'on',
    });
    expect(html).toContain('已选 1 / 2');
    expect(html).toContain('已选 1 / 1');
    expect(html).toContain('设备上登录的账号');
    expect(html).toContain('公司 API');
  });

  it('ticks a group only while all of its models are shown', () => {
    const html = render({
      ok: true,
      stale: false,
      prefs: [prefs({ hidden_models: [{ provider_id: '', model: 'opus' }] })],
    });
    expect(ticks(html)).toMatchObject({
      设备上登录的账号: 'some',
      '公司 API': 'on',
    });
    const none = render({
      ok: true,
      stale: false,
      prefs: [
        prefs({
          hidden_models: [
            { provider_id: '', model: 'opus' },
            { provider_id: '', model: 'sonnet' },
          ],
        }),
      ],
    });
    expect(ticks(none)).toMatchObject({ 设备上登录的账号: 'off' });
    expect(none).toContain('已选 0 / 2');
  });

  it('keeps a default whose provider was deleted, and says so', () => {
    const html = render({
      ok: true,
      stale: false,
      prefs: [prefs({ default_provider_id: 'p_gone', default_model: 'x9' })],
    });
    expect(html).toContain('x9（供应商已删除）');
  });

  it('gives agy no effort and no providers', () => {
    const html = render({ ok: true, stale: false, prefs: [] }, 'agy');
    expect(html).not.toContain('默认推理强度');
    expect(html).not.toContain('公司 API');
  });

  it('cannot be changed from an offline copy or when the server refuses', () => {
    const stale = render({ ok: true, stale: true, prefs: [] });
    expect(stale).toContain('暂时连不上服务端');
    expect(stale).toMatch(
      /<button type="button" class="btn primary" disabled="">保存/,
    );
    const old = render({
      ok: false,
      error: '服务端版本太旧，升级 rift-server 后才能保存模型设置',
    });
    expect(old).toContain('服务端版本太旧');
    expect(old).toMatch(/<select[^>]*disabled=""/);
  });
});

describe('projectsOverriding', () => {
  const p = (path: string, env: Project['agent_startup_env']): Project => ({
    path,
    name: path,
    default_name: true,
    init_script: '',
    agent_startup_env: env,
  });

  it('lists only projects that set their own environment for that agent', () => {
    const list = [
      p('/a', { 'claude-code': { script: 'export A=1' } }),
      p('/b', { 'claude-code': { no_inherit: true } }),
      p('/c', { 'claude-code': { script: '  ' } }),
      p('/d', { agy: { script: 'x' } }),
      p('/e', undefined),
    ];
    expect(projectsOverriding(list, 'claude-code').map((x) => x.path)).toEqual([
      '/a',
      '/b',
    ]);
    expect(projectsOverriding(list, 'agy').map((x) => x.path)).toEqual(['/d']);
  });
});

describe('ownDevices', () => {
  const dev = (over: Partial<Device>): Device =>
    ({
      info: { device_id: 'd', name: 'd' },
      online: true,
      local: false,
      ...over,
    }) as Device;

  it('offers this device and the account’s own computers, not shared ones or phones', () => {
    const list = ownDevices([
      dev({ info: { device_id: 'd_here', name: 'mbp' } as Info, local: true }),
      dev({ info: { device_id: 'd_srv', name: 'srv' } as Info }),
      dev({ info: { device_id: 'd_x', name: 'x' } as Info, mine: false }),
      dev({ info: { device_id: 'd_ph', name: 'ph' } as Info, kind: 'phone' }),
    ]);
    expect(list.map((c) => [c.id, c.name])).toEqual([
      ['', 'mbp（本机）'],
      ['d_srv', 'srv'],
    ]);
  });
});
