import { agentName } from './format';
import type { AgentInfo, ConnectionPath, Device, LocalAccount } from './types';

export function platformName(platform: string): string {
  const os = platform.split('/')[0];
  return (
    { darwin: 'macOS', linux: 'Linux', windows: 'Windows' }[os] ?? platform
  );
}

// "x 分钟前" for the offline line; coarser than the sidebar's relativeTime.
export function ago(iso: string, now: Date): string {
  const mins = Math.floor((now.getTime() - new Date(iso).getTime()) / 60_000);
  if (mins < 1) return '刚刚';
  if (mins < 60) return `${mins} 分钟前`;
  if (mins < 60 * 24) return `${Math.floor(mins / 60)} 小时前`;
  return `${Math.floor(mins / 60 / 24)} 天前`;
}

export function deviceSubtitle(d: Device, now: Date): string {
  if (!d.online) {
    const parts = ['离线'];
    if (d.last_seen) parts.push(`最后在线 ${ago(d.last_seen, now)}`);
    else if (d.error) parts.push(d.error);
    return parts.join(' · ');
  }
  const parts: string[] = [];
  if (d.local) parts.push('本机');
  if (d.info.platform) parts.push(platformName(d.info.platform));
  const n = d.info.load.running_tasks;
  parts.push(n > 0 ? `${n} 个任务运行中` : '空闲');
  return parts.join(' · ');
}

export type Meter = {
  label: string;
  value: string;
  percent: number;
  hot: boolean;
};

const HOT = 80;

export function meters(d: Device): Meter[] {
  const l = d.info.load;
  const mem = l.mem_total > 0 ? (l.mem_used / l.mem_total) * 100 : 0;
  const gb = (v: number) => String(Math.round(v));
  return [
    { label: 'CPU', value: `${Math.round(l.cpu)}%`, percent: l.cpu },
    {
      label: '内存',
      value: l.mem_total > 0 ? `${gb(l.mem_used)}/${gb(l.mem_total)}G` : '—',
      percent: mem,
    },
    { label: '磁盘', value: `${Math.round(l.disk)}%`, percent: l.disk },
  ].map((m) => ({
    ...m,
    percent: Math.max(0, Math.min(100, Math.round(m.percent))),
    hot: m.percent >= HOT,
  }));
}

export function agentStatus(a: AgentInfo): { text: string; warn: boolean } {
  if (!a.installed) return { text: '未安装', warn: false };
  if (!a.logged_in) return { text: '未登录', warn: true };
  return { text: '已登录', warn: false };
}

export function agentLabel(a: AgentInfo): string {
  return agentName[a.kind];
}

// Local device first, then online ones, then by name.
export function sortDevices(list: Device[]): Device[] {
  return [...list].sort(
    (a, b) =>
      Number(b.local) - Number(a.local) ||
      Number(b.online) - Number(a.online) ||
      a.info.name.localeCompare(b.info.name),
  );
}

export function summary(list: Device[]): string {
  const on = list.filter((d) => d.online).length;
  return `${list.length} 台设备，${on} 台在线`;
}

export function deviceCounts(list: Device[]): {
  online: number;
  offline: number;
  running: number;
} {
  const on = list.filter((d) => d.online);
  return {
    online: on.length,
    offline: list.length - on.length,
    running: on.reduce((n, d) => n + d.info.load.running_tasks, 0),
  };
}

export type DeviceStatus = { text: string; tone: 'on' | 'off' | 'warn' };

// The one thing worth knowing about a device at a glance, shown at the end of its row.
export function deviceStatus(d: Device): DeviceStatus {
  if (!d.online) return { text: '离线', tone: 'off' };
  const n = d.info.load.running_tasks;
  if (n > 0) return { text: `${n} 个任务运行中`, tone: 'on' };
  if (d.kind === 'phone') return { text: '在线', tone: 'on' };
  const installed = (d.info.agents ?? []).filter((a) => a.installed);
  if (installed.length > 0 && !installed.some((a) => a.logged_in)) {
    const text =
      installed.length === 1
        ? `${agentLabel(installed[0])} 未登录`
        : 'Agent 都未登录';
    return { text, tone: 'warn' };
  }
  return { text: '空闲', tone: 'on' };
}

// The grey line under a device's name in the list.
export function deviceMeta(d: Device, now: Date): string {
  const os = d.info.platform ? platformName(d.info.platform) : '';
  if (!d.online) {
    if (d.last_seen) return `最后在线 ${ago(d.last_seen, now)}`;
    return d.error || os;
  }
  if (d.mine === false && d.owner_name)
    return [`${d.owner_name}分享`, os].filter(Boolean).join(' · ');
  return os;
}

export function pathBadge(path?: ConnectionPath): string {
  if (path === 'direct') return '直连';
  if (path === 'tailnet_relay' || path === 'server_relay') return '中转';
  return '';
}

export function pathDetail(path?: ConnectionPath): string {
  switch (path) {
    case 'direct':
      return '两台设备直接通信';
    case 'tailnet_relay':
      return '经公共中转节点连接，通信全程加密';
    case 'server_relay':
      return '经服务端中转，通信全程加密，服务端看不到内容';
    default:
      return '';
  }
}

export function serverCapabilitiesLabel(a: LocalAccount): string {
  if (a.server_tailnet && a.server_relay)
    return '直连（Tailscale） / 服务端中转';
  if (a.server_tailnet) return '仅直连（Tailscale）';
  if (a.server_relay) return '仅服务端中转';
  return '—';
}
