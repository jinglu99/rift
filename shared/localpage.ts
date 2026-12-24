import type { PortMap } from './types';

// Hosts that only make sense on the device that serves the page.
export const localHost =
  /^(localhost|[^/:]+\.localhost|127(\.\d{1,3}){3}|0\.0\.0\.0|\[::1\])(:\d+)?(\/|$)/i;

// isLocalUrl is true for http(s) pages served by the device they are named on.
export function isLocalUrl(url: string): boolean {
  try {
    const u = new URL(url);
    return (
      (u.protocol === 'http:' || u.protocol === 'https:') &&
      localHost.test(`${u.host}/`)
    );
  } catch {
    return false;
  }
}

// portOf is the port a local page is served on.
export function portOf(url: string): number {
  const u = new URL(url);
  return Number(u.port) || (u.protocol === 'https:' ? 443 : 80);
}

// hereUrl is where another device's local page is reached on this one, through its mapping (decision 0167).
export function hereUrl(url: string, map: PortMap): string {
  const u = new URL(url);
  // A mapping listens on 127.0.0.1 and ::1 only; names under .localhost lead there too and the page may go by them.
  if (/^(127\.|0\.0\.0\.0$)/.test(u.hostname)) u.hostname = '127.0.0.1';
  u.port = String(map.local_port);
  return u.href;
}

// thereUrl undoes hereUrl: the address the page has on its own device.
export function thereUrl(url: string, map: PortMap): string {
  const u = new URL(url);
  u.port = String(map.port);
  return u.href;
}
