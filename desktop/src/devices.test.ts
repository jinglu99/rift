import { describe, expect, it } from 'vitest';
import {
  agentAccounts,
  agentLabel,
  agentsAwayNote,
  agentStatus,
  ago,
  connectionText,
  deviceCounts,
  deviceHead,
  deviceMeta,
  deviceNameError,
  deviceTag,
  relayAllowed,
  serviceLabel,
  pagesAllowed,
  terminalAllowed,
  deviceStatus,
  deviceSubtitle,
  meters,
  pathBadge,
  pathDetail,
  preferredAddress,
  serverCapabilitiesLabel,
  platformName,
  sortDevices,
  summary,
  topology,
  topoLabel,
} from '../../shared/devices';
import type { Device, DeviceAddress } from '../../shared/types';

const now = new Date('2026-12-14T12:00:00Z');

function dev(over: Partial<Device> = {}, load = {}): Device {
  return {
    online: true,
    local: false,
    info: {
      device_id: 'n1',
      name: 'box',
      owner: 'jinglu',
      platform: 'linux/amd64',
      riftd_version: '0.1.0',
      service: { installed: false, managed_by: 'manual' },
      protocol: 1,
      agents: [],
      workdirs: [],
      load: {
        cpu: 31,
        mem_used: 18.2,
        mem_total: 36,
        disk: 61,
        running_tasks: 0,
        ...load,
      },
    },
    ...over,
  };
}

describe('deviceSubtitle', () => {
  it('describes online devices', () => {
    expect(
      deviceSubtitle(dev({ local: true }, { running_tasks: 2 }), now),
    ).toBe('本机 · Linux · 2 个任务运行中');
    expect(
      deviceSubtitle(
        dev({ info: { ...dev().info, platform: 'darwin/arm64' } }),
        now,
      ),
    ).toBe('macOS · 空闲');
  });

  it('says when an offline device was last seen, or why it is unreachable', () => {
    expect(
      deviceSubtitle(
        dev({ online: false, last_seen: '2026-12-14T09:00:00Z' }),
        now,
      ),
    ).toBe('离线 · 最后在线 3 小时前');
    expect(
      deviceSubtitle(dev({ online: false, error: '版本不兼容' }), now),
    ).toBe('离线 · 版本不兼容');
    expect(deviceSubtitle(dev({ online: false }), now)).toBe('离线');
  });
});

describe('ago and platformName', () => {
  it.each([
    ['2026-12-14T11:59:40Z', '刚刚'],
    ['2026-12-14T11:47:00Z', '13 分钟前'],
    ['2026-12-14T09:00:00Z', '3 小时前'],
    ['2026-12-11T09:00:00Z', '3 天前'],
  ])('%s was %s', (iso, want) => {
    expect(ago(iso, now)).toBe(want);
  });

  it.each([
    ['darwin/arm64', 'macOS'],
    ['linux/amd64', 'Linux'],
    ['windows/x86_64', 'Windows'],
    ['freebsd/arm', 'freebsd/arm'],
  ])('%s is %s', (platform, want) => {
    expect(platformName(platform)).toBe(want);
  });
});

describe('agentLabel', () => {
  it('names each agent', () => {
    expect(
      agentLabel({ kind: 'claude-code', installed: true, logged_in: true }),
    ).toBe('Claude Code');
    expect(
      agentLabel({ kind: 'agy', installed: false, logged_in: false }),
    ).toBe('Antigravity');
  });
});

describe('meters', () => {
  it('formats load and flags busy resources', () => {
    expect(meters(dev({}, { cpu: 88 }))).toEqual([
      { label: 'CPU', value: '88%', percent: 88, hot: true },
      { label: '内存', value: '18/36G', percent: 51, hot: false },
      { label: '磁盘', value: '61%', percent: 61, hot: false },
    ]);
  });

  it('copes with a device that could not read its memory', () => {
    expect(meters(dev({}, { mem_used: 0, mem_total: 0 }))[1]).toEqual({
      label: '内存',
      value: '—',
      percent: 0,
      hot: false,
    });
  });
});

describe('agentStatus', () => {
  it('warns only when installed but signed out', () => {
    const base = {
      kind: 'claude-code' as const,
      installed: true,
      logged_in: true,
    };
    expect(agentStatus(base)).toEqual({ text: '已登录', warn: false });
    expect(agentStatus({ ...base, logged_in: false })).toEqual({
      text: '未登录',
      warn: true,
    });
    expect(
      agentStatus({ ...base, installed: false, logged_in: false }),
    ).toEqual({ text: '未安装', warn: false });
  });
});

describe('sortDevices and summary', () => {
  it('puts this device first, then online ones', () => {
    const a = dev({ online: false, info: { ...dev().info, name: 'a' } });
    const b = dev({ info: { ...dev().info, name: 'b' } });
    const me = dev({ local: true, info: { ...dev().info, name: 'z' } });
    expect(sortDevices([a, b, me]).map((d) => d.info.name)).toEqual([
      'z',
      'b',
      'a',
    ]);
    expect(summary([a, b, me])).toBe('3 台设备，2 台在线');
  });
});

describe('connection paths and server capabilities', () => {
  it('maps connection paths to short badges and user-facing explanations', () => {
    expect(pathBadge('direct')).toBe('直连');
    expect(pathBadge('tailnet_relay')).toBe('中转');
    expect(pathBadge('server_relay')).toBe('中转');
    expect(pathBadge(undefined)).toBe('');
    expect(pathDetail('direct')).toContain('直接通信');
    expect(pathDetail('server_relay')).toContain('服务端看不到内容');
    expect(pathDetail('tailnet_relay')).toContain('全程加密');
  });

  it('formats advertised server capabilities', () => {
    expect(
      serverCapabilitiesLabel({
        logged_in: true,
        server_online: true,
        server_tailnet: true,
        server_relay: true,
      }),
    ).toBe('直连（Tailscale） / 服务端中转');
    expect(
      serverCapabilitiesLabel({
        logged_in: true,
        server_online: true,
        server_relay: true,
      }),
    ).toBe('仅服务端中转');
    expect(
      serverCapabilitiesLabel({
        logged_in: true,
        server_online: true,
        server_tailnet: true,
      }),
    ).toBe('仅直连（Tailscale）');
  });
});

describe('device rows', () => {
  const agent = (
    kind: 'claude-code' | 'agy',
    installed: boolean,
    logged_in: boolean,
  ) => ({
    kind,
    installed,
    logged_in,
  });
  const withAgents = (
    agents: ReturnType<typeof agent>[],
    over: Partial<Device> = {},
  ) => dev({ info: { ...dev().info, agents }, ...over });

  it('counts online and offline devices and the tasks running on the online ones', () => {
    expect(
      deviceCounts([
        dev({}, { running_tasks: 2 }),
        dev({ local: true }),
        dev({ online: false }, { running_tasks: 5 }),
      ]),
    ).toEqual({ online: 2, offline: 1, running: 2 });
  });

  it.each([
    ['offline', dev({ online: false }), { text: '离线', tone: 'off' }],
    [
      'running',
      dev({}, { running_tasks: 2 }),
      { text: '2 个任务运行中', tone: 'on' },
    ],
    ['a phone', dev({ kind: 'phone' }), { text: '在线', tone: 'on' }],
    [
      'idle',
      withAgents([agent('claude-code', true, true), agent('agy', true, false)]),
      { text: '空闲', tone: 'on' },
    ],
    [
      'its one agent signed out',
      withAgents([
        agent('claude-code', true, false),
        agent('agy', false, false),
      ]),
      { text: '空闲', tone: 'on' },
    ],
    [
      'every agent signed out',
      withAgents([
        agent('claude-code', true, false),
        agent('agy', true, false),
      ]),
      { text: '空闲', tone: 'on' },
    ],
    [
      'no agent installed',
      withAgents([agent('claude-code', false, false)]),
      { text: '空闲', tone: 'on' },
    ],
  ] as const)('status when %s', (_, d, want) => {
    expect(deviceStatus(d)).toEqual(want);
  });

  it('lists where each agent can be signed in: the own devices that are online', () => {
    const at = (
      id: string,
      over: Partial<Device>,
      ...a: Parameters<typeof agent>[]
    ) =>
      dev({
        ...over,
        info: {
          ...dev().info,
          device_id: id,
          name: id,
          agents: a.map((x) => agent(...x)),
        },
      });
    const { accounts, away } = agentAccounts([
      at('box', {}, ['agy', true, false], ['claude-code', true, true]),
      at('desk', { local: true }, ['claude-code', false, false]),
      at('old', {}),
      at('air', { online: false }, ['claude-code', true, true]),
      at('mei', { mine: false }, ['claude-code', true, true]),
      at('phone', { kind: 'phone' }, ['claude-code', true, true]),
    ]);
    expect(
      accounts.map((x) => [x.kind, x.on.map(({ d }) => d.info.name)]),
    ).toEqual([
      ['claude-code', ['desk', 'box']],
      ['agy', ['box']],
    ]);
    expect(accounts[0].on[1].a.logged_in).toBe(true);
    expect(away.map((d) => d.info.name)).toEqual(['air']);
    expect(agentsAwayNote(away)).toBe(
      'air 不在线，上线后才能看到那里的 Agent 有没有登录。',
    );
    expect(agentAccounts([])).toEqual({ accounts: [], away: [] });
  });

  it.each([
    ['online', dev(), 'Linux'],
    [
      'shared with me',
      dev({ mine: false, owner_name: '小王' }),
      '小王分享 · Linux',
    ],
    [
      'offline',
      dev({ online: false, last_seen: '2026-12-14T10:00:00Z' }),
      '最后在线 2 小时前',
    ],
    ['offline, never seen', dev({ online: false, error: '连不上' }), '连不上'],
    ['offline, nothing known', dev({ online: false }), 'Linux'],
  ] as const)('meta when %s', (_, d, want) => {
    expect(deviceMeta(d, now)).toBe(want);
  });
});

describe('device page', () => {
  it.each([
    ['家里的 4090', ''],
    ['  gpu-box  ', ''],
    ['x'.repeat(40), ''],
    ['四'.repeat(40), ''],
    ['', '设备名要 1–40 个字符'],
    ['   ', '设备名要 1–40 个字符'],
    ['x'.repeat(41), '设备名要 1–40 个字符'],
    ['a\tb', '设备名里不能有控制字符'],
  ])('name %j', (name, want) => {
    expect(deviceNameError(name)).toBe(want);
  });

  it.each([
    ['this device', dev({ local: true }), '本机'],
    [
      'shared with me',
      dev({ mine: false, owner_name: 'Alice' }),
      'Alice 分享给你',
    ],
    ['a server', dev({ kind: 'server' }), '服务器'],
    ['a phone', dev({ kind: 'phone' }), '手机'],
    ['another computer', dev({ kind: 'computer' }), ''],
  ] as const)('tag for %s', (_, d, want) => {
    expect(deviceTag(d)).toBe(want);
  });

  it.each([
    ['this device', dev({ local: true }), 'Linux'],
    [
      'relayed',
      dev({ path: 'server_relay', rtt_ms: 92.4 }),
      'Linux · 服务端中转 · 92 ms',
    ],
    [
      'direct, no round trip yet',
      dev({ path: 'direct' }),
      'Linux · 点对点直连',
    ],
    [
      'over a tailnet relay',
      dev({ path: 'tailnet_relay', rtt_ms: 0.4 }),
      'Linux · Tailscale 中转 · 1 ms',
    ],
    [
      'offline',
      dev({ online: false, last_seen: '2026-12-14T11:00:00Z', path: 'direct' }),
      '离线 · 最后在线 1 小时前',
    ],
  ] as const)('head line for %s', (_, d, want) => {
    expect(deviceHead(d, now)).toBe(want);
  });

  it.each([
    [
      { installed: true, managed_by: 'desktop' },
      '随桌面端安装 · 已设为开机自启',
    ],
    [
      { installed: true, managed_by: 'script' },
      '安装脚本安装 · 已设为开机自启',
    ],
    [{ installed: false, managed_by: 'manual' }, '手动运行 · 没有设为开机自启'],
  ] as const)('service %j', (svc, want) => {
    expect(serviceLabel(svc)).toBe(want);
  });

  it('allows relaying and the terminal unless switched off', () => {
    expect(relayAllowed({}, 'p1')).toBe(true);
    expect(relayAllowed({ relay_providers: { p1: true } }, 'p1')).toBe(true);
    expect(relayAllowed({ relay_providers: { p1: false } }, 'p1')).toBe(false);
    expect(relayAllowed({ relay_providers: { p1: false } }, 'p2')).toBe(true);
    expect(terminalAllowed({})).toBe(true);
    expect(terminalAllowed({ remote_terminal: false })).toBe(false);
    expect(pagesAllowed({})).toBe(true);
    expect(pagesAllowed({ remote_ports: false })).toBe(false);
  });
});

describe('topology', () => {
  const at = (name: string, over: Partial<Device> = {}) => {
    const d = dev(over);
    return { ...d, info: { ...d.info, device_id: name, name } };
  };
  const names = (ns: { d: Device }[]) => ns.map((n) => n.d.info.name);
  const list = [
    at('mbp', { local: true }),
    at('pixel', { path: 'server_relay', rtt_ms: 92, kind: 'phone' }),
    at('gpu', { path: 'direct', rtt_ms: 16.4 }),
    at('office', { path: 'tailnet_relay', rtt_ms: 48 }),
    at('nas', { online: false, last_seen: '2026-12-14T10:00:00Z' }),
    at('vm', { online: false }),
    at('alpha', { path: 'direct', rtt_ms: 3 }),
  ];

  it('groups the other devices by how this one reaches them', () => {
    const t = topology(list, now, true);
    expect(t.groups.map((g) => g.title)).toEqual([
      '直连',
      'Tailscale 中转',
      '服务端中转',
    ]);
    expect(t.groups.map((g) => names(g.nodes))).toEqual([
      ['alpha', 'gpu'],
      ['office'],
      ['pixel'],
    ]);
    expect(names(t.offline!.nodes)).toEqual(['nas', 'vm']);
    expect(t.offline!.nodes.map((n) => n.sub)).toEqual(['2 小时前', '离线']);
    expect(t.groups[0].nodes[0].sub).toBe('Linux');
  });

  it('labels each line with the way and the latest round trip', () => {
    expect(topoLabel(at('a', { path: 'direct', rtt_ms: 16.4 }))).toBe(
      '点对点 · 16 ms',
    );
    expect(topoLabel(at('a', { path: 'tailnet_relay', rtt_ms: 48 }))).toBe(
      'Tailscale 中转 · 48 ms',
    );
    expect(topoLabel(at('a', { path: 'server_relay' }))).toBe('服务端中转');
    expect(topoLabel(at('a'))).toBe('');
  });

  it('keeps online devices whose way is not known yet in their own group', () => {
    const t = topology([at('mbp', { local: true }), at('new')], now, true);
    expect(t.groups.map((g) => g.title)).toEqual(['连接方式未知']);
    expect(t.groups[0].nodes[0].label).toBe('');
  });

  it('spaces the columns evenly around this device', () => {
    const t = topology(list, now, true);
    const ys = t.groups.flatMap((g) => g.nodes.map((n) => n.y));
    expect(ys[1] - ys[0]).toBe(76);
    for (const g of t.groups) expect(g.nodes[0].y - g.y).toBe(40);
    expect(t.cy).toBe((ys[0] + ys[ys.length - 1]) / 2);
    const off = t.offline!.nodes.map((n) => n.y);
    expect(off[1] - off[0]).toBe(76);
    expect((off[0] + off[1]) / 2).toBe(t.cy);
    const tops = [t.offline!.y, ...t.groups.map((g) => g.y), t.cy - 70];
    expect(Math.min(...tops)).toBe(40);
    expect(t.height).toBe(
      Math.max(ys[ys.length - 1] + 30, off[1] + 30, t.cy + 100) + 40,
    );
  });

  it('keeps a tall offline column on the canvas', () => {
    const many = [
      at('mbp', { local: true }),
      at('gpu', { path: 'direct' }),
      ...['a', 'b', 'c', 'd', 'e', 'f'].map((n) => at(n, { online: false })),
    ];
    const t = topology(many, now, true);
    expect(t.offline!.y).toBe(40);
    expect(t.offline!.nodes[0].y).toBe(80);
    expect(t.height).toBe(t.offline!.nodes[5].y + 30 + 40);
  });

  it('folds the offline devices away when asked', () => {
    const t = topology(list, now, false);
    expect(t.offline).toBeNull();
    expect(t.hiddenOffline).toBe(2);
  });

  it('has nothing to draw without other devices', () => {
    const t = topology([at('mbp', { local: true })], now, true);
    expect(t.groups).toEqual([]);
    expect(t.offline).toBeNull();
  });

  const withAddresses = (
    d: Device,
    addresses: DeviceAddress[] | undefined,
    over: Partial<Device> = {},
  ): Device => ({ ...d, info: { ...d.info, addresses }, ...over });
  const tailnet = (ip: string): DeviceAddress => ({
    kind: 'tailnet',
    ip,
  });
  const lan = (ip: string, i: string): DeviceAddress => ({
    kind: 'lan',
    ip,
    interface: i,
  });
  const nodeOf = (t: ReturnType<typeof topology>, name: string) =>
    [...t.groups.flatMap((g) => g.nodes), ...(t.offline?.nodes ?? [])].find(
      (n) => n.d.info.name === name,
    )!;

  it('gives each online node one address to show, and a direct line the address it runs over', () => {
    const t = topology(
      [
        withAddresses(at('mbp', { local: true }), [tailnet('100.101.102.103')]),
        withAddresses(
          at('gpu'),
          [tailnet('fd7a:115c:a1e0::1'), lan('192.168.0.6', 'ens18')],
          { path: 'direct', rtt_ms: 16, direct_addr: '192.168.0.6:34599' },
        ),
        withAddresses(at('office'), [tailnet('100.68.12.9')], {
          path: 'server_relay',
          rtt_ms: 48,
          direct_addr: '192.168.0.6:34599',
        }),
        withAddresses(at('nas'), [tailnet('100.64.0.9')], {
          online: false,
          last_seen: '2026-12-14T10:00:00Z',
        }),
        at('old'),
      ],
      now,
      true,
    );
    expect(nodeOf(t, 'gpu').ip).toBe('192.168.0.6');
    expect(nodeOf(t, 'gpu').under).toBe('192.168.0.6:34599');
    // An address in use means nothing under a relayed line, whatever was left over.
    expect(nodeOf(t, 'office').ip).toBe('100.68.12.9');
    expect(nodeOf(t, 'office').under).toBe('');
    // An offline device's address may have changed by now; an old riftd reports none.
    expect(nodeOf(t, 'nas').ip).toBe('');
    expect(nodeOf(t, 'old').ip).toBe('');
  });

  it('leaves room under this device for its own address', () => {
    const bare = topology(
      [at('mbp', { local: true }), at('gpu', { path: 'direct' })],
      now,
      true,
    );
    const own = topology(
      [
        withAddresses(at('mbp', { local: true }), [tailnet('100.101.102.103')]),
        at('gpu', { path: 'direct' }),
      ],
      now,
      true,
    );
    expect(own.height).toBe(bare.height + 18);
  });
});

describe('preferredAddress', () => {
  const reporting = (addresses: DeviceAddress[] | undefined): Device => ({
    ...dev(),
    info: { ...dev().info, addresses },
  });
  const tailnet = (ip: string): DeviceAddress => ({ kind: 'tailnet', ip });
  const lan = (ip: string, i: string): DeviceAddress => ({
    kind: 'lan',
    ip,
    interface: i,
  });

  it('takes the tailnet IPv4 address', () => {
    expect(
      preferredAddress(
        reporting([
          tailnet('fd7a:115c:a1e0::6f12:a1c4'),
          tailnet('100.84.231.14'),
          lan('192.168.0.6', 'ens18'),
        ]),
      ),
    ).toBe('100.84.231.14');
  });

  it('falls back to the first interface address', () => {
    expect(
      preferredAddress(
        reporting([
          tailnet('fd7a:115c:a1e0::6f12:a1c4'),
          lan('192.168.0.6', 'ens18'),
          lan('10.7.7.5', 'utun5'),
        ]),
      ),
    ).toBe('192.168.0.6');
  });

  it('is empty without an IPv4 address to show', () => {
    expect(
      preferredAddress(reporting([tailnet('fd7a:115c:a1e0::6f12:a1c4')])),
    ).toBe('');
    expect(preferredAddress(reporting([]))).toBe('');
    expect(preferredAddress(reporting(undefined))).toBe('');
  });
});

describe('connectionText', () => {
  it('says the way, the round trip, the address a direct way runs over, and what the way means', () => {
    expect(
      connectionText(
        dev({ path: 'direct', rtt_ms: 13, direct_addr: '192.168.0.6:34599' }),
      ),
    ).toBe('点对点直连 · 13 ms · 192.168.0.6:34599 · 两台设备直接通信');
    expect(connectionText(dev({ path: 'direct', rtt_ms: 13 }))).toBe(
      '点对点直连 · 13 ms · 两台设备直接通信',
    );
    // Left over from a time it was direct: a relayed way has no address of its own.
    expect(
      connectionText(
        dev({
          path: 'server_relay',
          rtt_ms: 92,
          direct_addr: '192.168.0.6:34599',
        }),
      ),
    ).toBe('服务端中转 · 92 ms · 经服务端中转，通信全程加密，服务端看不到内容');
    expect(
      connectionText(
        dev({ path: undefined, direct_addr: '192.168.0.6:34599' }),
      ),
    ).toBe('');
  });
});
