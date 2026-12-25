import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { AgentInfo, Device } from '../../shared/types';
import { AgentAccounts } from './AgentAccounts';

const dev = (name: string, agents: AgentInfo[], over: Partial<Device> = {}) =>
  ({
    online: true,
    local: false,
    info: { device_id: `d_${name}`, name, agents },
    ...over,
  }) as unknown as Device;
const claude = (logged_in: boolean, installed = true): AgentInfo => ({
  kind: 'claude-code',
  installed,
  logged_in,
  ...(installed ? { version: '2.1.348' } : {}),
});
const shown = (devices: Device[]) =>
  renderToStaticMarkup(<AgentAccounts devices={devices} />).replaceAll(
    '<!-- -->',
    '',
  );
// The row of one device, up to the next.
const row = (html: string, name: string) =>
  html.split('class="gr"').find((x) => x.includes(`aria-label="${name}"`));

describe('AgentAccounts', () => {
  it('says on which devices an agent is signed in, and offers what is missing there', () => {
    const html = shown([
      dev('desk', [claude(true)], { local: true }),
      dev('box', [claude(false)]),
      dev('gpu', [claude(false, false)]),
    ]);
    expect(html).toContain('Claude Code 账号');
    expect(html).not.toContain('Antigravity');
    expect(row(html, 'desk（本机）')).toContain('已登录');
    expect(row(html, 'desk（本机）')).not.toContain('<button');
    expect(row(html, 'box')).toContain('未登录');
    expect(row(html, 'box')).toContain('>登录</button>');
    expect(row(html, 'gpu')).toContain('未安装');
    expect(row(html, 'gpu')).toContain('>安装</button>');
  });

  it("leaves out other people's devices, and names the ones that are away", () => {
    const html = shown([
      dev('mei', [claude(false)], { mine: false }),
      dev('air', [claude(false)], { online: false }),
    ]);
    expect(html).not.toContain('mei');
    expect(html).not.toContain('<button');
    expect(html).toContain('air 不在线');
  });

  it('says so when there is nothing to see', () => {
    expect(shown([])).toContain('没有检查到 Agent');
  });
});
