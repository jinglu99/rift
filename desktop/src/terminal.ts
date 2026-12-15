import type { TerminalMessage } from '../../shared/types';

// What the renderer hears about one open terminal panel (decision 0058).
export type TerminalEvent =
  | { type: 'hello'; restarted: boolean; truncated: boolean; session: string }
  | { type: 'data'; data: Uint8Array }
  | { type: 'exit'; code: number }
  | { type: 'connecting' }
  | { type: 'reconnecting' }
  | { type: 'replaced' }
  | { type: 'error'; error: string };

// The slice of a `ws` WebSocket this client uses; tests pass a fake.
export type Socket = {
  on(ev: 'open', f: () => void): void;
  on(ev: 'message', f: (data: Uint8Array, isBinary: boolean) => void): void;
  on(ev: 'close', f: (code: number) => void): void;
  on(ev: 'error', f: (err: Error) => void): void;
  on(
    ev: 'unexpected-response',
    f: (
      req: unknown,
      res: {
        statusCode?: number;
        on(ev: 'data', f: (c: Uint8Array) => void): void;
        on(ev: 'end', f: () => void): void;
      },
    ) => void,
  ): void;
  send(data: Uint8Array | string): void;
  close(): void;
  terminate(): void;
};

export type TerminalDeps = {
  // path is the riftd URL path with query, e.g. /v1/tasks/t_1/terminal?cols=80.
  connect(path: string): Socket;
  onEvent(ev: TerminalEvent): void;
  setTimeout(f: () => void, ms: number): unknown;
  clearTimeout(t: unknown): void;
};

const statusReplaced = 4000;
const utf8 = new TextEncoder();
const utf8d = new TextDecoder();
const maxBackoff = 30_000;

// TerminalClient keeps one panel attached to its task's terminal, reconnecting from the last offset it saw.
export class TerminalClient {
  private sock: Socket | null = null;
  private offset = 0;
  private backoff = 1000;
  private timer: unknown = null;
  private stopped = false;
  private ended = false;

  constructor(
    private readonly path: string,
    private session: string,
    private cols: number,
    private rows: number,
    private readonly deps: TerminalDeps,
  ) {}

  open(): void {
    this.stopped = false;
    this.ended = false;
    this.deps.onEvent({ type: 'connecting' });
    this.dial();
  }

  write(text: string): void {
    this.sock?.send(utf8.encode(text));
  }

  resize(cols: number, rows: number): void {
    this.cols = cols;
    this.rows = rows;
    this.control({ type: 'resize', cols, rows });
  }

  // detach leaves the terminal running on its device.
  detach(): void {
    this.stopped = true;
    if (this.timer !== null) this.deps.clearTimeout(this.timer);
    this.timer = null;
    this.sock?.close();
    this.sock = null;
  }

  private control(m: TerminalMessage): void {
    this.sock?.send(JSON.stringify(m));
  }

  private dial(): void {
    const q = new URLSearchParams({
      cols: String(this.cols),
      rows: String(this.rows),
    });
    if (this.session) {
      q.set('session', this.session);
      q.set('since', String(this.offset));
    }
    const sock = this.deps.connect(`${this.path}?${q}`);
    this.sock = sock;
    sock.on('open', () => {
      this.backoff = 1000;
    });
    sock.on('message', (data, isBinary) => {
      if (this.sock !== sock) return;
      if (isBinary) {
        this.offset += data.length;
        this.deps.onEvent({ type: 'data', data: new Uint8Array(data) });
        return;
      }
      let m: TerminalMessage;
      try {
        m = JSON.parse(utf8d.decode(data)) as TerminalMessage;
      } catch {
        return;
      }
      if (m.type === 'hello') {
        this.session = m.session_id ?? '';
        this.offset = m.offset ?? 0;
        this.deps.onEvent({
          type: 'hello',
          session: this.session,
          restarted: m.restarted ?? false,
          truncated: m.truncated ?? false,
        });
      } else if (m.type === 'exit') {
        this.ended = true;
        this.deps.onEvent({ type: 'exit', code: m.code ?? 0 });
      }
    });
    sock.on('unexpected-response', (_req, res) => {
      // riftd refused before upgrading (not owner, project gone, too many, device offline): show why, do not retry.
      this.ended = true;
      let body = '';
      res.on('data', (c) => (body += utf8d.decode(c)));
      res.on('end', () => {
        let error = `终端打不开（${res.statusCode ?? 0}）`;
        try {
          const msg = (JSON.parse(body) as { error?: string }).error;
          if (msg) error = msg;
        } catch {
          // keep the status-only message
        }
        this.deps.onEvent({ type: 'error', error });
        // Only after the body is in: terminating earlier drops riftd's reason.
        sock.terminate();
      });
    });
    sock.on('error', () => {
      // 'close' follows and decides what happens next.
    });
    sock.on('close', (code) => {
      if (this.sock !== sock) return;
      this.sock = null;
      if (this.stopped || this.ended) return;
      if (code === statusReplaced) {
        this.ended = true;
        this.deps.onEvent({ type: 'replaced' });
        return;
      }
      this.deps.onEvent({ type: 'reconnecting' });
      this.timer = this.deps.setTimeout(() => {
        this.timer = null;
        if (!this.stopped) this.dial();
      }, this.backoff);
      this.backoff = Math.min(this.backoff * 2, maxBackoff);
    });
  }
}
