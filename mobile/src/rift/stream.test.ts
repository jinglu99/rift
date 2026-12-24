import type { Connection, Notice } from '@shared/notice';
import type { Page } from '@shared/sse';

import { EventStream, type Xhr } from './stream';

class FakeXhr implements Xhr {
  readyState = 0;
  status = 0;
  responseText = '';
  onreadystatechange: (() => void) | null = null;
  onprogress: (() => void) | null = null;
  onerror: (() => void) | null = null;
  url = '';
  headers: Record<string, string> = {};
  aborted = false;
  open(_m: string, url: string) {
    this.url = url;
  }
  setRequestHeader(n: string, v: string) {
    this.headers[n] = v;
  }
  send() {}
  abort() {
    this.aborted = true;
  }
  answerHeaders(status: number) {
    this.status = status;
    this.readyState = 2;
    this.onreadystatechange?.();
  }
  answer(status: number) {
    this.answerHeaders(status);
    this.readyState = 3;
    this.onreadystatechange?.();
  }
  push(text: string) {
    this.responseText += text;
    this.onprogress?.();
  }
  end() {
    this.readyState = 4;
    this.onreadystatechange?.();
  }
}

const ev = (task: string, seq: number) =>
  `event: event\ndata: ${JSON.stringify({ task_id: task, seq, ts: '', type: 'text' })}\n\n`;

const events = (ns: Notice[]) => ns.filter((n) => n.kind === 'event');

function setup(page: Page = async () => []) {
  const xhrs: FakeXhr[] = [];
  const notices: Notice[] = [];
  const conns: Connection[] = [];
  const s = new EventStream({
    url: 'http://127.0.0.1:5/v1/devices/nA/v1/events',
    secret: 'sec',
    page,
    onNotice: (n) => notices.push(n),
    onConnection: (c) => conns.push(c),
    retryMs: [100],
    answerMs: 3000,
    makeXhr: () => {
      const x = new FakeXhr();
      xhrs.push(x);
      return x;
    },
  });
  return { s, xhrs, notices, conns };
}

beforeEach(() => jest.useFakeTimers());
afterEach(() => jest.useRealTimers());

it('streams events with the secret and resumes from the last seq', () => {
  const { s, xhrs, notices, conns } = setup();
  s.start();
  expect(xhrs[0].url).toBe('http://127.0.0.1:5/v1/devices/nA/v1/events');
  expect(xhrs[0].headers.Authorization).toBe('Local sec');
  xhrs[0].answer(200);
  xhrs[0].push(ev('t1', 1).slice(0, 10));
  xhrs[0].push(ev('t1', 1).slice(10) + ev('t1', 2));
  expect(events(notices)).toHaveLength(2);
  xhrs[0].end();
  expect(conns).toEqual(['connecting', 'up', 'down']);
  jest.advanceTimersByTime(100);
  expect(xhrs[1].url).toContain(`?since=${encodeURIComponent('t1:2')}`);
  xhrs[1].answer(200);
  xhrs[1].push(ev('t1', 2) + ev('t1', 3));
  expect(events(notices)).toHaveLength(3);
});

it('abandons a request that does not answer in time', () => {
  const { s, xhrs, conns } = setup();
  s.start();
  jest.advanceTimersByTime(2999);
  expect(xhrs[0].aborted).toBe(false);
  jest.advanceTimersByTime(1);
  expect(xhrs[0].aborted).toBe(true);
  expect(conns.at(-1)).toBe('down');
  jest.advanceTimersByTime(100);
  expect(xhrs).toHaveLength(2);
  xhrs[1].answer(200);
  jest.advanceTimersByTime(10_000);
  expect(xhrs[1].aborted).toBe(false);
});

it('treats an error reply as a dropped connection', () => {
  const { s, xhrs, notices, conns } = setup();
  s.start();
  xhrs[0].answer(502);
  xhrs[0].push(ev('t1', 1));
  expect(events(notices)).toHaveLength(0);
  expect(conns).toEqual(['connecting', 'down']);
  xhrs[0].onerror?.();
  jest.advanceTimersByTime(100);
  expect(xhrs).toHaveLength(2);
});

it('stays quiet after stop', () => {
  const { s, xhrs, conns } = setup();
  s.start();
  s.stop();
  expect(xhrs[0].aborted).toBe(true);
  xhrs[0].onerror?.();
  jest.advanceTimersByTime(10_000);
  expect(xhrs).toHaveLength(1);
  expect(conns).toEqual(['connecting']);
});

it('resumes after a stop from the last seq without repeating events', () => {
  const { s, xhrs, notices } = setup();
  s.start();
  xhrs[0].answer(200);
  xhrs[0].push(ev('t1', 1) + ev('t2', 4));
  s.stop();
  jest.advanceTimersByTime(10_000);
  expect(xhrs).toHaveLength(1);

  s.resume();
  expect(xhrs[1].url).toContain(`?since=${encodeURIComponent('t1:1,t2:4')}`);
  xhrs[1].answer(200);
  xhrs[1].push(ev('t1', 1) + ev('t2', 4) + ev('t2', 5));
  expect(events(notices)).toHaveLength(3);
});

it('abandons a connection that hangs open when resumed', () => {
  const { s, xhrs, conns } = setup();
  s.start();
  xhrs[0].answer(200);
  s.resume();
  expect(xhrs[0].aborted).toBe(true);
  expect(xhrs).toHaveLength(2);
  expect(conns).toEqual(['connecting', 'up', 'connecting']);
});

it('counts a device with no tasks as connected once the headers arrive', () => {
  const { s, xhrs, conns } = setup();
  s.start();
  xhrs[0].answerHeaders(200);
  expect(conns).toEqual(['connecting', 'up']);
  jest.advanceTimersByTime(10_000);
  expect(xhrs[0].aborted).toBe(false);
  expect(xhrs).toHaveLength(1);
});

it('says it starts over on the first connection, not on a resume', () => {
  const { s, xhrs, notices } = setup();
  s.start();
  xhrs[0].answer(200);
  s.resume();
  xhrs[1].answer(200);
  expect(notices.map((n) => n.kind)).toEqual(['reset']);
});

it("loads a task's latest page, an older page, and resumes after the latest", async () => {
  const asked: number[] = [];
  const { s, xhrs, notices } = setup(async (task, before, limit) => {
    asked.push(before);
    const all = Array.from({ length: 150 }, (_, i) => ({
      task_id: task,
      seq: i + 1,
      ts: '',
      type: 'text_delta' as const,
    }));
    const older = before > 0 ? all.filter((e) => e.seq < before) : all;
    return older.slice(-limit);
  });
  s.start();
  xhrs[0].answer(200);
  await s.loadHistory('t1');
  expect(asked).toEqual([0]);
  const h = notices.find((n) => n.kind === 'history');
  expect(h?.kind === 'history' && h.complete).toBe(false);
  expect(h?.kind === 'history' && h.events[0].seq).toBe(51);
  await s.loadEarlier('t1', 51);
  expect(asked).toEqual([0, 51]);
  const earlier = notices.find((n) => n.kind === 'earlier');
  expect(earlier?.kind === 'earlier' && earlier.complete).toBe(true);
  expect(earlier?.kind === 'earlier' && earlier.events[0].seq).toBe(1);
  s.resume();
  expect(xhrs[1].url).toContain(`?since=${encodeURIComponent('t1:150')}`);
});
