import { describe, expect, it } from 'vitest';
import { isUnseen, see } from '../../shared/seen';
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
