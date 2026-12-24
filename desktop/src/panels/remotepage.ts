import {
  hereUrl,
  isLocalUrl,
  portOf,
  thereUrl,
} from '../../../shared/localpage';
import type { PortMap } from '../../../shared/types';
import type { Reply } from '../riftd';

export type Opened =
  | { ok: true; url: string; map?: PortMap }
  | { ok: false; error: string };

export type OpenPort = (
  device: string,
  port: number,
) => Promise<Reply<PortMap>>;

// openHere makes a page of a task on device reachable on this computer; pages of the network, and those of a task here,
// are reachable as they are.
export async function openHere(
  openPort: OpenPort,
  device: string,
  url: string,
): Promise<Opened> {
  if (device === '' || !isLocalUrl(url)) return { ok: true, url };
  const r = await openPort(device, portOf(url));
  return r.ok
    ? { ok: true, url: hereUrl(url, r.data), map: r.data }
    : { ok: false, error: r.error };
}

// shownUrl is what the address bar says for the page at url: its address on its own device. null means a page linked to
// a port of that device that is not reachable here yet.
export function shownUrl(
  device: string,
  url: string,
  maps: Iterable<PortMap>,
): string | null {
  if (device === '' || !isLocalUrl(url)) return url;
  const port = portOf(url);
  for (const m of maps) if (m.local_port === port) return thereUrl(url, m);
  return null;
}
