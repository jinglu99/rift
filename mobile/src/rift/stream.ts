import type { Connection, Notice } from '@shared/notice';
import { EventCursor, type Page } from '@shared/sse';

// The subset of XMLHttpRequest the stream uses; RN's fetch cannot read a response as it arrives.
export type Xhr = {
  readyState: number;
  status: number;
  responseText: string;
  onreadystatechange: (() => void) | null;
  onprogress: (() => void) | null;
  onerror: (() => void) | null;
  open(method: string, url: string): void;
  setRequestHeader(name: string, value: string): void;
  send(): void;
  abort(): void;
};

// resume reconnects from the last seq per task, unlike start, which starts over.
export type Stream = {
  start(): void;
  stop(): void;
  resume(): void;
  // Loads a task's latest stored page as a history notice (decision 0095).
  loadHistory(taskId: string): Promise<void>;
  // Loads the stored page before a seq as an earlier notice.
  loadEarlier(taskId: string, before: number): Promise<void>;
};

type Options = {
  url: string;
  secret: string;
  // Fetches a page of a task's stored events on the same device.
  page: Page;
  onNotice(n: Notice): void;
  onConnection(c: Connection): void;
  retryMs?: number[];
  // A request that has not answered by then is likely stuck on a connection the OS dropped while
  // the app was in the background (prototype C), so it is abandoned and retried.
  answerMs?: number;
  makeXhr?: () => Xhr;
};

// Follows a device's /v1/events through the phone node, reconnecting with the last seq per task.
export class EventStream implements Stream {
  private cursor: EventCursor;
  private xhr: Xhr | null = null;
  private timer: ReturnType<typeof setTimeout> | null = null;
  private attempt = 0;
  private stopped = true;

  constructor(private opt: Options) {
    this.cursor = new EventCursor(opt.onNotice);
  }

  start() {
    this.stop();
    this.stopped = false;
    this.cursor.reset();
    this.connect();
  }

  resume() {
    this.stop();
    this.stopped = false;
    this.attempt = 0;
    this.connect();
  }

  loadHistory(taskId: string): Promise<void> {
    return this.cursor.loadHistory(taskId, this.opt.page);
  }

  loadEarlier(taskId: string, before: number): Promise<void> {
    return this.cursor.loadEarlier(taskId, before, this.opt.page);
  }

  stop() {
    this.stopped = true;
    this.clearTimer();
    const x = this.xhr;
    this.xhr = null;
    x?.abort();
  }

  private clearTimer() {
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
  }

  private connect() {
    this.opt.onConnection('connecting');
    const x = (this.opt.makeXhr ?? (() => new XMLHttpRequest() as Xhr))();
    this.xhr = x;
    const q = this.cursor.since();
    let seen = 0;
    let up = false;
    const read = () => {
      // Headers alone count: a device without tasks sends nothing more until the next heartbeat.
      if (x !== this.xhr || x.readyState < 2) return;
      if (!up) {
        if (x.status !== 200) return this.drop(x);
        up = true;
        this.clearTimer();
        this.attempt = 0;
        this.cursor.connected();
        this.opt.onConnection('up');
      }
      const text = x.responseText;
      this.cursor.feed(text.slice(seen));
      seen = text.length;
      if (x.readyState === 4) this.drop(x);
    };
    x.onprogress = read;
    x.onreadystatechange = read;
    x.onerror = () => this.drop(x);
    x.open('GET', this.opt.url + (q ? `?since=${encodeURIComponent(q)}` : ''));
    x.setRequestHeader('Authorization', `Local ${this.opt.secret}`);
    x.setRequestHeader('Accept', 'text/event-stream');
    x.send();
    this.timer = setTimeout(() => this.drop(x), this.opt.answerMs ?? 3000);
  }

  private drop(x: Xhr) {
    if (x !== this.xhr || this.stopped) return;
    this.xhr = null;
    this.clearTimer();
    x.abort();
    this.opt.onConnection('down');
    const retry = this.opt.retryMs ?? [500, 1000, 2000, 5000];
    const delay = retry[Math.min(this.attempt, retry.length - 1)];
    this.attempt++;
    this.timer = setTimeout(() => this.connect(), delay);
  }
}
