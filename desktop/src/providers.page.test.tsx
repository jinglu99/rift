import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { ProviderView, Sharing } from '../../shared/types';
import { ProviderCard } from './Providers';

const view = (over: Partial<ProviderView> = {}): ProviderView => ({
  provider: {
    id: 'p_1',
    kind: 'api_anthropic',
    name: '公司网关',
    base_url: 'https://gw.example.com',
    models: [{ id: 'claude-sonnet' }],
    home_device_id: 'd_a',
    key_revision: 1,
    revision: 3,
  },
  has_key: true,
  self: { device_id: 'd_a', mode: 'direct', explicit: false, ready: true },
  devices: [
    {
      device_id: 'd_a',
      mode: 'direct',
      explicit: false,
      ready: true,
    },
    {
      device_id: 'd_b',
      mode: 'via',
      via_device_id: 'd_a',
      explicit: false,
      ready: true,
    },
  ],
  ...over,
});
const name = (id: string) => ({ d_a: 'mbp', d_b: 'gpu-box' })[id] ?? id;
const noop = () => {};

describe('ProviderCard', () => {
  it('says how each device reaches the provider and which one has the key', () => {
    // Rendering on the server puts a marker between neighbouring pieces of text.
    const html = renderToStaticMarkup(
      <ProviderCard
        v={view()}
        name={name}
        devices={[]}
        off={false}
        onEdit={noop}
        onChanged={noop}
        onError={noop}
      />,
    ).replaceAll('<!-- -->', '');
    expect(html).toContain('本机直连 · 这台已有密钥');
    expect(html).toContain(
      '<option value="direct" selected="">本机直连</option>',
    );
    expect(html).toContain(
      '<option value="via:d_a" selected="">经 mbp 转发</option>',
    );
    expect(html).toContain('<option value="via:d_b">经 gpu-box 转发</option>');
    expect(html).toContain('不使用');
    expect(html).not.toContain('借用');
    expect(html).not.toContain('自动');
    expect(html).not.toContain('默认');
  });

  it('offers no way in while no device of the account is online', () => {
    const html = renderToStaticMarkup(
      <ProviderCard
        v={view()}
        name={name}
        devices={[]}
        off
        onEdit={noop}
        onChanged={noop}
        onError={noop}
      />,
    );
    for (const label of [
      'aria-label="mbp 怎么使用"',
      'aria-label="gpu-box 怎么使用"',
    ]) {
      const at = html.indexOf(label);
      expect(at).toBeGreaterThan(0);
      expect(html.slice(at, html.indexOf('>', at))).toContain('disabled');
    }
    const buttons = html.match(/<button[^>]*>/g) ?? [];
    // Test, edit and the four choices of who can use it.
    expect(buttons).toHaveLength(6);
    for (const b of buttons) expect(b).toContain('disabled');
  });

  it('can be tested here although another device reaches it', () => {
    const html = renderToStaticMarkup(
      <ProviderCard
        v={view({
          self: {
            device_id: 'd_a',
            mode: 'via',
            via_device_id: 'd_b',
            explicit: true,
            ready: true,
          },
        })}
        name={name}
        devices={[]}
        off={false}
        onEdit={noop}
        onChanged={noop}
        onError={noop}
      />,
    );
    expect(html).toContain('title="由 gpu-box 测试">测试</button>');
  });

  const shown = (sharing: Sharing | undefined, over = {}, kept = false) => {
    const v = view(over);
    v.provider.sharing = sharing;
    return renderToStaticMarkup(
      <ProviderCard
        v={v}
        name={name}
        devices={[]}
        off={false}
        kept={kept}
        onEdit={noop}
        onChanged={noop}
        onError={noop}
      />,
    ).replaceAll('<!-- -->', '');
  };
  const chosen = (html: string) =>
    /aria-checked="true"[^>]*>([^<]*)</.exec(html)?.[1];

  it('sets devices one by one only when that was chosen, or for a provider from before', () => {
    for (const [sharing, label, rows] of [
      [undefined, '自定义', true],
      ['custom', '自定义', true],
      ['private', '私有', false],
      ['shared', '共享', false],
      ['relay', '转发', false],
    ] as const) {
      const html = shown(sharing);
      expect(chosen(html)).toBe(label);
      expect(html.includes('怎么使用')).toBe(rows);
    }
    expect(shown('private')).toContain('只有 mbp 能用；密钥不同步到其他设备');
  });

  it('says what a shared provider still waits for on this device', () => {
    const self = {
      device_id: 'd_b',
      mode: 'direct',
      explicit: false,
      ready: false,
      reason: '还没收到密钥',
    };
    expect(shown('shared', { self, has_key: false })).toContain('还没收到密钥');
    // Being left out is said already.
    expect(
      shown('private', {
        self: { ...self, mode: 'off', reason: '设成了私有' },
      }),
    ).not.toContain('设成了私有');
  });

  it('bars sharing an address of the device itself, and has nobody to share with while logged out', () => {
    const provider = { ...view().provider, base_url: 'http://127.0.0.1:8080' };
    const button = /<button[^>]*>共享/.exec(shown('private', { provider }));
    expect(button?.[0]).toContain('disabled');
    expect(/<button[^>]*>共享/.exec(shown('private'))?.[0]).not.toContain(
      'disabled',
    );
    expect(shown(undefined, {}, true)).not.toContain('谁能用');
  });
});
