import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { defaultSocketPath, riftdGet } from './riftd';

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
    await expect(riftdGet('/v1/info', socket)).rejects.toThrow(SyntaxError);
  });

  it('rejects when riftd is not running', async () => {
    const missing = path.join(os.tmpdir(), 'rift-missing.sock');
    await expect(riftdGet('/v1/info', missing)).rejects.toThrow(/ENOENT/);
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
