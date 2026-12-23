import type { Reply } from '../riftd';
import type { Route } from '../../../shared/routes';

export type Fetch = (url: string, init?: RequestInit) => Promise<Response>;

// Everything the web app asks goes to rift-server's web gateway under this prefix (decision 0076).
export const BASE = '/web/api';

const gatewayOwn = new Set([
  '/v1/account',
  '/v1/login',
  '/v1/logout',
  '/v1/devices',
]);

// webUrl maps a riftd path to the gateway; null for this-computer routes the web has no device for.
export function webUrl(path: string): string | null {
  const bare = path.split('?')[0];
  if (
    gatewayOwn.has(bare) ||
    path.startsWith('/v1/devices/') ||
    path.startsWith('/v1/account/server/')
  )
    return BASE + path;
  return null;
}

export const noLocal = {
  ok: false,
  status: 404,
  error: '网页版没有“本机”，请选一台设备',
} as const;

// The gateway refuses writes without this header, which a cross-site form cannot send.
const writeHeaders = (json: boolean): Record<string, string> =>
  json
    ? { 'X-Rift-Web': '1', 'Content-Type': 'application/json' }
    : { 'X-Rift-Web': '1' };

async function reply<T>(res: Response): Promise<Reply<T>> {
  const status = res.status;
  if (status === 204) return { ok: true, status, data: undefined as T };
  const text = await res.text();
  let data: unknown;
  try {
    data = JSON.parse(text);
  } catch {
    return { ok: false, status, error: `服务端 ${status}: ${text.trim()}` };
  }
  if (status >= 200 && status < 300)
    return { ok: true, status, data: data as T };
  const msg = (data as { error?: string } | null)?.error;
  return { ok: false, status, error: msg ?? `服务端 ${status}`, data };
}

// WebClient sends Rift calls to the gateway and reports whether rift-server answers at all.
export class WebClient {
  constructor(
    private readonly fetch: Fetch,
    private readonly reachable: (up: boolean) => void = () => {},
  ) {}

  private async send(url: string, init: RequestInit): Promise<Response | null> {
    try {
      const res = await this.fetch(url, {
        credentials: 'same-origin',
        ...init,
      });
      this.reachable(true);
      return res;
    } catch {
      this.reachable(false);
      return null;
    }
  }

  async request<T>(r: Route): Promise<Reply<T>> {
    const url = webUrl(r.path);
    if (!url) return noLocal;
    const json = r.body !== undefined;
    const res = await this.send(url, {
      method: r.method,
      headers: r.method === 'GET' ? {} : writeHeaders(json),
      body: json ? JSON.stringify(r.body) : undefined,
    });
    if (!res) return { ok: false, status: 0, error: '连不上 Rift 服务端' };
    return reply<T>(res);
  }

  async upload<T>(
    path: string,
    file: { name: string; mime?: string; data: Uint8Array },
  ): Promise<Reply<T>> {
    const url = webUrl(path);
    if (!url) return noLocal;
    const form = new FormData();
    form.append(
      'file',
      new Blob([file.data as Uint8Array<ArrayBuffer>], {
        type: file.mime || 'application/octet-stream',
      }),
      file.name || 'attachment',
    );
    const res = await this.send(url, {
      method: 'POST',
      headers: writeHeaders(false),
      body: form,
    });
    if (!res) return { ok: false, status: 0, error: '连不上 Rift 服务端' };
    return reply<T>(res);
  }

  async download(
    path: string,
  ): Promise<Reply<{ mime: string; data: Uint8Array }>> {
    const url = webUrl(path);
    if (!url) return noLocal;
    const res = await this.send(url, { method: 'GET' });
    if (!res) return { ok: false, status: 0, error: '连不上 Rift 服务端' };
    if (!res.ok) return reply(res);
    const mime = res.headers.get('Content-Type') ?? 'application/octet-stream';
    return {
      ok: true,
      status: res.status,
      data: { mime, data: new Uint8Array(await res.arrayBuffer()) },
    };
  }
}
