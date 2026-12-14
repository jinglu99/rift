import http from 'node:http';
import { defaultSocketPath } from './riftd';
import type { Event, Task } from './types';

export type Notice =
  | { kind: 'task'; task: Task }
  | { kind: 'event'; event: Event };

export type Connection = 'connecting' | 'up' | 'down';

type Options = {
  onNotice: (n: Notice) => void;
  onConnection: (c: Connection) => void;
  socketPath?: string;
  // Defaults to this device's /v1/events; remote devices go through /v1/devices/{id}/v1/events.
  path?: string;
  retryMs?: number[];
};

// Follows riftd's /v1/events and reconnects with the last seq it forwarded per task, so the
// consumer sees every event exactly once across riftd restarts and dropped connections.
export class EventStream {
  private since = new Map<string, number>();
  private req: http.ClientRequest | null = null;
  private timer: NodeJS.Timeout | null = null;
  private attempt = 0;
  private stopped = true;
  private readonly retry: number[];

  constructor(private opt: Options) {
    this.retry = opt.retryMs ?? [500, 1000, 2000, 5000];
  }

  // start forgets what was forwarded, so a reloaded window receives the full history again.
  start() {
    this.stop();
    this.stopped = false;
    this.since.clear();
    this.connect();
  }

  stop() {
    this.stopped = true;
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
    this.req?.destroy();
    this.req = null;
  }

  sinceParam(): string {
    return [...this.since].map(([id, seq]) => `${id}:${seq}`).join(',');
  }

  private connect() {
    this.opt.onConnection('connecting');
    const q = this.sinceParam();
    const req = http.get({
      socketPath: this.opt.socketPath ?? defaultSocketPath(),
      path:
        (this.opt.path ?? '/v1/events') +
        (q ? `?since=${encodeURIComponent(q)}` : ''),
    });
    this.req = req;
    req.on('response', (res) => {
      if (res.statusCode !== 200) {
        res.resume();
        this.drop(req);
        return;
      }
      this.attempt = 0;
      this.opt.onConnection('up');
      res.setEncoding('utf8');
      let buf = '';
      res.on('data', (chunk: string) => {
        buf += chunk;
        let cut: number;
        while ((cut = buf.indexOf('\n\n')) >= 0) {
          this.frame(buf.slice(0, cut));
          buf = buf.slice(cut + 2);
        }
      });
      res.on('end', () => this.drop(req));
      res.on('error', () => this.drop(req));
    });
    req.on('error', () => this.drop(req));
  }

  private frame(block: string) {
    let name = '';
    let data = '';
    for (const line of block.split('\n')) {
      if (line.startsWith('event: ')) name = line.slice(7);
      else if (line.startsWith('data: ')) data += line.slice(6);
    }
    if (!data) return;
    if (name === 'task') {
      this.opt.onNotice({ kind: 'task', task: JSON.parse(data) as Task });
    } else if (name === 'event') {
      const ev = JSON.parse(data) as Event;
      if (ev.seq <= (this.since.get(ev.task_id) ?? 0)) return;
      this.since.set(ev.task_id, ev.seq);
      this.opt.onNotice({ kind: 'event', event: ev });
    }
  }

  private drop(req: http.ClientRequest) {
    if (req !== this.req || this.stopped) return;
    this.req = null;
    req.destroy();
    this.opt.onConnection('down');
    const delay = this.retry[Math.min(this.attempt, this.retry.length - 1)];
    this.attempt++;
    this.timer = setTimeout(() => this.connect(), delay);
  }
}
