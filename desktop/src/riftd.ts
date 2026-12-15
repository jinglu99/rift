import http from 'node:http';
import os from 'node:os';
import path from 'node:path';

export function defaultSocketPath(): string {
  return (
    process.env.RIFTD_SOCKET ?? path.join(os.homedir(), '.rift', 'riftd.sock')
  );
}

// Crosses IPC as a plain object: Electron drops custom fields from thrown errors.
export type Reply<T> =
  | { ok: true; status: number; data: T }
  | { ok: false; status: number; error: string; data?: unknown };

export function riftdRequest<T>(
  method: string,
  urlPath: string,
  body?: unknown,
  socketPath = defaultSocketPath(),
): Promise<Reply<T>> {
  return new Promise((resolve) => {
    const payload = body === undefined ? undefined : JSON.stringify(body);
    const req = http.request(
      {
        socketPath,
        path: urlPath,
        method,
        headers: payload ? { 'Content-Type': 'application/json' } : {},
      },
      (res) => {
        let text = '';
        res.setEncoding('utf8');
        res.on('data', (c) => (text += c));
        res.on('end', () => {
          const status = res.statusCode ?? 0;
          if (status === 204) {
            resolve({ ok: true, status, data: undefined as T });
            return;
          }
          let data: unknown;
          try {
            data = JSON.parse(text);
          } catch {
            resolve({
              ok: false,
              status,
              error: `riftd ${status}: ${text.trim()}`,
            });
            return;
          }
          if (status >= 200 && status < 300) {
            resolve({ ok: true, status, data: data as T });
            return;
          }
          const msg = (data as { error?: string } | null)?.error;
          resolve({ ok: false, status, error: msg ?? `riftd ${status}`, data });
        });
      },
    );
    req.on('error', (e) =>
      resolve({
        ok: false,
        status: 0,
        error: `连不上本机后台服务 riftd：${e.message}`,
      }),
    );
    req.end(payload);
  });
}

export async function riftdGet<T>(
  urlPath: string,
  socketPath = defaultSocketPath(),
): Promise<T> {
  const r = await riftdRequest<T>('GET', urlPath, undefined, socketPath);
  if (!r.ok) throw new Error(r.error);
  return r.data;
}
