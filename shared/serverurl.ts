// Same rule as riftd's serverclient.CheckServerURL (decision 0063); checking here only spares a round trip.
export function checkServerURL(raw: string): string | null {
  let u: URL;
  try {
    u = new URL(raw.trim());
  } catch {
    return '服务端地址格式不对，应为 https://…';
  }
  if (u.protocol === 'https:') return null;
  if (u.protocol === 'http:' && plainHTTPHost(u.hostname)) return null;
  return '服务端地址要以 https:// 开头（局域网地址可以用 http://）';
}

// Only literal loopback and private-network IPs: a host name may resolve anywhere.
function plainHTTPHost(host: string): boolean {
  if (host === 'localhost') return true;
  const v4 = /^(\d{1,3})\.(\d{1,3})\.\d{1,3}\.\d{1,3}$/.exec(host);
  if (v4) {
    const a = Number(v4[1]);
    const b = Number(v4[2]);
    return (
      a === 127 ||
      a === 10 ||
      (a === 172 && b >= 16 && b <= 31) ||
      (a === 192 && b === 168)
    );
  }
  if (!host.startsWith('[') || !host.endsWith(']')) return false;
  const v6 = host.slice(1, -1).toLowerCase();
  if (v6 === '::1') return true;
  const first = /^([0-9a-f]{1,4}):/.exec(v6);
  return first !== null && (parseInt(first[1], 16) & 0xfe00) === 0xfc00;
}
