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

// byHand is a port nobody knows the page of: the user asked for it by its number, and it is often no page at all.
export const byHand = (m: PortMap): boolean => !!m.manual && !m.task_id;

// copyText is what a program is told to connect to, or a browser to open.
export const copyText = (m: PortMap): string =>
  byHand(m) ? `localhost:${m.local_port}` : portAddress(m);

// pageOf is what to say of the page when its port is asked for again.
export const pageOf = (m: PortMap) => ({
  task: m.task_id,
  https: m.https,
  manual: m.manual,
});

export const movedText = (m: PortMap, here: Here): string =>
  m.local_port === m.port
    ? ''
    : `${here}的 ${m.port} 被占用，换成了 ${m.local_port}`;

// stateText says whether a port is in use and when it closes; '' when an older riftd does not tell.
export function stateText(m: PortMap, now: Date): string {
  if (m.connected) return `有${byHand(m) ? '程序' : '网页'}连着，不会自动关`;
  if (!m.closes_at) return '';
  const minutes = Math.ceil((Date.parse(m.closes_at) - now.getTime()) / 60_000);
  return minutes > 0
    ? `现在没有连接，${minutes} 分钟后自动关`
    : '现在没有连接，马上自动关';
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
        return t ? `「${t}」的网页` : `端口 ${m.port} `;
      }),
    ),
  ];
  const who =
    names.length > 2
      ? `${names.slice(0, 2).join('、')}等 ${used.length} 个`
      : names.join('、');
  return {
    title: `关掉${here}上的 ${maps.length} 个转发？`,
    body: `${who}正连着，关掉后会断开。对方设备上的服务不受影响，要用时再打开就行。`,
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

// What the device says when its owner turned this off (decision 0167).
export const PORTS_OFF = '这台设备不允许从其他设备打开本机网页';

// The ports the user asked for by number on this device, the latest first; only for filling the form in again.
export type Added = { device: string; port: number };
const ADDED = 'rift.ports.added';
const KEPT = 8;

type Kept = {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
};

export function loadAdded(kept: Kept): Added[] {
  try {
    const list: unknown = JSON.parse(kept.getItem(ADDED) ?? '[]');
    return Array.isArray(list)
      ? list.filter(
          (x): x is Added =>
            typeof x?.device === 'string' && Number.isInteger(x?.port),
        )
      : [];
  } catch {
    return [];
  }
}

export function saveAdded(kept: Kept, a: Added): void {
  const rest = loadAdded(kept).filter(
    (x) => x.device !== a.device || x.port !== a.port,
  );
  kept.setItem(ADDED, JSON.stringify([a, ...rest].slice(0, KEPT)));
}

// addable are the user's other computers and servers, a port of which can be asked for.
export const addable = (devices: Device[]) =>
  ownMachines(devices)
    .filter((d) => !d.local)
    .map((d) => ({
      id: d.info.device_id,
      name: d.info.name || d.info.device_id,
      online: d.online,
    }));

// addFirst is the device the form starts with: the last one used, or else the first there is.
export function addFirst(
  added: Added[],
  list: ReturnType<typeof addable>,
): string {
  const on = list.filter((d) => d.online);
  const last = on.find((d) => d.id === added[0]?.device);
  return (last ?? on[0])?.id ?? '';
}

// addAgain is the latest one that is not open now and could be.
export const addAgain = (
  added: Added[],
  list: ReturnType<typeof addable>,
  maps: PortMap[],
): (Added & { name: string }) | undefined =>
  added.flatMap((a) => {
    const d = list.find((x) => x.id === a.device && x.online);
    const open = maps.some(
      (m) => m.device_id === a.device && m.port === a.port,
    );
    return d && !open ? [{ ...a, name: d.name }] : [];
  })[0];
