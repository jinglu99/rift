import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { joinMessage } from '../../shared/pasted';
import { queueOf } from '../../shared/state';
import type { Event } from '../../shared/types';
import { clearSent, composerMode, QueueList } from './Queue';

const ev = (seq: number, over: Partial<Event>): Event => ({
  task_id: 't1',
  seq,
  ts: '2026-12-15T08:00:00Z',
  type: 'queue',
  ...over,
});
const msg = (id: string, text: string) => ({
  id,
  text,
  created_at: '2026-12-15T08:00:00Z',
});

describe('queueOf', () => {
  it('is empty before any queue event', () => {
    expect(queueOf([ev(1, { type: 'user_message', text: 'hi' })])).toEqual({
      items: [],
      paused: false,
    });
  });

  it('takes the newest queue event, and a missing queue means empty', () => {
    const events = [
      ev(1, { queue: [msg('q1', 'a'), msg('q2', 'b')] }),
      ev(2, { type: 'turn_done' }),
      ev(3, { queue: [msg('q2', 'b')], queue_paused: true }),
    ];
    expect(queueOf(events)).toEqual({
      items: [msg('q2', 'b')],
      paused: true,
    });
    expect(queueOf([...events, ev(4, {})])).toEqual({
      items: [],
      paused: false,
    });
  });
});

describe('composerMode', () => {
  it.each([
    [false, false, 'send'],
    [false, true, 'send'],
    [true, false, 'interrupt'],
    [true, true, 'queue'],
  ] as const)('active=%s text=%s → %s', (active, text, want) => {
    expect(composerMode(active, text)).toBe(want);
  });
});

describe('QueueList', () => {
  const actions = {
    edit: async () => true,
    withdraw: () => {},
    steer: () => {},
    resume: () => {},
  };
  const html = (items: ReturnType<typeof msg>[], paused = false) =>
    renderToStaticMarkup(
      <QueueList
        home={{ device: '', id: 't1' }}
        queue={{ items, paused }}
        disabled={false}
        actions={actions}
      />,
    );

  it('renders nothing for an empty queue', () => {
    expect(html([])).toBe('');
  });

  it('lists queued messages in order with their actions', () => {
    const out = html([msg('q1', '先跑测试'), msg('q2', '再提交')]);
    expect(out).toContain('排队中 2 条');
    expect(out.indexOf('先跑测试')).toBeLessThan(out.indexOf('再提交'));
    expect(out.match(/立即插话/g)).toHaveLength(2);
    expect(out.match(/aria-label="撤回"/g)).toHaveLength(2);
    expect(out.match(/aria-label="编辑"/g)).toHaveLength(2);
    expect(out).not.toContain('继续');
  });

  it('says when the queue is paused and offers to continue', () => {
    const out = html([msg('q1', '先跑测试')], true);
    expect(out).toContain('排队的消息已暂停');
    expect(out).toContain('继续');
  });

  it('shows attached filenames on queued messages', () => {
    const out = renderToStaticMarkup(
      <QueueList
        home={{ device: '', id: 't1' }}
        queue={{
          items: [
            {
              ...msg('q1', ''),
              attachments: [
                {
                  id: 'a_1',
                  name: 'shot.png',
                  mime: 'image/png',
                  size: 67,
                  kind: 'image',
                },
              ],
            },
          ],
          paused: false,
        }}
        disabled={false}
        actions={actions}
      />,
    );
    expect(out).toContain('shot.png');
  });

  it('names pasted texts instead of showing all of them', () => {
    const text = joinMessage({ text: '看下', pastes: ['a\nb\nc'] });
    const out = renderToStaticMarkup(
      <QueueList
        home={{ device: '', id: 't1' }}
        queue={{ items: [msg('q1', text)], paused: false }}
        disabled={false}
        actions={actions}
      />,
    );
    expect(out).toContain('看下 [复制的文本，3 行]');
    expect(out).not.toContain('pasted_text');
  });
});

describe('clearSent', () => {
  it('clears the box only while it still holds what was sent', () => {
    expect(clearSent('别删 build')('别删 build')).toBe('');
    expect(clearSent('别删 build')('  别删 build \n')).toBe('');
    expect(clearSent('')('')).toBe('');
    // Typed after the denial showed up but before its reply came back: kept.
    expect(clearSent('别删 build')('[[bash go test ./a]]')).toBe(
      '[[bash go test ./a]]',
    );
    expect(clearSent('')('[[bash go test ./a]]')).toBe('[[bash go test ./a]]');
  });
});
