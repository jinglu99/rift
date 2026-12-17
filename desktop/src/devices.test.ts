import { describe, expect, it } from 'vitest';
import {
  agentLabel,
  agentStatus,
  ago,
  deviceSubtitle,
  meters,
  pathBadge,
  pathDetail,
  serverCapabilitiesLabel,
  platformName,
  sortDevices,
  summary,
} from '../../shared/devices';
import type { Device } from '../../shared/types';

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
