import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { AgentInfo, Device } from '../../shared/types';
import { AgentAccounts } from './AgentAccounts';
import type { ProxyBook } from './ProxyRow';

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

  it('says how each account is reached once the devices have answered', () => {
    const devices = [
      dev('desk', [claude(true)], { local: true }),
      dev('box', [claude(true)]),
      dev('old', [claude(true)]),
    ];
    const at = (settings: ProxyBook['settings']) =>
      renderToStaticMarkup(
        <AgentAccounts
          devices={devices}
          proxies={{ settings, save: async () => '' }}
        />,
      ).replaceAll('<!-- -->', '');
    expect(at({})).not.toContain('aria-label="代理"');
    const html = at({
      '': {
        proxies: { 'agent:claude-code': { mode: 'custom', url: 'http://h:1' } },
      },
      d_box: { proxies: {} },
      // From before there were proxies.
      d_old: {},
    });
    expect(html).toContain('desk（本机） 经 h:1；其他跟随启动环境');
    expect(html).toContain('>设置</button>');
    const old = at({ d_old: {} });
    expect(old).toContain('版本太旧');
    expect(old).not.toContain('>设置</button>');
  });
});
