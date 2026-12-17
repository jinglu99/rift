import { describe, expect, it } from 'vitest';
import {
  baseName,
  clockTime,
  contextCategory,
  contextLevel,
  duration,
  fullTime,
  relativeTime,
  tokenCount,
} from '../../shared/format';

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

describe('clockTime', () => {
  const now = new Date(2026, 11, 16, 12, 0);
  it.each([
    [new Date(2026, 11, 16, 9, 5), '09:05'],
    [new Date(2026, 11, 15, 23, 59), '昨天 23:59'],
    [new Date(2026, 0, 1, 0, 0), '1月1日 00:00'],
    [new Date(2025, 11, 31, 18, 30), '2025年12月31日 18:30'],
  ])('%s', (t, want) => {
    expect(clockTime(t.toISOString(), now)).toBe(want);
  });
  it('shows nothing for a missing time', () => {
    expect(clockTime('', now)).toBe('');
    expect(clockTime('坏的', now)).toBe('');
  });
});

describe('fullTime', () => {
  it('spells out the date and seconds', () => {
    expect(fullTime(new Date(2026, 11, 6, 9, 5, 7).toISOString())).toBe(
      '2026年12月6日 09:05:07',
    );
    expect(fullTime('')).toBe('');
  });
});

describe('duration', () => {
  it.each([
    [0, '0 秒'],
    [999, '0 秒'],
    [45_000, '45 秒'],
    [62_000, '1 分 02 秒'],
    [59 * 60_000 + 59_000, '59 分 59 秒'],
    [3_600_000 + 5 * 60_000 + 30_000, '1 小时 05 分'],
    [-5, '0 秒'],
  ])('%d ms', (ms, want) => {
    expect(duration(ms)).toBe(want);
  });
});

describe('contextLevel', () => {
  it.each([
    [0, 'ok'],
    [79.9, 'ok'],
    [80, 'warn'],
    [94.9, 'warn'],
    [95, 'danger'],
    [120, 'danger'],
  ] as const)('%s percent → %s', (p, want) => {
    expect(contextLevel(p)).toBe(want);
  });
});

describe('tokenCount', () => {
  it.each([
    [0, '0'],
    [812, '812'],
    [1000, '1k'],
    [21500, '21.5k'],
    [81234, '81.2k'],
    [200000, '200k'],
    [999999, '1000k'],
    [1000000, '1M'],
    [1250000, '1.3M'],
  ])('%s → %s', (n, want) => {
    expect(tokenCount(n)).toBe(want);
  });
});

describe('contextCategory', () => {
  it('names the parts Claude Code reports in Chinese and keeps unknown ones', () => {
    expect(contextCategory('System prompt')).toBe('系统提示');
    expect(contextCategory('Messages')).toBe('对话消息');
    expect(contextCategory('Free space')).toBe('剩余空间');
    expect(contextCategory('Something new')).toBe('Something new');
  });
});

describe('baseName', () => {
  it.each([
    ['/Users/me/.hotspot_doc', '.hotspot_doc'],
    ['/Users/me/.hotspot_doc/', '.hotspot_doc'],
    ['C:\\data\\docs', 'docs'],
    ['/', '/'],
  ])('%s → %s', (p, want) => expect(baseName(p)).toBe(want));
});
