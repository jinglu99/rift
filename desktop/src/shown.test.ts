import { describe, expect, it } from 'vitest';
import {
  lastReplies,
  look,
  nothingShown,
  readsMatter,
  repliedAt,
  type Shown,
  toTell,
  wasTold,
} from '../../shared/shown';
import { conversation, type DeviceTask } from '../../shared/state';
import type { Event } from '../../shared/types';
import { aTask } from './testtask';

const ev = (seq: number, type: Event['type'], over: Partial<Event> = {}) =>
  ({ seq, task_id: 'b', ts: '', type, ...over }) as Event;
const HIGH = 500;
const whole = (s: Shown) => [...s.whole];
const at = (seq: number) => () => seq;

describe('a reply that was on screen as a whole', () => {
  it('counts once its beginning and its end were both in sight', () => {
    const s = nothingShown();
    // Longer than the page: opened at its end, its beginning has yet to be scrolled to.
    look(s, [{ key: '4', top: -700, bottom: 480 }], HIGH, at(6));
    expect(whole(s)).toEqual([]);
    look(s, [{ key: '4', top: -200, bottom: 980 }], HIGH, at(6));
    expect(whole(s)).toEqual([]);
    look(s, [{ key: '4', top: 20, bottom: 1200 }], HIGH, at(6));
    expect(whole(s)).toEqual([6]);
  });

  it('does not count out of sight, or on a page with no room', () => {
    const s = nothingShown();
    const boxes = [
      { key: '1', top: -300, bottom: -10 },
      { key: '2', top: 510, bottom: 700 },
      { key: '3', top: 480, bottom: 620 },
    ];
    look(s, boxes, HIGH, at(9));
    look(s, [{ key: '4', top: 0, bottom: 0 }], 0, at(9));
    expect(whole(s)).toEqual([]);
  });

  it('has no end while more of it is to come', () => {
    const s = nothingShown();
    const box = { key: '4', top: 20, bottom: 90 };
    look(s, [box], HIGH, () => undefined);
    expect(whole(s)).toEqual([]);
    // It grew past the page meanwhile.
    look(s, [{ ...box, top: -400, bottom: 700 }], HIGH, at(6));
    expect(whole(s)).toEqual([]);
    look(s, [{ ...box, top: -700, bottom: 400 }], HIGH, at(6));
    expect(whole(s)).toEqual([6]);
  });

  it('ends with the event that has all of it', () => {
    const evs = [
      ev(1, 'user_message', { text: '在吗' }),
      ev(2, 'text_delta', { text: '好' }),
      ev(3, 'text_delta', { text: '的' }),
      ev(4, 'text_delta', { text: '…', parent_tool_use_id: 'x' }),
      ev(5, 'assistant_text', { text: '好的' }),
      ev(6, 'text_delta', { text: '还' }),
      ev(7, 'status', { status: 'interrupted' }),
      ev(8, 'user_message', { text: '？' }),
      ev(9, 'assistant_text', { text: '在' }),
    ];
    expect(repliedAt(evs, '2')).toBe(5);
    // Cut off: the next reply is not its end.
    expect(repliedAt(evs, '6')).toBeUndefined();
    expect(repliedAt(evs, '9')).toBe(9);
    expect(repliedAt(evs, '77')).toBeUndefined();
    expect(repliedAt(evs.slice(0, 3), '2')).toBeUndefined();
    expect(lastReplies(conversation(evs))).toEqual(['2', '6', '9']);
  });

  it('is told once, and again when that did not get through', () => {
    const s = nothingShown();
    expect(toTell(s)).toBeNull();
    look(s, [{ key: '4', top: 0, bottom: 90 }], HIGH, at(6));
    const req = toTell(s)!;
    expect(req).toEqual({ shown: [6] });
    expect(toTell(s)).toEqual(req);
    look(s, [{ key: '7', top: 100, bottom: 190 }], HIGH, at(8));
    wasTold(s, req);
    expect(toTell(s)).toEqual({ shown: [8] });
  });

  it('matters with a boss and in what one gave away', () => {
    const t = (over: object) =>
      ({ ...aTask(over), device: '', key: 'k' }) as DeviceTask;
    expect(readsMatter(t({ role: 'boss' }))).toBe(true);
    expect(readsMatter(t({ role: 'boss_chat' }))).toBe(true);
    expect(readsMatter(t({ parent_task_id: 'b' }))).toBe(true);
    expect(readsMatter(t({}))).toBe(false);
  });
});
