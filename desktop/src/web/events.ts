import type { DeviceNotice } from '../../../shared/notice';
import { EventCursor } from '../../../shared/sse';
import type { Event } from '../../../shared/types';
import type { Reply } from '../riftd';
import { type Route, routes } from '../../../shared/routes';
import { BASE, type Fetch } from './request';

type Get = <T>(r: Route) => Promise<Reply<T>>;

type Timers = {
  setTimeout(f: () => void, ms: number): unknown;
  clearTimeout(t: unknown): void;
};

// DeviceStream follows one device's /v1/events through the gateway, resuming from the last seq it forwarded.
class DeviceStream {
  private cursor: EventCursor;
  private abort: AbortController | null = null;
  private timer: unknown = null;
  private attempt = 0;
  private stopped = false;

  constructor(
    private readonly device: string,
    private readonly fetch: Fetch,
    private readonly timers: Timers,
    private readonly retry: number[],
    private readonly get: Get,
    onNotice: (n: DeviceNotice) => void,
  ) {
    this.cursor = new EventCursor((n) => onNotice({ ...n, device }));
  }

  loadHistory(id: string): Promise<void> {
    return this.cursor.loadHistory(id, this.page());
  }

  loadEarlier(id: string, before: number): Promise<void> {
    return this.cursor.loadEarlier(id, before, this.page());
  }

  private page() {
    return async (task: string, before: number, limit: number) => {
      const r = await this.get<Event[] | null>(
        routes.taskEventsBefore(this.device, task, before, limit),
      );
      if (!r.ok) throw new Error(r.error);
      return r.data ?? [];
    };
  }

  // start follows the device, from where it stopped when it was followed before.
  start() {
    this.stopped = false;
    this.attempt = 0;
    void this.connect();
  }

  stop() {
    this.stopped = true;
    if (this.timer !== null) this.timers.clearTimeout(this.timer);
    this.timer = null;
    this.abort?.abort();
    this.abort = null;
  }

  private async connect() {
    const abort = new AbortController();
    this.abort = abort;
    const q = this.cursor.since();
    try {
      const res = await this.fetch(
        BASE +
          routes.events(this.device) +
          (q ? `?since=${encodeURIComponent(q)}` : ''),
        {
          credentials: 'same-origin',
          signal: abort.signal,
          headers: { Accept: 'text/event-stream' },
        },
      );
      if (this.abort !== abort) return;
      if (res.status === 200 && res.body) {
        this.attempt = 0;
        this.cursor.connected();
        const reader = res.body.getReader();
        const text = new TextDecoder();
        for (;;) {
          const { done, value } = await reader.read();
          if (this.abort !== abort) return;
          if (done) break;
          this.cursor.feed(text.decode(value, { stream: true }));
        }
      } else {
        await res.body?.cancel();
      }
    } catch {
      // dropped or aborted; retried below unless stopped
    }
    if (this.stopped || this.abort !== abort) return;
    const delay = this.retry[Math.min(this.attempt, this.retry.length - 1)];
    this.attempt++;
    this.timer = this.timers.setTimeout(() => {
      this.timer = null;
      if (!this.stopped) void this.connect();
    }, delay);
  }
}

// WebEvents follows the events of every watched device; there is no "this device" on the web.
export class WebEvents {
  private streams = new Map<string, DeviceStream>();
  // Streams of devices that went offline, kept so one that comes back goes on from where it was: starting over would
  // empty the conversation on screen until its history is loaded again.
  private parked = new Map<string, DeviceStream>();
  private watched: string[] = [];
  private running = false;

  constructor(
    private readonly opt: {
      fetch: Fetch;
      // Plain requests through the gateway, for loading a task's history.
      get: Get;
      onNotice: (n: DeviceNotice) => void;
      timers?: Timers;
      retryMs?: number[];
    },
  ) {}

  start() {
    this.running = true;
    this.sync();
  }

  stop() {
    this.running = false;
    for (const s of this.streams.values()) s.stop();
    this.streams.clear();
    this.parked.clear();
  }

  // loadHistory loads a task's latest page through the stream that follows its device (decision 0095).
  async loadHistory(device: string, id: string): Promise<Reply<null>> {
    return this.run(device, (s) => s.loadHistory(id));
  }

  async loadEarlier(
    device: string,
    id: string,
    before: number,
  ): Promise<Reply<null>> {
    return this.run(device, (s) => s.loadEarlier(id, before));
  }

  private async run(
    device: string,
    fn: (s: DeviceStream) => Promise<void>,
  ): Promise<Reply<null>> {
    const s = this.streams.get(device);
    if (!s)
      return { ok: false, status: 0, error: '还没连上这台设备，请稍后重试' };
    try {
      await fn(s);
      return { ok: true, status: 200, data: null };
    } catch (e) {
      return { ok: false, status: 0, error: (e as Error).message };
    }
  }

  watch(devices: string[]) {
    this.watched = devices.filter(Boolean);
    if (this.running) this.sync();
  }

  private sync() {
    for (const [id, s] of this.streams) {
      if (!this.watched.includes(id)) {
        s.stop();
        this.streams.delete(id);
        this.parked.set(id, s);
      }
    }
    for (const id of this.watched) {
      if (this.streams.has(id)) continue;
      const s =
        this.parked.get(id) ??
        new DeviceStream(
          id,
          this.opt.fetch,
          this.opt.timers ?? {
            setTimeout: (f, ms) => setTimeout(f, ms),
            clearTimeout: (t) =>
              clearTimeout(t as ReturnType<typeof setTimeout>),
          },
          this.opt.retryMs ?? [500, 1000, 2000, 5000],
          this.opt.get,
          this.opt.onNotice,
        );
      this.parked.delete(id);
      this.streams.set(id, s);
      s.start();
    }
  }
}
