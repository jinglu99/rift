import { describe, expect, it } from 'vitest';
import { retryNotice } from '../../shared/state';
import type { Event } from '../../shared/types';

let seq = 0;
const ev = (type: Event['type'], over: Partial<Event> = {}): Event => ({
  task_id: 't1',
  seq: ++seq,
  ts: '',
  type,
  ...over,
});
const retry = (attempt: number, http_status?: number) =>
  ev('api_retry', {
    retry_attempt: attempt,
    retry_max: 10,
    retry_delay_ms: 1000,
    ...(http_status ? { http_status } : {}),
  });

describe('retryNotice', () => {
  it('shows the newest retry while the turn runs', () => {
    const evs = [
      ev('user_message', { text: '你好' }),
      retry(1, 503),
      retry(3, 429),
    ];
    expect(retryNotice(evs, 'running')).toBe(
      '模型服务暂时出错（请求太频繁，429），正在第 3/10 次重试…',
    );
  });

  it('explains the status in plain words', () => {
    const say = (s?: number) => retryNotice([retry(2, s)], 'running');
    expect(say(500)).toContain('（模型服务出错，500）');
    expect(say(529)).toContain('（模型服务太忙，529）');
    expect(say(408)).toContain('（请求超时，408）');
    expect(say(401)).toContain('（密钥或登录被拒绝，401）');
    expect(say(400)).toContain('（状态码 400）');
    expect(say()).toBe(
      '模型服务暂时出错（连不上模型服务），正在第 2/10 次重试…',
    );
    expect(
      retryNotice([ev('api_retry', { retry_attempt: 4 })], 'running'),
    ).toBe('模型服务暂时出错（连不上模型服务），正在第 4 次重试…');
  });

  it('goes away once output arrives or the turn ends', () => {
    for (const next of [
      ev('text_delta', { text: '好' }),
      ev('assistant_text', { text: '好' }),
      ev('tool_call', { tool: 'Bash', tool_use_id: 'u1' }),
      ev('turn_done'),
      ev('error', { text: '出错' }),
      ev('status', { status: 'interrupted' }),
    ])
      expect(retryNotice([retry(2, 503), next], 'running')).toBe('');
  });

  it('stays through bookkeeping that is not output', () => {
    const evs = [
      retry(2, 503),
      ev('queue', { queue: [] }),
      ev('title', { text: 't' }),
    ];
    expect(retryNotice(evs, 'running')).not.toBe('');
  });

  it('shows nothing when the task is not running or never retried', () => {
    expect(retryNotice([retry(2, 503)], 'error')).toBe('');
    expect(retryNotice([retry(2, 503)], 'idle')).toBe('');
    expect(retryNotice([ev('user_message')], 'running')).toBe('');
    expect(retryNotice([], 'running')).toBe('');
  });
});
