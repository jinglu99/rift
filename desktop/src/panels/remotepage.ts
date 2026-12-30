import {
  hereUrl,
  isLocalUrl,
  portOf,
  thereUrl,
} from '../../../shared/localpage';
import type { PortPage } from '../../../shared/routes';
import type { PortMap } from '../../../shared/types';
import type { Reply } from '../riftd';

export type Opened =
  | { ok: true; url: string; map?: PortMap }
  // full means as many ports are open here as there may be.
  | { ok: false; error: string; full?: boolean };

export type OpenPort = (
  device: string,
  port: number,
  page?: PortPage,
) => Promise<Reply<PortMap>>;

// openHere makes a page of a task on device reachable on this computer; pages of the network, and those of a task here,
// are reachable as they are. task is the one whose page it is, when that is known.
export async function openHere(
  openPort: OpenPort,
  device: string,
  url: string,
  task?: string,
): Promise<Opened> {
  if (device === '' || !isLocalUrl(url)) return { ok: true, url };
  const r = await openPort(device, portOf(url), {
    task,
    https: new URL(url).protocol === 'https:',
  });
  if (r.ok) return { ok: true, url: hereUrl(url, r.data), map: r.data };
  return {
    ok: false,
    error: r.error,
    ...(r.status === 429 ? { full: true } : {}),
  };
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
