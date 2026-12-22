import { describe, expect, it } from 'vitest';
import type { Notice } from '../../shared/notice';
import { EventCursor, type Page } from '../../shared/sse';
import type { Event } from '../../shared/types';

const ev = (task: string, seq: number) =>
  `event: event\ndata: ${JSON.stringify({ task_id: task, seq, ts: '', type: 'text' })}\n\n`;

const stored = (task: string, n: number): Event[] =>
  Array.from({ length: n }, (_, i) => ({
    task_id: task,
    seq: i + 1,
    ts: '',
    type: 'text_delta',
  }));

// pages serves events like GET /v1/tasks/{id}/events and records each call's since.
function pages(events: Event[], calls: number[] = []): Page {
  return async (_task, since, limit) => {
    calls.push(since);
    return events.filter((e) => e.seq > since).slice(0, limit);
  };
}

function cursor() {
  const got: Notice[] = [];
  return { c: new EventCursor((n) => got.push(n)), got };
}

const kinds = (got: Notice[]) => got.map((n) => n.kind);

const snap = (task: string) =>
  `event: task\ndata: {"id":"${task}","last_seq":0}\n\n`;
const synced = 'event: synced\ndata: {}\n\n';
const removed = (task: string) => `event: removed\ndata: {"id":"${task}"}\n\n`;

describe('EventCursor', () => {
  it('decodes frames split across chunks', () => {
    const { c, got } = cursor();
    const all = `: keepalive\n\nevent: task\ndata: {"id":"t1","last_seq":0}\n\n${ev('t1', 1)}`;
    for (const ch of all) c.feed(ch);
    expect(kinds(got)).toEqual(['task', 'event']);
    expect(c.since()).toBe('t1:1');
  });

  it('drops events at or below the last forwarded seq', () => {
    const { c, got } = cursor();
    c.feed(ev('t1', 2) + ev('t1', 1) + ev('t1', 2) + ev('t2', 1) + ev('t1', 3));
    expect(got.length).toBe(3);
    expect(c.since()).toBe('t1:3,t2:1');
  });

  it('discards a partial frame when a new connection starts', () => {
    const { c, got } = cursor();
    c.feed(ev('t1', 1).slice(0, 20));
    c.connected();
    c.feed(ev('t1', 1));
    expect(kinds(got)).toEqual(['reset', 'event']);
  });

  it('says reset on the first connection after starting over, and only then', () => {
    const { c, got } = cursor();
    c.connected();
    c.feed(ev('t1', 1));
    c.connected();
    expect(kinds(got)).toEqual(['reset', 'event']);
    c.reset();
    expect(c.since()).toBe('');
    c.connected();
    c.feed(ev('t1', 1));
    expect(kinds(got)).toEqual(['reset', 'event', 'reset', 'event']);
  });

  it('says which tasks a connection listed, once they all came', () => {
    const { c, got } = cursor();
    c.connected();
    c.feed(snap('t1') + snap('t2') + synced + ev('t1', 1) + ev('t2', 1));
    expect(kinds(got)).toEqual([
      'reset',
      'task',
      'task',
      'synced',
      'event',
      'event',
    ]);
    expect(got[3]).toEqual({ kind: 'synced', task_ids: ['t1', 't2'] });

    // t1 was deleted while the connection was down: the next one does not ask for it any more.
    c.connected();
    c.feed(snap('t2') + synced);
    expect(got.at(-1)).toEqual({ kind: 'synced', task_ids: ['t2'] });
    expect(c.since()).toBe('t2:1');
  });

  it('does not count what a connection that broke off had listed', () => {
    const { c, got } = cursor();
    c.connected();
    c.feed(snap('t1'));
    c.connected();
    c.feed(snap('t2') + synced);
    expect(got.at(-1)).toEqual({ kind: 'synced', task_ids: ['t2'] });
  });

  it('passes on a deletion and forgets the task', () => {
    const { c, got } = cursor();
    c.connected();
    c.feed(snap('t1') + synced + ev('t1', 1) + removed('t1'));
    expect(got.at(-1)).toEqual({ kind: 'removed', task_id: 't1' });
    expect(c.since()).toBe('');
  });

  it('loads a task page by page and asks the next connection only for newer events', async () => {
    const { c, got } = cursor();
    c.connected();
    const calls: number[] = [];
    await c.loadHistory('t1', pages(stored('t1', 5), calls), 2);
    expect(calls).toEqual([0, 2, 4]);
    const h = got[1];
    expect(h.kind === 'history' && h.task_id).toBe('t1');
    expect(h.kind === 'history' && h.events.map((e) => e.seq)).toEqual([
      1, 2, 3, 4, 5,
    ]);
    expect(c.since()).toBe('t1:5');
  });

  it('keeps a newer live seq when the history it loaded is older', async () => {
    const { c } = cursor();
    c.connected();
    c.feed(ev('t1', 9));
    await c.loadHistory('t1', pages(stored('t1', 3)));
    expect(c.since()).toBe('t1:9');
  });

  it('loads again when the connection came back while loading', async () => {
    const { c, got } = cursor();
    c.connected();
    let n = 0;
    const flaky: Page = async (task, since, limit) => {
      if (n++ === 0) c.connected();
      return pages(stored(task, 3))(task, since, limit);
    };
    await c.loadHistory('t1', flaky);
    expect(n).toBe(2);
    expect(kinds(got)).toEqual(['reset', 'history']);
  });

  it('gives up when the connection keeps coming back', async () => {
    const { c, got } = cursor();
    c.connected();
    const flaky: Page = async (task, since, limit) => {
      c.connected();
      return pages(stored(task, 3))(task, since, limit);
    };
    await expect(c.loadHistory('t1', flaky)).rejects.toThrow('请重试');
    expect(kinds(got)).toEqual(['reset']);
    expect(c.since()).toBe('');
  });

  it('passes on what the request failed with', async () => {
    const { c, got } = cursor();
    const broken: Page = async () => {
      throw new Error('设备不在线');
    };
    await expect(c.loadHistory('t1', broken)).rejects.toThrow('设备不在线');
    expect(got).toEqual([]);
  });
});
