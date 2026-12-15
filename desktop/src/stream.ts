import http from 'node:http';
import { defaultSocketPath } from './riftd';
import type { Connection, Notice } from '../../shared/notice';
import { EventCursor } from '../../shared/sse';

export type { Connection, Notice };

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
  private cursor: EventCursor;
  private req: http.ClientRequest | null = null;
  private timer: NodeJS.Timeout | null = null;
  private attempt = 0;
  private stopped = true;
  private readonly retry: number[];

  constructor(private opt: Options) {
    this.retry = opt.retryMs ?? [500, 1000, 2000, 5000];
    this.cursor = new EventCursor(opt.onNotice);
  }

  // start forgets what was forwarded, so a reloaded window receives the full history again.
  start() {
    this.stop();
    this.stopped = false;
    this.cursor.reset();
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
    return this.cursor.since();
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
      this.cursor.connected();
      this.opt.onConnection('up');
      res.setEncoding('utf8');
      res.on('data', (chunk: string) => this.cursor.feed(chunk));
      res.on('end', () => this.drop(req));
      res.on('error', () => this.drop(req));
    });
    req.on('error', () => this.drop(req));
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
