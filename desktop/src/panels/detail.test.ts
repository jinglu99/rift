import { describe, expect, it } from 'vitest';
import {
  conversation,
  type Step,
  type ThinkBlock,
} from '../../../shared/state';
import type { Event } from '../../../shared/types';
import { detailName, detailOf, findDetail } from '../../../shared/detail';

let seq = 0;
const ev = (type: Event['type'], over: Partial<Event> = {}): Event => ({
  task_id: 't1',
  seq: ++seq,
  ts: '',
  type,
  ...over,
});
const step = (tool: string): Step => ({
  kind: 'tool',
  key: '1',
  id: 'u1',
  tool,
  input: {},
  state: 'done',
});

describe('detailOf', () => {
  it('sends commands and thoughts to the detail slot and edits to review', () => {
    const think: ThinkBlock = {
      kind: 'think',
      key: '1',
      text: '想',
      streaming: false,
    };
    const cases: [string, Step | ThinkBlock, ReturnType<typeof detailOf>][] = [
      ['command', step('Bash'), 'detail'],
      ['thought', think, 'detail'],
      ['edit', step('Edit'), 'review'],
      ['write', step('Write'), 'review'],
      ['multi edit', step('MultiEdit'), 'review'],
      ['notebook', step('NotebookEdit'), 'review'],
      ['read', step('Read'), null],
      ['question', step('AskUserQuestion'), null],
    ];
    for (const [name, b, want] of cases) expect(detailOf(b), name).toBe(want);
  });
});

describe('findDetail', () => {
  const items = conversation([
    ev('thinking', { text: '先看' }),
    ev('tool_call', {
      tool: 'Bash',
      tool_use_id: 'u1',
      input: { command: 'ls' },
    }),
    ev('tool_call', {
      tool: 'Bash',
      tool_use_id: 'u2',
      input: { command: 'pwd' },
    }),
    ev('tool_call', { tool: 'Agent', tool_use_id: 'a1', input: {} }),
    ev('thinking', { text: '子', parent_tool_use_id: 'a1' }),
    ev('tool_call', {
      tool: 'Bash',
      tool_use_id: 'u3',
      input: { command: 'go vet' },
      parent_tool_use_id: 'a1',
    }),
  ]);
  const key = (i: number) => String(seq - 6 + i);
  it('finds a thought, a step in a group, and what a sub-agent did', () => {
    expect(findDetail(items, key(1))).toMatchObject({
      kind: 'think',
      text: '先看',
    });
    expect(findDetail(items, key(3))).toMatchObject({ kind: 'tool', id: 'u2' });
    expect(findDetail(items, key(5))).toMatchObject({
      kind: 'think',
      text: '子',
    });
    expect(findDetail(items, key(6))).toMatchObject({ kind: 'tool', id: 'u3' });
  });
  it('finds nothing for a sub-agent card or a key that is gone', () => {
    expect(findDetail(items, key(4))).toBeNull();
    expect(findDetail(items, 'x')).toBeNull();
  });
});

describe('detailName', () => {
  it('names the tab after what it shows', () => {
    expect(detailName(step('Bash'))).toBe('命令');
    expect(
      detailName({ kind: 'think', key: '1', text: '', streaming: true }),
    ).toBe('思考过程');
    expect(detailName(null)).toBe('详情');
  });
});
