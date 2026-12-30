import { ownMachines } from './devices';
import type { Device, PortGrant, PortMap } from './types';

// The most ports a device keeps open at once, as portmap.maxMaps says.
export const MAX_PORTS = 16;

// How this device is called where the list of its ports is shown.
export type Here = '这台电脑' | '这台手机';

export type PortRow = { map: PortMap; closed: boolean };
export type PortGroup = {
  device: string;
  name: string;
  kind?: string;
  online: boolean;
  rows: PortRow[];
};

const same = (a: PortMap, b: PortMap) =>
  a.device_id === b.device_id && a.port === b.port;

// portGroups puts the ports below the devices they are on. closed are those just closed by hand, which stay in their
// place to be opened again until something is.
export function portGroups(
  maps: PortMap[],
  closed: PortMap[],
  devices: Device[],
): PortGroup[] {
  const rows: PortRow[] = [
    ...maps.map((map) => ({ map, closed: false })),
    ...closed
      .filter((c) => !maps.some((m) => same(m, c)))
      .map((map) => ({ map, closed: true })),
  ].sort((a, b) => a.map.port - b.map.port);
  const ids = [...new Set(rows.map((r) => r.map.device_id))];
  return ids
    .map((id) => {
      const d = devices.find((x) => x.info.device_id === id);
      return {
        device: id,
        name:
          d?.mine === false && d.owner_name
            ? `${d.owner_name}的 ${d.info.name || id}`
            : d?.info.name || id,
        kind: d?.kind,
        online: !!d?.online,
        rows: rows.filter((r) => r.map.device_id === id),
      };
    })
    .sort((a, b) => a.name.localeCompare(b.name));
}

// portAddress is where the page is opened on this device.
export const portAddress = (m: PortMap): string =>
  `${m.https ? 'https' : 'http'}://localhost:${m.local_port}/`;

export const movedText = (m: PortMap, here: Here): string =>
  m.local_port === m.port
    ? ''
    : `${here}的 ${m.port} 被占用，换成了 ${m.local_port}`;

// stateText says whether a port is in use and when it closes; '' when an older riftd does not tell.
export function stateText(m: PortMap, now: Date): string {
  if (m.connected) return '有网页连着，不会自动关';
  if (!m.closes_at) return '';
  const minutes = Math.ceil((Date.parse(m.closes_at) - now.getTime()) / 60_000);
  return minutes > 0
    ? `没有网页连着，${minutes} 分钟后自动关`
    : '没有网页连着，马上自动关';
}

export type CloseAll = {
  title: string;
  body: string;
  // Those nothing is connected to, when there are any besides those something is.
  idle: PortMap[];
};

// closeAllAsk is what to ask before closing every port, or null when nobody would notice.
export function closeAllAsk(
  maps: PortMap[],
  titleOf: (m: PortMap) => string | undefined,
  here: Here,
): CloseAll | null {
  const idle = maps.filter((m) => !m.connected && m.closes_at);
  const used = maps.filter((m) => !idle.includes(m));
  if (!used.length) return null;
  const names = [
    ...new Set(
      used.map((m) => {
        const t = titleOf(m);
        return t ? `「${t}」` : `端口 ${m.port} `;
      }),
    ),
  ];
  const who =
    names.length > 2
      ? `${names.slice(0, 2).join('、')}等 ${used.length} 个`
      : names.join('、');
  return {
    title: `关掉${here}上的 ${maps.length} 个转发？`,
    body: `${who}的网页正连着，关掉后会断开。对方设备上的服务不受影响，要看时再点一次网址就行。`,
    idle,
  };
}

// What one of the user's own devices has opened to others, or why that cannot be told.
export type Opened = {
  device: string;
  name: string;
  grants: PortGrant[];
  // Not told, for this reason.
  why?: string;
};

// openers are the devices to ask what they have opened to others; '' is this one.
export const openers = (devices: Device[]) =>
  ownMachines(devices).map((d) => ({
    device: d.local ? '' : d.info.device_id,
    name: d.info.name || d.info.device_id,
    // Nothing to ask of one that is away or speaks another version.
    away: !d.online,
    error: d.error ?? '',
  }));

export type Opener = ReturnType<typeof openers>[number];

type Read =
  | { ok: true; data: { grants: PortGrant[] } }
  | { ok: false; status: number; error: string };

// openedBy puts together what a device answered; read is null for one that was not asked.
export function openedBy(o: Opener, read: Read | null): Opened {
  const { device, name } = o;
  if (o.away)
    return {
      device,
      name,
      grants: [],
      why: `${name}离线，看不到它开放了什么`,
    };
  if (read?.ok) return { device, name, grants: read.data.grants };
  const why =
    !read || read.status !== 404
      ? `看不到${name}开放了什么：${o.error || read?.error || '没有回应'}`
      : `${name}的 Rift 版本太旧，看不到它开放了什么，请先更新`;
  return { device, name, grants: [], why };
}

// openedNone is said when no device told of a page opened to others: that some did not tell must not read as none.
export const openedNone = (list: Opened[]): string =>
  list.some((o) => o.why)
    ? '在线的设备没有开放给别人的网页'
    : '没有开放给别人的网页';
