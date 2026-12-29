import { describe, expect, it } from 'vitest';
import { freshSeen, isUnseen, see } from '../../shared/seen';
import { conversation, type DeviceTask } from '../../shared/state';
import type { Event } from '../../shared/types';
import {
  asOf,
  firstUnseen,
  lineAt,
  readOn,
  seenUntil,
  unseenIndex,
} from '../../shared/unseen';

const start = Date.parse('2026-12-28T10:00:00Z');
const at = (min: number) => new Date(start + min * 60_000).toISOString();
const ms = (min: number) => start + min * 60_000;

let seq = 0;
const ev = (min: number, over: Partial<Event>): Event => ({
  task_id: 't',
  seq: ++seq,
  ts: at(min),
  type: 'assistant_text',
  ...over,
});
const asks = (min: number) => ev(min, { type: 'user_message', text: '问' });
const says = (min: number) => ev(min, { text: '答' });
const ends = (min: number) => ev(min, { type: 'turn_done' });
const from = (over = {}) =>
  [
    { kind: 'done', task_id: 'w', title: '活', ...over },
  ] as unknown as Event['from'];

const t = (over: Partial<DeviceTask> = {}) =>
  ({
    key: '/t',
    device: '',
    id: 't',
    status: 'idle',
    created_at: at(0),
    updated_at: at(9),
    created_by: 'me',
    ...over,
  }) as DeviceTask;

describe('firstUnseen', () => {
  it('is the first thing said after the user last looked', () => {
    const events = [asks(0), says(1), ends(1), asks(5), says(6), says(7)];
    // They wrote the message at 5 themselves, elsewhere.
    expect(firstUnseen(events, ms(2), true)?.seq).toBe(events[4].seq);
    expect(firstUnseen(events, ms(6), true)?.seq).toBe(events[5].seq);
  });

  it('is nothing once all was seen, whatever ends or settles after it', () => {
    const events = [
      asks(0),
      says(1),
      ev(2, { type: 'tool_result', tool_use_id: 'x' }),
      ev(3, { type: 'permission_resolved' }),
      ends(3),
    ];
    expect(firstUnseen(events, ms(1), true)).toBeNull();
    expect(firstUnseen([], ms(1), true)).toBeNull();
  });

  it('counts what other tasks say, but not what repeats the user', () => {
    const own = ev(3, {
      type: 'user_message',
      from: from({ answer: { id: 'a', said: 'yes' } }),
    });
    const report = ev(4, { type: 'user_message', from: from() });
    expect(firstUnseen([says(1), own, report], ms(2), true)?.seq).toBe(
      report.seq,
    );
    expect(firstUnseen([says(1), own], ms(2), true)).toBeNull();
  });

  it('leaves out what a sub-agent does within its card', () => {
    const inner = ev(3, { type: 'tool_call', parent_tool_use_id: 'p' });
    expect(firstUnseen([says(1), inner], ms(2), true)).toBeNull();
  });

  it('says when an older page may hold an earlier one', () => {
    const page = [says(5), says(6)];
    expect(firstUnseen(page, ms(2), false)).toEqual({
      seq: page[0].seq,
      more: true,
    });
    expect(firstUnseen(page, ms(2), true)?.more).toBe(false);
    expect(firstUnseen(page, ms(5), false)).toEqual({
      seq: page[1].seq,
      more: false,
    });
  });

  it('starts after what a fork copied', () => {
    const events = [asks(3), says(4), ev(5, { type: 'forked' })];
    expect(firstUnseen(events, ms(1), false)).toBeNull();
    const next = says(8);
    expect(firstUnseen([...events, next], ms(1), false)).toEqual({
      seq: next.seq,
      more: false,
    });
  });

  it('follows a task that was only just made, and not one left alone since', () => {
    const quick = [asks(0), says(0.5)];
    expect(firstUnseen(quick, ms(-5), true, at(0))).toBeNull();
    const long = [asks(0), says(0.5), says(8)];
    expect(firstUnseen(long, ms(-5), true, at(0))?.seq).toBe(long[1].seq);
    // Looked at since it was made: what is new is new, however soon.
    expect(firstUnseen(quick, ms(0.1), true, at(0))?.seq).toBe(quick[1].seq);
  });
});

describe('seenUntil', () => {
  const seen = freshSeen('me', ms(-60));

  it('takes the latest of what was looked at here and elsewhere', () => {
    const here = see(seen, [t({ updated_at: at(3) })], ms(3));
    expect(seenUntil(t(), 'me', here)).toBe(ms(3));
    expect(seenUntil(t({ seen_at: at(5) }), 'me', here)).toBe(ms(5));
    // Opened on the phone while it ran.
    expect(seenUntil(t({ opened_at: at(6) }), 'me', here)).toBe(ms(6));
    expect(seenUntil(t(), 'me', seen)).toBe(ms(-60));
  });

  it('is how far they read when they left before the end', () => {
    const here = see(seen, [t({ updated_at: at(9) })], ms(10), { to: ms(4) });
    expect(seenUntil(t(), 'me', here)).toBe(ms(4));
    // What this client told the device about it changes nothing.
    const told = t({ seen_at: at(9), opened_at: at(10) });
    expect(seenUntil(told, 'me', here)).toBe(ms(4));
    // It is no news any more all the same.
    expect(isUnseen(t(), 'me', here)).toBe(false);
  });

  it('is all of it once they looked elsewhere since, or said so', () => {
    const here = see(seen, [t({ updated_at: at(5) })], ms(6), { to: ms(4) });
    expect(seenUntil(t({ opened_at: at(8) }), 'me', here)).toBe(ms(8));
    expect(seenUntil(t({ seen_at: at(9) }), 'me', here)).toBe(ms(9));
    const dismissed = see(here, [t()], ms(10), { opened: false });
    expect(seenUntil(t(), 'me', dismissed)).toBe(ms(9));
    // Renaming it is not reading it.
    const renamed = see(here, [t()], ms(6), { opened: false, own: 60_000 });
    expect(seenUntil(t(), 'me', renamed)).toBe(ms(4));
    const again = see(here, [t()], ms(10));
    expect(seenUntil(t(), 'me', again)).toBe(ms(9));
  });

  it('is all of an old task nothing is kept of, and the start of one made since', () => {
    expect(seenUntil(t({ created_at: at(-90) }), 'me', seen)).toBe(Infinity);
    expect(seenUntil(t({ created_at: at(-30) }), 'me', seen)).toBe(ms(-60));
    // As versions before kept it.
    const old = { ...seen, at: { '/t': { up: ms(3), on: ms(3) } } };
    expect(seenUntil(t({ created_at: at(-90) }), 'me', old)).toBe(ms(3));
  });

  it('is not known before the record is read, and all for what others made', () => {
    expect(seenUntil(t(), 'me', undefined)).toBeUndefined();
    expect(seenUntil(t({ created_by: 'you' }), 'me', seen)).toBe(Infinity);
  });
});

describe('asOf', () => {
  it('counts all that was said as seen, also while riftd sent no newer task', () => {
    const running = t({ status: 'running', updated_at: at(1) });
    const left = asOf(running, [asks(1), says(4)]);
    const seen = see(freshSeen('me', ms(-60)), [left], ms(4));
    expect(seenUntil(running, 'me', seen)).toBe(ms(4));
    expect(asOf(running, [says(0)])).toBe(running);
    expect(asOf(running)).toBe(running);
  });
});

describe('lineAt', () => {
  it('is above the first the user has not seen, below what they have', () => {
    const events = [asks(0), says(1), says(3), says(4)];
    expect(lineAt(events, ms(2), true)).toBe(events[2].seq);
  });

  it('is nowhere when nothing is new, or all of it', () => {
    expect(lineAt([asks(0), says(1)], ms(2), true)).toBeNull();
    // Made on another device and not looked at yet: there is nothing old to tell it from.
    expect(lineAt([asks(3), says(4)], ms(2), true, at(3))).toBeNull();
  });

  it('is below what a fork was made from, as the user knows that', () => {
    const events = [asks(3), says(4), ev(5, { type: 'forked' }), says(6)];
    expect(lineAt(events, ms(2), true, at(3))).toBe(events[3].seq);
  });

  it('is not known while an older page may hold an earlier one', () => {
    expect(lineAt([says(3), says(4)], ms(2), false)).toBeUndefined();
  });
});

describe('unseenIndex', () => {
  it('is the answer that went on after the user left', () => {
    const events = [
      asks(0),
      ev(1, { type: 'text_delta', text: '一' }),
      ev(3, { type: 'text_delta', text: '二' }),
      ev(4, { type: 'user_message', text: '再问' }),
    ];
    const blocks = conversation(events);
    const first = firstUnseen(events, ms(2), true)!;
    expect(unseenIndex(blocks, first.seq)).toBe(1);
    expect(blocks[1].kind).toBe('say');
  });

  it('is the group of steps that a later one joined', () => {
    const events = [
      asks(0),
      ev(1, { type: 'tool_call', tool: 'Read', tool_use_id: 'a' }),
      ev(3, { type: 'tool_call', tool: 'Read', tool_use_id: 'b' }),
      says(4),
    ];
    const first = firstUnseen(events, ms(2), true)!;
    expect(unseenIndex(conversation(events), first.seq)).toBe(1);
  });
});

describe('readOn', () => {
  const events = [asks(0), says(1), says(3), says(5), says(7)];
  const blocks = conversation(events);
  const upTo = (n: number) => (key: string) =>
    blocks.findIndex((b) => b.key === key) < n;

  it('is up to the first one that was not in sight as a whole', () => {
    const read = readOn(events, blocks, ms(2), false, upTo(3));
    expect(firstUnseen(events, read, true)?.seq).toBe(events[3].seq);
    // Going up again takes nothing back.
    expect(readOn(events, blocks, read, false, upTo(0))).toBe(read);
  });

  it('is all of it at the end, or once everything was in sight', () => {
    expect(readOn(events, blocks, ms(2), true, upTo(0))).toBe(ms(7));
    expect(readOn(events, blocks, ms(2), false, upTo(9))).toBe(ms(7));
    expect(readOn(events, blocks, Infinity, false, upTo(0))).toBe(Infinity);
  });

  it('stays at the start of an answer longer than the screen', () => {
    const read = readOn(events, blocks, ms(2), false, upTo(2));
    expect(firstUnseen(events, read, true)?.seq).toBe(events[2].seq);
  });
});
