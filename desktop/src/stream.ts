import http from 'node:http';
import { defaultSocketPath, riftdRequest } from './riftd';
import { routes } from '../../shared/routes';
import type { Connection, Notice } from '../../shared/notice';
import { EventCursor } from '../../shared/sse';
import type { Event } from '../../shared/types';

export type { Connection, Notice };

type Options = {
  onNotice: (n: Notice) => void;
  onConnection: (c: Connection) => void;
  socketPath?: string;
  // '' (the default) is this device; others are reached through /v1/devices/{id}.
  device?: string;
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

  // start forgets what was forwarded, so a reloaded window starts from a clean slate.
  start() {
    this.cursor.reset();
    this.resume();
  }

  // resume follows again after a stop, from the last seq forwarded.
  resume() {
    this.stop();
    this.stopped = false;
    this.attempt = 0;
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

  // loadHistory fetches a task's latest page and hands it on as a history notice.
  loadHistory(taskId: string): Promise<void> {
    return this.cursor.loadHistory(taskId, this.page());
  }

  // loadEarlier fetches the page before a seq and hands it on as an earlier notice.
  loadEarlier(taskId: string, before: number): Promise<void> {
    return this.cursor.loadEarlier(taskId, before, this.page());
  }

  private page() {
    const device = this.opt.device ?? '';
    return async (id: string, before: number, limit: number) => {
      const r = routes.taskEventsBefore(device, id, before, limit);
      const res = await riftdRequest<Event[] | null>(
        r.method,
        r.path,
        undefined,
        this.opt.socketPath,
      );
      if (!res.ok) throw new Error(res.error);
      return res.data ?? [];
    };
  }

  private connect() {
    this.opt.onConnection('connecting');
    const q = this.sinceParam();
    const req = http.get({
      socketPath: this.opt.socketPath ?? defaultSocketPath(),
      path:
        routes.events(this.opt.device ?? '') +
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
