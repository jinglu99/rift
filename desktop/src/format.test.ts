import { describe, expect, it } from 'vitest';
import { relativeTime } from '../../shared/format';

describe('relativeTime', () => {
  const now = new Date(2026, 11, 14, 12, 0);
  it.each([
    [new Date(2026, 11, 14, 11, 59, 40), '刚刚'],
    [new Date(2026, 11, 14, 11, 37), '23 分钟'],
    [new Date(2026, 11, 14, 9, 5), '09:05'],
    [new Date(2026, 11, 12, 9, 5), '12月12日'],
  ])('%s', (t, want) => {
    expect(relativeTime(t.toISOString(), now)).toBe(want);
  });
});
