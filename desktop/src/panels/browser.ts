import { externalUrl } from '../links';

// Hosts that only make sense on this computer, so a bare "localhost:3000" opens over http.
const localHost =
  /^(localhost|[^/:]+\.localhost|127(\.\d{1,3}){3}|0\.0\.0\.0|\[::1\])(:\d+)?(\/|$)/i;

// browserUrl turns what was typed in the address bar into an http(s) address, or null.
export function browserUrl(input: string): string | null {
  const s = input.trim();
  if (!s) return null;
  if (s.includes('://')) return externalUrl(s);
  // "localhost:3000" also looks like a scheme; anything else with one is not a web page.
  if (!localHost.test(s) && /^[a-z][a-z0-9+.-]*:(?!\d)/i.test(s)) return null;
  if (/\s/.test(s)) return null;
  return externalUrl(`${localHost.test(s) ? 'http' : 'https'}://${s}`);
}

// isLocalUrl is true for http(s) pages served by this computer, which the side browser can show.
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

export const browserKey = (device: string, id: string) =>
  `rift.browser.${device}/${id}`;

// loadAddress is the page this task last had open; anything but an http(s) string is ignored.
export function loadAddress(
  s: Pick<Storage, 'getItem'>,
  key: string,
): string | null {
  try {
    return externalUrl(s.getItem(key));
  } catch {
    return null;
  }
}

export function saveAddress(
  s: Pick<Storage, 'setItem'>,
  key: string,
  url: string,
): void {
  try {
    s.setItem(key, url);
  } catch {
    // The page still opens this time when storage is full or unavailable.
  }
}
