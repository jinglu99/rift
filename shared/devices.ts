import { AGENT_ENV_KINDS } from './agentenv';
import { agentName } from './format';
import type {
  AgentInfo,
  AgentKind,
  ConnectionPath,
  Device,
  DeviceAddress,
  DeviceSettings,
  LocalAccount,
  ServiceInfo,
} from './types';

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

// ownMachines are the user's own devices that agents run on.
export const ownMachines = (list: Device[]): Device[] =>
  sortDevices(list).filter((d) => d.mine !== false && d.kind !== 'phone');

// noneThere is whether there are computers and all of them are away.
export const noneThere = (machines: Device[]): boolean =>
  machines.length > 0 && !machines.some((d) => d.online);

export type AgentAccount = {
  kind: AgentKind;
  on: { d: Device; a: AgentInfo }[];
};

// agentAccounts are the agents of the user's own devices that are online, each with the devices it can be signed in on;
// away are the devices that cannot be asked now (decision 0201).
export function agentAccounts(list: Device[]): {
  accounts: AgentAccount[];
  away: Device[];
} {
  const own = ownMachines(list);
  const accounts = AGENT_ENV_KINDS.map(({ kind }) => ({
    kind,
    on: own.flatMap((d) => {
      const a = d.online && d.info.agents?.find((x) => x.kind === kind);
      return a ? [{ d, a }] : [];
    }),
  }));
  return {
    accounts: accounts.filter((x) => x.on.length > 0),
    away: own.filter((d) => !d.online),
  };
}

export const agentsAwayNote = (away: Device[]) =>
  `${away.map((d) => d.info.name || d.info.device_id).join('、')} 不在线，上线后才能看到那里的 Agent 有没有登录。`;

// deviceOrder is the devices tasks can be on, in the order of the device list, this one first; known are those the list
// does not have yet.
export function deviceOrder(
  devices: Device[],
  known: string[],
  web: boolean,
): string[] {
  const listed = sortDevices(devices)
    .filter((d) => d.kind !== 'phone')
    .map((d) => (d.local ? '' : d.info.device_id));
  return [...new Set([...(web ? [] : ['']), ...listed, ...known])];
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

export type DeviceStatus = { text: string; tone: 'on' | 'off' };

// The one thing worth knowing about a device at a glance, shown at the end of its row. Whether its agents are signed in
// is said with the model providers instead (decision 0201).
export function deviceStatus(d: Device): DeviceStatus {
  if (!d.online) return { text: '离线', tone: 'off' };
  const n = d.info.load.running_tasks;
  if (n > 0) return { text: `${n} 个任务运行中`, tone: 'on' };
  if (d.kind === 'phone') return { text: '在线', tone: 'on' };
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

// Kept in step with the server's check on renames (decision 0109).
export const maxDeviceName = 40;

export function deviceNameError(name: string): string {
  const n = Array.from(name.trim()).length;
  if (n === 0 || n > maxDeviceName) return `设备名要 1–${maxDeviceName} 个字符`;
  if (/\p{Cc}/u.test(name.trim())) return '设备名里不能有控制字符';
  return '';
}

// The tag beside a device's name on its own page.
export function deviceTag(d: Device): string {
  if (d.local) return '本机';
  if (d.mine === false) return `${d.owner_name ?? '别人'} 分享给你`;
  if (d.kind === 'server') return '服务器';
  if (d.kind === 'phone') return '手机';
  return '';
}

export function pathName(path?: ConnectionPath): string {
  switch (path) {
    case 'direct':
      return '点对点直连';
    case 'tailnet_relay':
      return 'Tailscale 中转';
    case 'server_relay':
      return '服务端中转';
    default:
      return '';
  }
}

export const rttText = (ms?: number) =>
  ms === undefined ? '' : `${Math.max(1, Math.round(ms))} ms`;

// The line under a device's name on its own page: its system, and how this device reaches it.
export function deviceHead(d: Device, now: Date): string {
  if (!d.online) return deviceSubtitle(d, now);
  const parts = [d.info.platform ? platformName(d.info.platform) : ''];
  if (!d.local) parts.push(pathName(d.path), rttText(d.rtt_ms));
  return parts.filter(Boolean).join(' · ');
}

const managedBy = {
  desktop: '随桌面端安装',
  script: '安装脚本安装',
  manual: '手动运行',
} as const;

export function serviceLabel(s: ServiceInfo): string {
  return `${managedBy[s.managed_by]} · ${s.installed ? '已设为开机自启' : '没有设为开机自启'}`;
}

// The switches only record the ones turned off (decision 0111).
export const relayAllowed = (s: DeviceSettings, provider: string) =>
  s.relay_providers?.[provider] !== false;
export const terminalAllowed = (s: DeviceSettings) =>
  s.remote_terminal !== false;
export const pagesAllowed = (s: DeviceSettings) => s.remote_ports !== false;

export const keepAwakeText = {
  label: '插着电源时保持唤醒',
  note: '屏幕照常熄灭。用电池时照常睡眠，合上盖子也可能睡眠',
};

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

// connectionText is what the connection row on a device's page says: the way, the latest round trip, the address a
// direct way runs over, and what the way means.
export function connectionText(d: Device): string {
  return [
    pathName(d.path),
    rttText(d.rtt_ms),
    d.path === 'direct' ? d.direct_addr : undefined,
    pathDetail(d.path),
  ]
    .filter(Boolean)
    .join(' · ');
}

const isIPv4 = (ip: string) => /^\d{1,3}(\.\d{1,3}){3}$/.test(ip);

// preferredAddress is the one address worth showing where there is room for one: the device's tailnet IPv4 address,
// or else the first address of its interfaces (decision 0121).
export function preferredAddress(d: Device): string {
  const list = d.info.addresses ?? [];
  const v4 = (a: DeviceAddress) => isIPv4(a.ip);
  return (
    (
      list.find((a) => a.kind === 'tailnet' && v4(a)) ??
      list.find((a) => a.kind === 'lan' && v4(a))
    )?.ip ?? ''
  );
}

export function serverCapabilitiesLabel(a: LocalAccount): string {
  if (a.server_tailnet && a.server_relay)
    return '直连（Tailscale） / 服务端中转';
  if (a.server_tailnet) return '仅直连（Tailscale）';
  if (a.server_relay) return '仅服务端中转';
  return '—';
}

const topoWays: { path: ConnectionPath; title: string; line: string }[] = [
  { path: 'direct', title: '直连', line: '点对点' },
  { path: 'tailnet_relay', title: 'Tailscale 中转', line: 'Tailscale 中转' },
  { path: 'server_relay', title: '服务端中转', line: '服务端中转' },
];

// topoLabel is what the line from this device to d says: the way and the latest round trip.
export function topoLabel(d: Device): string {
  const way = topoWays.find((w) => w.path === d.path);
  return way ? [way.line, rttText(d.rtt_ms)].filter(Boolean).join(' · ') : '';
}

// under is the second line under label: the address a direct line runs over. ip is the device's preferredAddress.
export type TopoNode = {
  d: Device;
  y: number;
  sub: string;
  label: string;
  ip: string;
  under: string;
};
export type TopoGroup = { title: string; y: number; nodes: TopoNode[] };
export type Topology = {
  height: number;
  cy: number;
  offline: TopoGroup | null;
  hiddenOffline: number;
  groups: TopoGroup[];
};

const topoStep = 76;
const topoHead = 40;
const topoGap = 86;
const topoPad = 40;

// topology lays out how this device reaches each other one (decision 0111): offline ones in a column on the left,
// online ones on the right grouped by the way, both centred on this device; y values are canvas pixels.
export function topology(
  list: Device[],
  now: Date,
  showOffline: boolean,
): Topology {
  const others = sortDevices(list).filter((d) => !d.local);
  const off = others.filter((d) => !d.online);
  const on = others.filter((d) => d.online);
  const node = (d: Device, y: number): TopoNode => ({
    d,
    y,
    sub: d.online
      ? platformName(d.info.platform)
      : d.last_seen
        ? ago(d.last_seen, now)
        : '离线',
    label: topoLabel(d),
    // An offline device's address may have changed since it was last heard from, so it is not shown.
    ip: d.online ? preferredAddress(d) : '',
    under: d.path === 'direct' ? (d.direct_addr ?? '') : '',
  });
  const ways = [
    ...topoWays,
    { path: undefined, title: '连接方式未知', line: '' },
  ];
  const groups: TopoGroup[] = [];
  let y = 0;
  for (const w of ways) {
    const ds = on.filter((d) =>
      w.path ? d.path === w.path : !topoWays.some((x) => x.path === d.path),
    );
    if (!ds.length) continue;
    if (groups.length) y += topoGap;
    const g: TopoGroup = { title: w.title, y, nodes: [] };
    y += topoHead;
    ds.forEach((d, i) => g.nodes.push(node(d, y + i * topoStep)));
    y = g.nodes[g.nodes.length - 1].y;
    groups.push(g);
  }
  const ys = groups.flatMap((g) => g.nodes.map((n) => n.y));
  const mid = ys.length ? (ys[0] + ys[ys.length - 1]) / 2 : 0;
  const shown = showOffline ? off : [];
  const offline: TopoGroup | null = shown.length
    ? {
        title: '离线',
        y: 0,
        nodes: shown.map((d, i) =>
          node(d, mid + (i - (shown.length - 1) / 2) * topoStep),
        ),
      }
    : null;
  if (offline) offline.y = offline.nodes[0].y - topoHead;
  const tops = [
    mid - 70,
    ...groups.map((g) => g.y),
    ...(offline ? [offline.y] : []),
  ];
  const shift = topoPad - Math.min(...tops);
  for (const g of [...groups, ...(offline ? [offline] : [])]) {
    g.y += shift;
    for (const n of g.nodes) n.y += shift;
  }
  // This device's own address, when it has one, is a third line under its name.
  const me = list.find((d) => d.local);
  const bottoms = [
    mid + shift + 100 + (me && preferredAddress(me) ? 18 : 0),
    ...[...groups, ...(offline ? [offline] : [])].map(
      (g) => g.nodes[g.nodes.length - 1].y + 30,
    ),
  ];
  return {
    height: Math.max(...bottoms) + topoPad,
    cy: mid + shift,
    offline,
    hiddenOffline: off.length - shown.length,
    groups,
  };
}
