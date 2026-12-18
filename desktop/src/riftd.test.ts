import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import {
  defaultSocketPath,
  riftdDownload,
  riftdGet,
  riftdRequest,
  riftdUpload,
} from './riftd';

const servers: http.Server[] = [];
const dirs: string[] = [];

function serve(handler: http.RequestListener): Promise<string> {
  // Short dir: macOS caps unix socket paths at 104 bytes.
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rift'));
  dirs.push(dir);
  const socket = path.join(dir, 's.sock');
  const server = http.createServer(handler);
  servers.push(server);
  return new Promise((resolve) => server.listen(socket, () => resolve(socket)));
}

afterEach(async () => {
  await Promise.all(
    servers.splice(0).map((s) => new Promise((r) => s.close(r))),
  );
  for (const d of dirs.splice(0))
    fs.rmSync(d, { recursive: true, force: true });
});

describe('riftdGet', () => {
  it('parses a 200 JSON body', async () => {
    const socket = await serve((req, res) => {
      res.end(JSON.stringify({ path: req.url }));
    });
    await expect(riftdGet('/v1/info', socket)).resolves.toEqual({
      path: '/v1/info',
    });
  });

  it('rejects with the status and body on non-200', async () => {
    const socket = await serve((_req, res) => {
      res.statusCode = 403;
      res.end('forbidden\n');
    });
    await expect(riftdGet('/v1/info', socket)).rejects.toThrow(
      'riftd 403: forbidden',
    );
  });

  it('rejects on a body that is not JSON', async () => {
    const socket = await serve((_req, res) => res.end('<html>'));
    await expect(riftdGet('/v1/info', socket)).rejects.toThrow(
      'riftd 200: <html>',
    );
  });

  it('rejects when riftd is not running', async () => {
    const missing = path.join(os.tmpdir(), 'rift-missing.sock');
    await expect(riftdGet('/v1/info', missing)).rejects.toThrow(/ENOENT/);
  });
});

describe('riftdRequest', () => {
  it('sends JSON and returns 2xx data', async () => {
    const socket = await serve((req, res) => {
      let body = '';
      req.on('data', (c) => (body += c));
      req.on('end', () => {
        res.statusCode = 202;
        res.end(
          JSON.stringify({
            method: req.method,
            type: req.headers['content-type'],
            body: JSON.parse(body),
          }),
        );
      });
    });
    await expect(
      riftdRequest('POST', '/v1/x', { a: 1 }, socket),
    ).resolves.toEqual({
      ok: true,
      status: 202,
      data: { method: 'POST', type: 'application/json', body: { a: 1 } },
    });
  });

  it('sets UTF-8 byte Content-Length so DELETE requests carry a JSON body', async () => {
    const reqBody = { path: '/tmp/测试项目' };
    const expectedLen = String(Buffer.byteLength(JSON.stringify(reqBody)));
    const socket = await serve((req, res) => {
      const chunks: Buffer[] = [];
      req.on('data', (c: Buffer) => chunks.push(c));
      req.on('end', () => {
        const raw = Buffer.concat(chunks).toString('utf8');
        if (!raw) {
          res.statusCode = 400;
          res.end(JSON.stringify({ error: '请求格式不对' }));
          return;
        }
        res.end(
          JSON.stringify({
            method: req.method,
            type: req.headers['content-type'],
            length: req.headers['content-length'],
            body: JSON.parse(raw),
          }),
        );
      });
    });
    await expect(
      riftdRequest('DELETE', '/v1/workdirs', reqBody, socket),
    ).resolves.toEqual({
      ok: true,
      status: 200,
      data: {
        method: 'DELETE',
        type: 'application/json',
        length: expectedLen,
        body: reqBody,
      },
    });
  });

  it('returns the error message and body of a 409', async () => {
    const socket = await serve((_req, res) => {
      res.statusCode = 409;
      res.end(
        JSON.stringify({ error: '这个审批已经处理过了', decision: 'allow' }),
      );
    });
    await expect(riftdRequest('POST', '/v1/x', {}, socket)).resolves.toEqual({
      ok: false,
      status: 409,
      error: '这个审批已经处理过了',
      data: { error: '这个审批已经处理过了', decision: 'allow' },
    });
  });

  it('treats an empty 204 as success', async () => {
    const socket = await serve((_req, res) => {
      res.statusCode = 204;
      res.end();
    });
    await expect(
      riftdRequest('POST', '/v1/tasks/t_1/terminal/close', undefined, socket),
    ).resolves.toEqual({ ok: true, status: 204, data: undefined });
  });

  it('reports riftd as unreachable with status 0', async () => {
    const r = await riftdRequest(
      'GET',
      '/v1/x',
      undefined,
      path.join(os.tmpdir(), 'rift-missing.sock'),
    );
    expect(r).toMatchObject({ ok: false, status: 0 });
    expect(r.ok ? '' : r.error).toMatch(/^连不上本机后台服务 riftd/);
  });
});

describe('defaultSocketPath', () => {
  it('prefers RIFTD_SOCKET', () => {
    process.env.RIFTD_SOCKET = '/tmp/x.sock';
    try {
      expect(defaultSocketPath()).toBe('/tmp/x.sock');
    } finally {
      delete process.env.RIFTD_SOCKET;
    }
  });

  it('falls back to ~/.rift/riftd.sock', () => {
    expect(defaultSocketPath()).toBe(
      path.join(os.homedir(), '.rift', 'riftd.sock'),
    );
  });
});

describe('riftdUpload & riftdDownload', () => {
  it('uploads multipart form-data and parses JSON reply', async () => {
    const socket = await serve((req, res) => {
      const chunks: Buffer[] = [];
      req.on('data', (c: Buffer) => chunks.push(c));
      req.on('end', () => {
        const raw = Buffer.concat(chunks).toString('utf8');
        res.end(
          JSON.stringify({
            ct: req.headers['content-type'],
            hasFile: raw.includes('filename="shot.png"') && raw.includes('abc'),
          }),
        );
      });
    });
    const r = await riftdUpload<{ ct: string; hasFile: boolean }>(
      '/v1/attachments',
      { name: 'shot.png', mime: 'image/png', data: Buffer.from('abc') },
      socket,
    );
    expect(r.ok).toBe(true);
    if (r.ok) {
      expect(r.data.ct).toMatch(/^multipart\/form-data; boundary=/);
      expect(r.data.hasFile).toBe(true);
    }
  });

  it('downloads raw binary bytes with Content-Type and maps JSON errors', async () => {
    const payload = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x00, 0xff]);
    const socket = await serve((req, res) => {
      if (req.url === '/ok') {
        res.setHeader('Content-Type', 'image/png');
        res.end(payload);
        return;
      }
      res.statusCode = 404;
      res.end(JSON.stringify({ error: '附件不存在' }));
    });
    const ok = await riftdDownload('/ok', socket);
    expect(ok.ok).toBe(true);
    if (ok.ok) {
      expect(ok.data.mime).toBe('image/png');
      expect(ok.data.data.equals(payload)).toBe(true);
    }
    const err = await riftdDownload('/missing', socket);
    expect(err).toEqual({
      ok: false,
      status: 404,
      error: '附件不存在',
      data: { error: '附件不存在' },
    });
  });
});
