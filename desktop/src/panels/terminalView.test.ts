import { describe, expect, it } from 'vitest';
import {
  terminalStatus,
  type TerminalView,
} from '../../../shared/terminalview';

const start: TerminalView = { state: 'connecting', text: '正在连接…' };
const hello = (session: string, restarted = false, truncated = false) =>
  ({ type: 'hello', session, restarted, truncated }) as const;

describe('terminalStatus', () => {
  it('hides the bar once a first terminal is live', () => {
    expect(terminalStatus(start, hello('s1', true), '')).toEqual({
      state: 'live',
    });
  });

  it('says so when the shell it knew is gone', () => {
    expect(terminalStatus(start, hello('s2', true), 's1').text).toBe(
      '终端已重新开始',
    );
  });

  it('says so when older output was dropped', () => {
    expect(terminalStatus(start, hello('s1', false, true), 's1').text).toBe(
      '较早的部分输出已丢弃',
    );
  });

  it.each([
    [
      { type: 'reconnecting' } as const,
      'connecting',
      '连接断开，正在重连…',
      undefined,
    ],
    [{ type: 'replaced' } as const, 'ended', '终端在别处打开了', '在这里继续'],
    [
      { type: 'exit', code: 3 } as const,
      'ended',
      '终端已退出（退出码 3）',
      '重新打开',
    ],
    [
      { type: 'error', error: '只有设备主人能使用终端' } as const,
      'error',
      '只有设备主人能使用终端',
      '重试',
    ],
  ])('maps %o', (ev, state, text, action) => {
    expect(terminalStatus({ state: 'live' }, ev, 's1')).toEqual({
      state,
      text,
      ...(action ? { action } : {}),
    });
  });

  it('keeps the bar as it is for output', () => {
    const v: TerminalView = { state: 'live', text: '终端已重新开始' };
    expect(
      terminalStatus(v, { type: 'data', data: new Uint8Array() }, 's1'),
    ).toBe(v);
  });
});
