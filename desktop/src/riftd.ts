import crypto from 'node:crypto';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import { variant } from './variant';

export function defaultSocketPath(): string {
  return (
    process.env.RIFTD_SOCKET ??
    path.join(os.homedir(), variant.dataDir, 'riftd.sock')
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
    // Node sends a DELETE body without chunking, so its length must be given or riftd reads no body.
    const buf =
      payload === undefined ? undefined : Buffer.from(payload, 'utf8');
    const req = http.request(
      {
        socketPath,
        path: urlPath,
        method,
        headers:
          buf !== undefined
            ? {
                'Content-Type': 'application/json',
                'Content-Length': String(buf.length),
              }
            : {},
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
    req.end(buf);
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

function escapeHeaderValue(v: string): string {
  return v.replace(/[\r\n"]/g, '_');
}

export function riftdUpload<T>(
  urlPath: string,
  file: { name: string; mime?: string; data: Buffer },
  socketPath = defaultSocketPath(),
): Promise<Reply<T>> {
  return new Promise((resolve) => {
    const boundary = `----rift-${crypto.randomBytes(12).toString('hex')}`;
    const filename = escapeHeaderValue(file.name || 'attachment');
    const mime = escapeHeaderValue(file.mime || 'application/octet-stream');
    const head = Buffer.from(
      `--${boundary}\r\nContent-Disposition: form-data; name="file"; filename="${filename}"\r\nContent-Type: ${mime}\r\n\r\n`,
      'utf8',
    );
    const tail = Buffer.from(`\r\n--${boundary}--\r\n`, 'utf8');
    const body = Buffer.concat([head, file.data, tail]);
    const req = http.request(
      {
        socketPath,
        path: urlPath,
        method: 'POST',
        headers: {
          'Content-Type': `multipart/form-data; boundary=${boundary}`,
          'Content-Length': String(body.length),
        },
      },
      (res) => {
        let text = '';
        res.setEncoding('utf8');
        res.on('data', (c) => (text += c));
        res.on('end', () => {
          const status = res.statusCode ?? 0;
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
    req.end(body);
  });
}

export function riftdDownload(
  urlPath: string,
  socketPath = defaultSocketPath(),
): Promise<Reply<{ mime: string; data: Buffer }>> {
  return new Promise((resolve) => {
    const req = http.request(
      {
        socketPath,
        path: urlPath,
        method: 'GET',
      },
      (res) => {
        const chunks: Buffer[] = [];
        res.on('data', (c: Buffer) => chunks.push(c));
        res.on('end', () => {
          const status = res.statusCode ?? 0;
          const buf = Buffer.concat(chunks);
          if (status >= 200 && status < 300) {
            const mime = String(
              res.headers['content-type'] ?? 'application/octet-stream',
            );
            resolve({ ok: true, status, data: { mime, data: buf } });
            return;
          }
          const text = buf.toString('utf8');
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
    req.end();
  });
}
