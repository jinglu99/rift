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

function collect(socket: string, path?: string) {
  const notices: Notice[] = [];
  const conns: Connection[] = [];
  const s = new EventStream({
    socketPath: socket,
    path,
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
    expect(notices[0]).toMatchObject({ kind: 'task', task: { id: 't1' } });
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
    await until(() => notices.length === 1);
    expect(conns.slice(0, 3)).toEqual(['connecting', 'down', 'connecting']);
  });

  it('start() replays from scratch', async () => {
    const socket = socketPath();
    const urls: string[] = [];
    await listen(socket, (req, res) => {
      urls.push(req.url ?? '');
      res.writeHead(200);
      res.write(ev('t1', 1));
    });
    const { s, notices } = collect(socket);
    s.start();
    await until(() => notices.length === 1);
    s.start();
    await until(() => notices.length === 2);
    expect(urls).toEqual(['/v1/events', '/v1/events']);
  });

  it('follows a remote device through its proxied path', async () => {
    const socket = socketPath();
    const urls: string[] = [];
    await listen(socket, (req, res) => {
      urls.push(req.url ?? '');
      res.writeHead(200);
      res.end(ev('t1', 4));
    });
    const { s, notices } = collect(socket, '/v1/devices/nB/v1/events');
    s.start();
    await until(() => urls.length === 2);
    expect(notices).toHaveLength(1);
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
