import type { Notice } from './notice';
import type { Event, Task } from './types';

// Decodes riftd's /v1/events SSE and remembers the last seq forwarded per task, so a client that
// reconnects with since() sees every event exactly once.
export class EventCursor {
  private seqs = new Map<string, number>();
  private buf = '';

  constructor(private onNotice: (n: Notice) => void) {}

  // since is the ?since= value for the next connection.
  since(): string {
    return [...this.seqs].map(([id, seq]) => `${id}:${seq}`).join(',');
  }

  // connected drops a partial frame left over from the previous connection.
  connected() {
    this.buf = '';
  }

  // reset forgets what was forwarded, so the next connection replays the full history.
  reset() {
    this.seqs.clear();
    this.buf = '';
  }

  feed(chunk: string) {
    this.buf += chunk;
    let cut: number;
    while ((cut = this.buf.indexOf('\n\n')) >= 0) {
      this.frame(this.buf.slice(0, cut));
      this.buf = this.buf.slice(cut + 2);
    }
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
      this.onNotice({ kind: 'task', task: JSON.parse(data) as Task });
    } else if (name === 'event') {
      const ev = JSON.parse(data) as Event;
      if (ev.seq <= (this.seqs.get(ev.task_id) ?? 0)) return;
      this.seqs.set(ev.task_id, ev.seq);
      this.onNotice({ kind: 'event', event: ev });
    }
  }
}
