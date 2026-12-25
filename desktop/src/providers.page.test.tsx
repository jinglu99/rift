import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { ProviderView } from '../../shared/types';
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
    expect(buttons).toHaveLength(2);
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
});
