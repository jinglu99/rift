import type { Notice } from './notice';
import type { Event, Task, TaskRemoved } from './types';

// Page fetches up to limit client-visible events before before, or the latest page when before is 0
// (GET /v1/tasks/{id}/events?before=&limit=).
export type Page = (
  taskId: string,
  before: number,
  limit: number,
) => Promise<Event[]>;

// Enough for a few screens, small enough that opening a long task does not wait for its whole history.
export const pageSize = 100;
const loadTries = 3;

// Decodes riftd's /v1/events SSE and remembers the last seq forwarded per task, so a client that
// reconnects with since() sees every event exactly once. The stream carries no history: a task's
// latest page is loaded with loadHistory when it is opened, older pages with loadEarlier.
export class EventCursor {
  private seqs = new Map<string, number>();
  private buf = '';
  // Counts connections, so a load that a reconnect raced with can tell.
  private generation = 0;
  private fresh = true;
  // Tasks sent since connecting; synced says when that is all of them (decision 0129).
  private listed = new Set<string>();

  constructor(private onNotice: (n: Notice) => void) {}

  // since is the ?since= value for the next connection.
  since(): string {
    return [...this.seqs].map(([id, seq]) => `${id}:${seq}`).join(',');
  }

  // connected drops a partial frame left over from the previous connection.
  connected() {
    this.buf = '';
    this.generation++;
    this.listed.clear();
    if (this.fresh) {
      this.fresh = false;
      this.onNotice({ kind: 'reset' });
    }
  }

  // reset forgets what was forwarded; the next connection starts over and says so.
  reset() {
    this.seqs.clear();
    this.buf = '';
    this.fresh = true;
  }

  // loadHistory fetches a task's latest page and has the next connection resume after it. A
  // reconnect during the fetch may have skipped this task's events, so the fetch starts again.
  async loadHistory(taskId: string, page: Page, size = pageSize) {
    const events = await this.page(taskId, 0, page, size, '没能加载完任务记录');
    const last = events.length ? events[events.length - 1].seq : 0;
    if (last > (this.seqs.get(taskId) ?? 0)) this.seqs.set(taskId, last);
    this.onNotice({
      kind: 'history',
      task_id: taskId,
      events,
      complete: events.filter((e) => !e.carried).length < size,
    });
  }

  // loadEarlier fetches the page before a seq. It does not move the resume cursor.
  async loadEarlier(
    taskId: string,
    before: number,
    page: Page,
    size = pageSize,
  ) {
    const events = await this.page(
      taskId,
      before,
      page,
      size,
      '没能加载更早的记录',
    );
    this.onNotice({
      kind: 'earlier',
      task_id: taskId,
      events,
      complete: events.length < size,
    });
  }

  private async page(
    taskId: string,
    before: number,
    page: Page,
    size: number,
    why: string,
  ): Promise<Event[]> {
    for (let i = 0; i < loadTries; i++) {
      const generation = this.generation;
      const got = await page(taskId, before, size);
      if (generation === this.generation) return got;
    }
    throw new Error(`连接一直在断开重连，${why}，请重试`);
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
      const task = JSON.parse(data) as Task;
      this.listed.add(task.id);
      this.onNotice({ kind: 'task', task });
    } else if (name === 'synced') {
      for (const id of this.seqs.keys())
        if (!this.listed.has(id)) this.seqs.delete(id);
      this.onNotice({ kind: 'synced', task_ids: [...this.listed] });
    } else if (name === 'removed') {
      const { id } = JSON.parse(data) as TaskRemoved;
      this.seqs.delete(id);
      this.onNotice({ kind: 'removed', task_id: id });
    } else if (name === 'todos') {
      this.onNotice({ kind: 'todos' });
    } else if (name === 'projects') {
      this.onNotice({ kind: 'projects' });
    } else if (name === 'works') {
      this.onNotice({ kind: 'works' });
    } else if (name === 'event') {
      const ev = JSON.parse(data) as Event;
      if (ev.seq <= (this.seqs.get(ev.task_id) ?? 0)) return;
      this.seqs.set(ev.task_id, ev.seq);
      this.onNotice({ kind: 'event', event: ev });
    }
  }
}
