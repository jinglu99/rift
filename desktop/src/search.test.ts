import { describe, expect, it } from 'vitest';
import { asked, highlight, jumpTarget, merge } from '../../shared/search';
import { conversation } from '../../shared/state';
import type { Event, TaskSearchHit } from '../../shared/types';

const hit = (id: string): TaskSearchHit =>
  ({
    task: { id },
    title_match: false,
    seq: 1,
    snippet: '',
    matches: 1,
  }) as TaskSearchHit;

describe('highlight', () => {
  it('marks every match, ignoring case', () => {
    expect(highlight('Login 和 login', 'LOGIN')).toEqual([
      { text: 'Login', mark: true },
      { text: ' 和 ', mark: false },
      { text: 'login', mark: true },
    ]);
  });
  it('leaves text without a match whole', () => {
    expect(highlight('首页', '登录')).toEqual([{ text: '首页', mark: false }]);
    expect(highlight('首页', '  ')).toEqual([{ text: '首页', mark: false }]);
    expect(highlight('', 'x')).toEqual([]);
  });
});

describe('asked', () => {
  const devices = [
    { id: '', online: true },
    { id: 'd1', online: true },
    { id: 'd2', online: false },
  ];
  const at = (device: string) => ({ device, path: '/w' });

  it('is every device that is online, and says which are not', () => {
    expect(asked(devices, null)).toEqual({ ask: ['', 'd1'], away: ['d2'] });
  });
  it('is where the project is, and says which of those cannot be asked', () => {
    expect(asked(devices, [at('d1'), at('d2')])).toEqual({
      ask: ['d1'],
      away: ['d2'],
    });
    expect(asked(devices, [at('d2')])).toEqual({ ask: [], away: ['d2'] });
  });
  it('counts a device that left the list as one that cannot be asked, once', () => {
    expect(asked(devices, [at('d9'), at('d9'), at('')])).toEqual({
      ask: [''],
      away: ['d9'],
    });
  });
});

describe('merge', () => {
  it('keeps device order and reports failures without dropping other results', () => {
    const r = merge(['', 'b', 'c'], {
      c: { hits: [hit('c1')] },
      b: { error: '这台设备现在离线' },
      '': { hits: [hit('a1'), hit('a2')] },
    });
    expect(r.rows.map((x) => `${x.device}:${x.hit.task.id}`)).toEqual([
      ':a1',
      ':a2',
      'c:c1',
    ]);
    expect(r.failed).toEqual([{ device: 'b', error: '这台设备现在离线' }]);
  });
});

describe('jumpTarget', () => {
  const ev = (seq: number, e: Partial<Event>) =>
    ({ task_id: 't', seq, ts: '', ...e }) as Event;
  const blocks = conversation([
    ev(1, { type: 'user_message', text: '你好' }),
    ev(2, { type: 'text_delta', text: '收' }),
    ev(3, { type: 'text_delta', text: '到' }),
    ev(4, { type: 'assistant_text', text: '收到' }),
    ev(5, { type: 'tool_call', tool: 'Bash', tool_use_id: 'u', input: {} }),
    ev(6, { type: 'user_message', text: '再来' }),
  ]);
  it('lands an answer hit on the block its chunks started', () => {
    expect(jumpTarget(blocks, 4)).toBe('2');
  });
  it('lands a message hit on that message', () => {
    expect(jumpTarget(blocks, 1)).toBe('1');
    expect(jumpTarget(blocks, 6)).toBe('6');
  });
  it('finds nothing before the first message', () => {
    expect(jumpTarget(blocks, 0)).toBeNull();
  });
});
