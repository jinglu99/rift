import { describe, expect, it } from 'vitest';
import type { SlashCommand } from '../../shared/types';
import {
  complete,
  matchCommands,
  shouldFetchCommands,
  slashKey,
} from '../../shared/slash';

const cmd = (name: string, description = '', argument_hint = '') => ({
  name,
  description,
  argument_hint,
});
const list: SlashCommand[] = [
  cmd('review', 'Review a pull request', '[pr-number]'),
  cmd('compact', 'Clear conversation history but keep a summary'),
  cmd('cost', 'Show the total cost'),
  cmd('context', 'Visualize current context usage'),
  cmd('pr-comments', 'Get comments from a GitHub pull request'),
];
const names = (text: string) => matchCommands(list, text)?.map((c) => c.name);

describe('matchCommands', () => {
  it('lists every command for a bare slash, in the order Claude gave', () => {
    expect(names('/')).toEqual(list.map((c) => c.name));
  });

  it('puts name prefixes first, then description matches', () => {
    expect(names('/co')).toEqual(['compact', 'cost', 'context', 'pr-comments']);
    expect(names('/pull')).toEqual(['review', 'pr-comments']);
    expect(names('/comments')).toEqual(['pr-comments']);
    expect(names('/re')).toEqual(['review', 'context', 'pr-comments']);
  });

  it('ignores case', () => {
    expect(names('/COST')).toEqual(['cost']);
    expect(names('/GITHUB')).toEqual(['pr-comments']);
  });

  it('only opens at the start, before any argument', () => {
    expect(names('')).toBeUndefined();
    expect(names('hi /cost')).toBeUndefined();
    expect(names(' /cost')).toBeUndefined();
    expect(names('/cost ')).toBeUndefined();
    expect(names('/review 12')).toBeUndefined();
    expect(names('/cost\nmore')).toBeUndefined();
  });

  it('is empty when nothing matches', () => {
    expect(names('/zzz')).toEqual([]);
  });
});

describe('complete', () => {
  it('leaves the command and a space for its arguments', () => {
    expect(complete(cmd('review'))).toBe('/review ');
  });
});

describe('slashKey', () => {
  it('moves the selection with the arrow keys and wraps', () => {
    expect(slashKey('ArrowDown', 0, 3)).toEqual({ kind: 'move', index: 1 });
    expect(slashKey('ArrowDown', 2, 3)).toEqual({ kind: 'move', index: 0 });
    expect(slashKey('ArrowUp', 0, 3)).toEqual({ kind: 'move', index: 2 });
  });

  it('picks with Enter or Tab and closes with Escape', () => {
    expect(slashKey('Enter', 1, 3)).toEqual({ kind: 'pick' });
    expect(slashKey('Tab', 1, 3)).toEqual({ kind: 'pick' });
    expect(slashKey('Escape', 1, 3)).toEqual({ kind: 'close' });
  });

  it('leaves other keys and an empty list to the input', () => {
    expect(slashKey('a', 0, 3)).toBeNull();
    expect(slashKey('Enter', 0, 0)).toBeNull();
    expect(slashKey('ArrowDown', 0, 0)).toBeNull();
    expect(slashKey('Escape', 0, 0)).toEqual({ kind: 'close' });
  });
});

describe('shouldFetchCommands', () => {
  const base = { ready: true, key: 'k', typing: false };
  it.each([
    ['prefetches as soon as the agent and folder are known', base, true],
    ['waits while no folder is picked', { ...base, ready: false }, false],
    ['keeps what it has', { ...base, have: 'k' }, false],
    ['does not start a second lookup', { ...base, loading: 'k' }, false],
    [
      'looks up again after the folder changed',
      { ...base, have: 'old', loading: 'old' },
      true,
    ],
    ['after a failure waits for the next "/"', { ...base, failed: 'k' }, false],
    [
      'after a failure retries on "/"',
      { ...base, failed: 'k', typing: true },
      true,
    ],
  ])('%s', (_name, s, want) => expect(shouldFetchCommands(s)).toBe(want));
});
