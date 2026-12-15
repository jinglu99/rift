import { describe, expect, it } from 'vitest';
import { conversation, initPending } from '../../shared/state';
import type { Event } from '../../shared/types';

let seq = 0;
const ev = (type: Event['type'], over: Partial<Event> = {}): Event => ({
  task_id: 't1',
  seq: ++seq,
  ts: '',
  type,
  ...over,
});

describe('init script in the conversation', () => {
  it('is one step at the top that streams output and ends done', () => {
    const start = [
      ev('init_script_start', { text: '修 bug' }),
      ev('status', { status: 'running' }),
      ev('init_script_output', { text: 'npm ci\n' }),
      ev('init_script_output', { text: 'added 10 packages\n' }),
    ];
    expect(conversation(start)).toEqual([
      {
        kind: 'init',
        key: 'init',
        state: 'running',
        output: 'npm ci\nadded 10 packages\n',
        error: '',
      },
    ]);
    const blocks = conversation([
      ...start,
      ev('init_script_done'),
      ev('user_message', { text: '修 bug' }),
      ev('assistant_text', { text: '好' }),
    ]);
    expect(blocks.map((b) => b.kind)).toEqual(['init', 'user', 'say']);
    expect(blocks[0]).toMatchObject({ state: 'done', error: '' });
  });

  it('shows why it failed, and a rerun starts the same step over', () => {
    const failed = [
      ev('init_script_start', { text: 'x' }),
      ev('init_script_output', { text: 'boom\n' }),
      ev('init_script_done', {
        is_error: true,
        text: '初始化脚本失败（退出码 3）',
      }),
      ev('status', { status: 'error', text: '初始化脚本失败（退出码 3）' }),
    ];
    expect(conversation(failed)).toEqual([
      {
        kind: 'init',
        key: 'init',
        state: 'failed',
        output: 'boom\n',
        error: '初始化脚本失败（退出码 3）',
      },
    ]);
    const rerun = conversation([
      ...failed,
      ev('init_script_start', { text: 'x' }),
      ev('init_script_output', { text: 'ok\n' }),
    ]);
    expect(rerun).toEqual([
      {
        kind: 'init',
        key: 'init',
        state: 'running',
        output: 'ok\n',
        error: '',
      },
    ]);
  });

  it('marks an interrupted run stopped', () => {
    const blocks = conversation([
      ev('init_script_start', { text: 'x' }),
      ev('init_script_done', { is_error: true, text: '初始化脚本被中断' }),
      ev('status', { status: 'interrupted' }),
    ]);
    expect(blocks[0]).toMatchObject({ kind: 'init', state: 'stopped' });
  });
});

describe('initPending', () => {
  it('holds until the first message reached the agent', () => {
    expect(initPending([])).toBe(false);
    expect(initPending([ev('user_message', { text: 'a' })])).toBe(false);
    const started = [ev('init_script_start', { text: 'a' })];
    expect(initPending(started)).toBe(true);
    expect(
      initPending([
        ...started,
        ev('init_script_done'),
        ev('user_message', { text: 'a' }),
      ]),
    ).toBe(false);
  });
});
