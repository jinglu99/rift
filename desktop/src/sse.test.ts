import { describe, expect, it } from 'vitest';
import type { Notice } from '../../shared/notice';
import { EventCursor } from '../../shared/sse';

const ev = (task: string, seq: number) =>
  `event: event\ndata: ${JSON.stringify({ task_id: task, seq, ts: '', type: 'text' })}\n\n`;

function cursor() {
  const got: Notice[] = [];
  return { c: new EventCursor((n) => got.push(n)), got };
}

describe('EventCursor', () => {
  it('decodes frames split across chunks', () => {
    const { c, got } = cursor();
    const all = `: keepalive\n\nevent: task\ndata: {"id":"t1","last_seq":0}\n\n${ev('t1', 1)}`;
    for (const ch of all) c.feed(ch);
    expect(got.map((n) => n.kind)).toEqual(['task', 'event']);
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
    expect(got.length).toBe(1);
  });

  it('reset replays from scratch', () => {
    const { c, got } = cursor();
    c.feed(ev('t1', 1));
    c.reset();
    expect(c.since()).toBe('');
    c.feed(ev('t1', 1));
    expect(got.length).toBe(2);
  });
});
