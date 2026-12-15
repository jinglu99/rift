export type JoinLink = { server: string; code: string };

// Reads the phone join link the desktop shows as a QR code: rift://join?code=<code>&server=<url>.
export function parseJoinLink(text: string): JoinLink | null {
  const m = /^rift:\/\/join\/?\?(.*)$/.exec(text.trim());
  if (!m) return null;
  const params: Record<string, string> = {};
  for (const part of m[1].split('&')) {
    const [k, v = ''] = part.split('=');
    try {
      params[decodeURIComponent(k)] = decodeURIComponent(v.replace(/\+/g, ' '));
    } catch {
      return null;
    }
  }
  return checkJoinLink(params.server, params.code);
}

// Also used for deep-link route params, which arrive already decoded.
export function checkJoinLink(server: unknown, code: unknown): JoinLink | null {
  if (typeof server !== 'string' || typeof code !== 'string') return null;
  if (!/^https?:\/\/[^\s/?#]+/.test(server) || !/^[\w-]+$/.test(code)) {
    return null;
  }
  return { server: server.replace(/\/+$/, ''), code };
}

export function joinLinkString(l: JoinLink): string {
  return `rift://join?code=${encodeURIComponent(l.code)}&server=${encodeURIComponent(l.server)}`;
}
