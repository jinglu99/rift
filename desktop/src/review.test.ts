import { describe, expect, it } from 'vitest';
import { lineDiff, reviewFiles } from '../../shared/review';
import type { Event } from '../../shared/types';

let seq = 0;
const ev = (type: Event['type'], over: Partial<Event> = {}): Event => ({
  task_id: 't',
  seq: ++seq,
  ts: '',
  type,
  ...over,
});
const signs = (lines: { sign: string; text: string }[]) =>
  lines.map((l) => l.sign + l.text);

describe('lineDiff', () => {
  it('keeps unchanged lines as context between removed and added ones', () => {
    expect(signs(lineDiff('a\nb\nc\nd', 'a\nB\nc\nd\ne'))).toEqual([
      ' a',
      '-b',
      '+B',
      ' c',
      ' d',
      '+e',
    ]);
  });

  it('treats an empty side as no lines and ignores one trailing newline', () => {
    expect(signs(lineDiff('', 'x\n'))).toEqual(['+x']);
    expect(signs(lineDiff('x\ny\n', ''))).toEqual(['-x', '-y']);
    expect(lineDiff('same\n', 'same')).toEqual([{ sign: ' ', text: 'same' }]);
  });

  it('falls back to all removed then all added for very large edits', () => {
    const big = Array.from({ length: 3000 }, (_, i) => `l${i}`).join('\n');
    const d = lineDiff(big, big + '\nz');
    expect(d).toHaveLength(6001);
    expect(d[0].sign).toBe('-');
    expect(d[3000].sign).toBe('+');
  });
});

describe('reviewFiles', () => {
  it('groups each edit into a hunk per file with counts', () => {
    const f = reviewFiles(
      [
        ev('tool_call', {
          tool: 'Edit',
          tool_use_id: 'u1',
          input: {
            file_path: '/w/a.go',
            old_string: 'x\nkeep',
            new_string: 'y\nz\nkeep',
          },
        }),
        ev('tool_result', { tool_use_id: 'u1', text: 'ok' }),
        ev('tool_call', {
          tool: 'Write',
          tool_use_id: 'u2',
          input: { file_path: '/w/b.go', content: 'package b\n' },
        }),
        ev('tool_call', {
          tool: 'MultiEdit',
          tool_use_id: 'u3',
          parent_tool_use_id: 'agent1',
          input: {
            file_path: '/w/a.go',
            edits: [
              { old_string: 'p', new_string: 'q' },
              { old_string: 'r', new_string: '' },
            ],
          },
        }),
      ],
      '/w',
    );
    expect(f.map((x) => [x.path, x.added, x.removed, x.hunks.length])).toEqual([
      ['a.go', 3, 3, 2],
      ['b.go', 1, 0, 1],
    ]);
    expect(f[0].hunks[0].tool).toBe('Edit');
    expect(signs(f[0].hunks[0].lines)).toEqual(['-x', '+y', '+z', ' keep']);
    expect(signs(f[0].hunks[1].lines)).toEqual(['-p', '+q', '-r']);
    expect(signs(f[1].hunks[0].lines)).toEqual(['+package b']);
  });

  it('reviews notebook cells and edits named by a relative path, and skips a call without a file', () => {
    const f = reviewFiles(
      [
        ev('tool_call', {
          tool: 'NotebookEdit',
          tool_use_id: 'u1',
          input: { notebook_path: '/w/n.ipynb', new_source: 'print(1)\n' },
        }),
        ev('tool_call', {
          tool: 'Edit',
          tool_use_id: 'u2',
          input: { file_path: 'src/a.go', old_string: 'x', new_string: 'y' },
        }),
        ev('tool_call', {
          tool: 'Edit',
          tool_use_id: 'u3',
          input: { old_string: 'x', new_string: 'y' },
        }),
        ev('tool_call', {
          tool: 'MultiEdit',
          tool_use_id: 'u4',
          input: { file_path: '/w/b.go', edits: 'not a list' },
        }),
      ],
      '/w',
    );
    expect(
      f.map((x) => [
        x.path,
        x.added,
        x.removed,
        x.hunks.map((h) => signs(h.lines)),
      ]),
    ).toEqual([
      ['n.ipynb', 1, 0, [['+print(1)']]],
      ['src/a.go', 1, 1, [['-x', '+y']]],
      ['b.go', 0, 0, [[]]],
    ]);
  });

  it('skips denied and failed edits and tools that do not edit', () => {
    const f = reviewFiles(
      [
        ev('tool_call', {
          tool: 'Edit',
          tool_use_id: 'u1',
          input: { file_path: '/w/c.go', old_string: 'a', new_string: 'b' },
        }),
        ev('permission_request', { request_id: 'p1', tool_use_id: 'u1' }),
        ev('permission_resolved', { request_id: 'p1', decision: 'deny' }),
        ev('tool_call', {
          tool: 'Edit',
          tool_use_id: 'u2',
          input: { file_path: '/w/d.go', old_string: 'a', new_string: 'b' },
        }),
        ev('tool_result', {
          tool_use_id: 'u2',
          text: 'String to replace not found',
          is_error: true,
        }),
        ev('tool_call', {
          tool: 'Read',
          tool_use_id: 'u3',
          input: { file_path: '/w/e.go' },
        }),
      ],
      '/w',
    );
    expect(f).toEqual([]);
  });
});
