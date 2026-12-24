import { describe, expect, it } from 'vitest';
import { portError, untilText } from '../../shared/portgrants';

describe('portError', () => {
  it.each(['1', '3000', ' 65535 '])('takes %j', (p) =>
    expect(portError(p)).toBe(''),
  );
  it.each(['', '0', '65536', '-1', '3000a', '3.5', '1e3', 'localhost:3000'])(
    'refuses %j',
    (p) => expect(portError(p)).toContain('65535'),
  );
});

describe('untilText', () => {
  const now = new Date('2026-12-24T00:00:00Z');
  it.each([
    ['2026-12-25T00:00:00Z', '还有 24 小时自动收回'],
    ['2026-12-24T01:00:00Z', '还有 1 小时自动收回'],
    ['2026-12-24T00:59:00Z', '还有 59 分钟自动收回'],
    ['2026-12-24T00:00:10Z', '还有 1 分钟自动收回'],
    ['2026-12-23T00:00:00Z', '已经收回'],
    ['nonsense', '已经收回'],
  ])('%s', (at, want) => expect(untilText(at, now)).toBe(want));
});
