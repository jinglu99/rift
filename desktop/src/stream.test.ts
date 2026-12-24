import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { type Connection, EventStream, type Notice } from './stream';

const cleanups: (() => void)[] = [];
afterEach(() => {
  for (const c of cleanups.splice(0)) c();
});

function socketPath(): string {
  // Short dir: macOS caps unix socket paths at 104 bytes.
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rift'));
  cleanups.push(() => fs.rmSync(dir, { recursive: true, force: true }));
  return path.join(dir, 's.sock');
}

function listen(socket: string, handler: http.RequestListener) {
  const server = http.createServer(handler);
  const sockets = new Set<import('node:net').Socket>();
  server.on('connection', (s) => {
    sockets.add(s);
    s.on('close', () => sockets.delete(s));
  });
  const closed = () =>
    new Promise<void>((r) => {
      for (const s of sockets) s.destroy();
      server.close(() => r());
    });
  cleanups.push(() => void closed());
  return new Promise<{ close: () => Promise<void> }>((resolve) =>
    server.listen(socket, () => resolve({ close: closed })),
  );
}

const ev = (task: string, seq: number) =>
  `event: event\ndata: ${JSON.stringify({ task_id: task, seq, ts: '', type: 'status' })}\n\n`;
const task = (id: string) =>
  `event: task\ndata: ${JSON.stringify({ id, status: 'idle' })}\n\n`;

function collect(socket: string, device?: string) {
  const notices: Notice[] = [];
  const conns: Connection[] = [];
  const s = new EventStream({
    socketPath: socket,
    device,
    retryMs: [20],
    onNotice: (n) => notices.push(n),
    onConnection: (c) => conns.push(c),
  });
  cleanups.push(() => s.stop());
  return { s, notices, conns };
}

async function until(cond: () => boolean) {
  const deadline = Date.now() + 5000;
  while (!cond()) {
    if (Date.now() > deadline) throw new Error('timed out');
    await new Promise((r) => setTimeout(r, 10));
  }
}

const seqs = (ns: Notice[]) =>
  ns.flatMap((n) =>
    n.kind === 'event' ? [`${n.event.task_id}:${n.event.seq}`] : [],
  );

describe('EventStream', () => {
  it('forwards tasks and events, dropping seqs it already forwarded', async () => {
    const socket = socketPath();
    await listen(socket, (_req, res) => {
      res.writeHead(200, { 'Content-Type': 'text/event-stream' });
      // Split mid-frame to check buffering, plus a heartbeat comment.
      res.write(task('t1') + ev('t1', 1).slice(0, 10));
      res.write(
        ev('t1', 1).slice(10) + ': ping\n\n' + ev('t1', 1) + ev('t1', 2),
      );
    });
    const { s, notices, conns } = collect(socket);
    s.start();
    await until(() => seqs(notices).length === 2);
    expect(notices[1]).toMatchObject({ kind: 'task', task: { id: 't1' } });
    expect(seqs(notices)).toEqual(['t1:1', 't1:2']);
    expect(conns).toEqual(['connecting', 'up']);
  });

  it('reconnects with the last seq per task after the stream ends', async () => {
    const socket = socketPath();
    const urls: string[] = [];
    await listen(socket, (req, res) => {
      urls.push(req.url ?? '');
      res.writeHead(200);
      if (urls.length === 1) res.end(ev('t1', 1) + ev('t2', 5) + ev('t1', 2));
      else res.write(ev('t1', 2) + ev('t1', 3));
    });
    const { s, notices, conns } = collect(socket);
    s.start();
    await until(() => seqs(notices).length === 4);
    expect(seqs(notices)).toEqual(['t1:1', 't2:5', 't1:2', 't1:3']);
    expect(urls[0]).toBe('/v1/events');
    expect(decodeURIComponent(urls[1])).toBe('/v1/events?since=t1:2,t2:5');
    expect(conns).toEqual(['connecting', 'up', 'down', 'connecting', 'up']);
  });

  it('keeps retrying until riftd comes up', async () => {
    const socket = socketPath();
    const { s, conns } = collect(socket);
    s.start();
    await until(() => conns.filter((c) => c === 'down').length >= 2);
    await listen(socket, (_req, res) => {
      res.writeHead(200);
      res.write(': ping\n\n');
    });
    await until(() => conns.at(-1) === 'up');
  });

  it('treats a non-200 reply as a dropped connection', async () => {
    const socket = socketPath();
    let n = 0;
    await listen(socket, (_req, res) => {
      n++;
      res.writeHead(n === 1 ? 400 : 200);
      if (n === 1) res.end('{"error":"bad"}');
      else res.write(ev('t1', 1));
    });
    const { s, notices, conns } = collect(socket);
    s.start();
    await until(() => seqs(notices).length === 1);
    expect(conns.slice(0, 3)).toEqual(['connecting', 'down', 'connecting']);
  });

  it('start() starts over and says so', async () => {
    const socket = socketPath();
    const urls: string[] = [];
    await listen(socket, (req, res) => {
      urls.push(req.url ?? '');
      res.writeHead(200);
      res.write(ev('t1', 1));
    });
    const { s, notices } = collect(socket);
    s.start();
    await until(() => seqs(notices).length === 1);
    s.start();
    await until(() => seqs(notices).length === 2);
    expect(urls).toEqual(['/v1/events', '/v1/events']);
    expect(notices.map((n) => n.kind)).toEqual([
      'reset',
      'event',
      'reset',
      'event',
    ]);
  });

  it("loads a task's latest page, then older pages, and resumes after the latest", async () => {
    const socket = socketPath();
    const urls: string[] = [];
    let drop = () => {};
    const stored = Array.from({ length: 150 }, (_, i) => ({
      task_id: 't1',
      seq: i + 1,
      ts: '',
      type: 'text_delta',
    }));
    await listen(socket, (req, res) => {
      const url = new URL(req.url ?? '', 'http://x');
      urls.push(req.url ?? '');
      if (url.pathname.endsWith('/v1/tasks/t1/events')) {
        const before = Number(url.searchParams.get('before'));
        const limit = Number(url.searchParams.get('limit'));
        const older =
          before > 0 ? stored.filter((e) => e.seq < before) : stored;
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify(older.slice(-limit)));
        return;
      }
      res.writeHead(200);
      res.write(': ping\n\n');
      drop = () => res.end();
    });
    const { s, notices, conns } = collect(socket, 'nB');
    s.start();
    await until(() => conns.includes('up'));
    await s.loadHistory('t1');
    const h = notices.find((n) => n.kind === 'history');
    expect(h?.kind === 'history' && h.events.map((e) => e.seq)).toEqual(
      Array.from({ length: 100 }, (_, i) => i + 51),
    );
    expect(h?.kind === 'history' && h.complete).toBe(false);
    expect(urls.find((u) => u.includes('/v1/tasks/t1/events'))).toBe(
      '/v1/devices/nB/v1/tasks/t1/events?before=0&limit=100&carry=1',
    );
    await s.loadEarlier('t1', 51);
    const older = notices.find((n) => n.kind === 'earlier');
    expect(older?.kind === 'earlier' && older.events.map((e) => e.seq)).toEqual(
      Array.from({ length: 50 }, (_, i) => i + 1),
    );
    expect(older?.kind === 'earlier' && older.complete).toBe(true);
    expect(urls.find((u) => u.includes('before=51'))).toBe(
      '/v1/devices/nB/v1/tasks/t1/events?before=51&limit=100',
    );
    // Only once the latest page is there: a connection that came back earlier would not ask for what follows it.
    drop();
    await until(() => urls.some((u) => u.includes('since=t1')));
    expect(urls.find((u) => u.includes('v1/events?'))).toBe(
      '/v1/devices/nB/v1/events?since=t1%3A150',
    );
  });

  it('passes on why the history could not be loaded', async () => {
    const socket = socketPath();
    await listen(socket, (req, res) => {
      if (req.url?.includes('/v1/tasks/')) {
        res.writeHead(403, { 'Content-Type': 'application/json' });
        res.end('{"error":"没有权限查看这个任务"}');
        return;
      }
      res.writeHead(200);
      res.write(': ping\n\n');
    });
    const { s, notices } = collect(socket);
    s.start();
    await expect(s.loadHistory('t1')).rejects.toThrow('没有权限查看这个任务');
    expect(notices.some((n) => n.kind === 'history')).toBe(false);
  });

  it('follows a remote device through its proxied path', async () => {
    const socket = socketPath();
    const urls: string[] = [];
    await listen(socket, (req, res) => {
      urls.push(req.url ?? '');
      res.writeHead(200);
      res.end(ev('t1', 4));
    });
    const { s, notices } = collect(socket, 'nB');
    s.start();
    await until(() => urls.length === 2);
    expect(seqs(notices)).toHaveLength(1);
    expect(urls).toEqual([
      '/v1/devices/nB/v1/events',
      '/v1/devices/nB/v1/events?since=t1%3A4',
    ]);
  });

  it('stays quiet after stop()', async () => {
    const socket = socketPath();
    const { s, conns } = collect(socket);
    s.start();
    await until(() => conns.includes('down'));
    s.stop();
    const before = conns.length;
    await new Promise((r) => setTimeout(r, 100));
    expect(conns.length).toBe(before);
  });
});
