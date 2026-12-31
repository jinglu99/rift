import { describe, expect, it, vi } from 'vitest';
import {
  freshSeen,
  isUnseen,
  lastOpened,
  see,
  seenTeller,
  seenToTell,
} from '../../shared/seen';
import type { DeviceTask } from '../../shared/state';
import { changeSeen, openSeen } from './seen';
import { aTask } from './testtask';

const start = Date.parse('2026-12-24T08:00:00Z');
const t = (id: string, min: number): DeviceTask => ({
  ...aTask({ id, updated_at: new Date(start + min * 60_000).toISOString() }),
  device: '',
  key: id,
});

function memory(at: Record<string, string> = {}) {
  return {
    at,
    getItem: (k: string) => at[k] ?? null,
    setItem: (k: string, v: string) => void (at[k] = v),
    removeItem: (k: string) => void delete at[k],
  };
}
const full = {
  getItem: () => null,
  setItem: () => {
    throw new Error('full');
  },
  removeItem: () => {},
};

describe('what was looked at on this computer', () => {
  it('starts with everything from before as seen, and remembers where it started', () => {
    const s = memory();
    const seen = openSeen(s, 'u1', start)!;
    expect(isUnseen(t('old', -5), 'u1', seen)).toBe(false);
    // What ends between two starts of the app is news.
    const later = openSeen(s, 'u1', start + 3_600_000)!;
    expect(isUnseen(t('new', 5), 'u1', later)).toBe(true);
  });

  it('takes what a boss did without needing the user for no news', () => {
    const seen = freshSeen('u1', start);
    const boss = (over: Partial<DeviceTask>): DeviceTask => ({
      ...t('b', 5),
      status: 'idle',
      role: 'boss_chat',
      ...over,
    });
    expect(isUnseen(boss({}), 'u1', seen)).toBe(true);
    expect(isUnseen(boss({ hushed: true }), 'u1', seen)).toBe(false);
    // What it had said before that is.
    expect(isUnseen(boss({ hushed: true, unread: 1 }), 'u1', seen)).toBe(true);
    expect(isUnseen(boss({ hushed: true, status: 'error' }), 'u1', seen)).toBe(
      true,
    );
    // Of other tasks it only says that their boss tells of them.
    const work = boss({ hushed: true, role: undefined });
    expect(isUnseen(work, 'u1', seen)).toBe(true);
  });

  it('keeps what was marked', () => {
    const s = memory();
    const seen = openSeen(s, 'u1', start)!;
    const next = changeSeen(s, seen, start, (x) => see(x, [t('a', 5)], start));
    expect(isUnseen(t('a', 5), 'u1', next)).toBe(false);
    expect(isUnseen(t('a', 5), 'u1', openSeen(s, 'u1', start))).toBe(false);
    expect(isUnseen(t('a', 6), 'u1', next)).toBe(true);
  });

  it('adds to what another window marked meanwhile', () => {
    const s = memory();
    const mine = openSeen(s, 'u1', start)!;
    changeSeen(s, mine, start, (x) => see(x, [t('there', 5)], start));
    const both = changeSeen(s, mine, start, (x) =>
      see(x, [t('here', 5)], start),
    );
    expect(isUnseen(t('there', 5), 'u1', both)).toBe(false);
    expect(isUnseen(t('here', 5), 'u1', both)).toBe(false);
  });

  it('starts over for another user, and is gone after logging out', () => {
    const s = memory();
    openSeen(s, 'u1', start);
    expect(openSeen(s, 'u2', start + 60_000)?.since).toBe(start + 60_000);
    expect(openSeen(s, '', start)).toBeUndefined();
    expect(s.at).toEqual({});
  });

  it('starts over when what was stored cannot be read', () => {
    expect(openSeen(memory({ 'rift.seen': '{' }), 'u1', start)?.at).toEqual({});
    expect(openSeen(memory({ 'rift.seen': '7' }), 'u1', start)?.at).toEqual({});
  });

  it('still works for this run when nothing can be stored', () => {
    const seen = openSeen(full, 'u1', start)!;
    const next = changeSeen(full, seen, start + 600_000, (x) =>
      see(x, [t('a', 5)], start),
    );
    expect(isUnseen(t('a', 5), 'u1', next)).toBe(false);
    expect(isUnseen(t('b', 5), 'u1', next)).toBe(true);
  });
});

describe('what was looked at on another device', () => {
  const at = (min: number) => new Date(start + min * 60_000).toISOString();
  const seen = freshSeen('u1', start);

  it('is not marked here, until something new comes', () => {
    const task = { ...t('a', 5), seen_at: at(5) };
    expect(isUnseen(task, 'u1', seen)).toBe(false);
    expect(isUnseen({ ...task, updated_at: at(6) }, 'u1', seen)).toBe(true);
    // What was looked at here later than there counts, and the other way round.
    const here = see(seen, [t('a', 6)], start);
    expect(isUnseen({ ...task, updated_at: at(6) }, 'u1', here)).toBe(false);
  });

  it('was open when it last was on any of them', () => {
    const task = { ...t('a', 5), opened_at: at(20) };
    expect(lastOpened(task, 'u1', seen)).toBe(start + 20 * 60_000);
    const here = (min: number) => see(seen, [task], start + min * 60_000);
    expect(lastOpened(task, 'u1', here(10))).toBe(start + 20 * 60_000);
    expect(lastOpened(task, 'u1', here(30))).toBe(start + 30 * 60_000);
    expect(lastOpened(t('a', 5), 'u1', seen)).toBe(start + 5 * 60_000);
    // When somebody else had their own task open is nothing to this user.
    expect(lastOpened({ ...task, created_by: 'u2' }, 'u1', seen)).toBe(
      start + 5 * 60_000,
    );
  });

  it('is told what it does not know yet, and nothing else', () => {
    const task = t('a', 5);
    const opened = see(seen, [task], start + 600_000);
    const all = { seen_at: at(5), opened_at: at(10) };
    expect(seenToTell(task, 'u1', seen)).toBeNull();
    expect(seenToTell(task, 'u1', opened)).toEqual(all);
    expect(seenToTell({ ...task, ...all }, 'u1', opened)).toBeNull();
    expect(seenToTell({ ...task, created_by: 'u2' }, 'u1', opened)).toBeNull();
    // 全部看过 did not open it.
    const dismissed = see(seen, [task], start, { opened: false });
    expect(seenToTell(task, 'u1', dismissed)).toEqual({ seen_at: at(5) });
    // Something new came since, or is still to come.
    const later = { ...task, updated_at: at(6) };
    expect(seenToTell(later, 'u1', opened)).toEqual({ opened_at: at(10) });
    expect(seenToTell({ ...task, status: 'running' }, 'u1', opened)).toEqual({
      opened_at: at(10),
    });
    // The user renamed it here: no news on the others either.
    const renamed = see(seen, [task], start + 360_000, {
      opened: false,
      own: 60_000,
    });
    expect(seenToTell(later, 'u1', renamed)).toEqual({ seen_at: at(6) });
  });

  it('is told once, again after the device was away or did not answer, but not when it refused', async () => {
    const task = { ...t('a', 5), device: 'nB', key: 'nB/a' };
    const opened = see(seen, [task], start);
    const settle = () => new Promise((r) => setTimeout(r));
    let online = true;
    const tell = vi.fn(async () => true);
    const run = seenTeller(tell);
    const go = async () => {
      run([task], 'u1', opened, () => online);
      await settle();
    };
    await go();
    await go();
    expect(tell).toHaveBeenCalledTimes(1);
    online = false;
    await go();
    expect(tell).toHaveBeenCalledTimes(1);
    online = true;
    await go();
    expect(tell).toHaveBeenCalledTimes(2);

    for (const lost of [
      async () => false,
      async () => {
        throw new Error('gone');
      },
    ]) {
      const again = vi.fn(lost);
      const lose = seenTeller(again);
      for (let i = 0; i < 2; i++) {
        lose([task], 'u1', opened, () => true);
        await settle();
      }
      expect(again).toHaveBeenCalledTimes(2);
    }
  });
});
