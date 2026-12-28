import { describe, expect, it } from 'vitest';
import { diffLines, diffSide, sideBySide } from '../../shared/diffblock';
import { loadDiffView, saveDiffView } from './diffview';

describe('a block of code that shows a change', () => {
  const change =
    '   "trigger": true,\n-  "write": true,\n+  "write": false,\n   "v2": true,\n';

  it('is known by its language or by how its lines begin', () => {
    const marks = (code: string, lang?: string) =>
      diffLines(code, lang)
        ?.map((l) => l.mark)
        .join('');
    expect(marks(change, 'diff')).toBe(' -+ ');
    expect(marks(change)).toBe(' -+ ');
    expect(marks(change, 'json')).toBe(' -+ ');
    expect(marks('@@ -1 +1 @@\n-a\n+b', 'diff')).toBe('@-+');
    expect(marks('--- a/x\n+++ b/x\n-a\n+b')).toBe('@@-+');
    // Only added, as told by the language.
    expect(marks('+a\nb', 'diff')).toBe('+ ');
  });

  it('is not taken for one when it only has a list or a sum in it', () => {
    expect(diffLines('- a\n- b', 'yaml')).toBeUndefined();
    expect(diffLines('x = 1\n- 2\n+ 3')).toBeUndefined();
    expect(diffLines('a\nb', 'diff')).toBeUndefined();
    expect(diffLines('')).toBeUndefined();
  });

  it('can be copied as it was before the change', () => {
    expect(diffSide(diffLines(change)!, 'before')).toBe(
      '"trigger": true,\n"write": true,\n"v2": true,',
    );
    expect(diffSide(diffLines('+a\n+b', 'diff')!, 'before')).toBe('');
  });

  it('can be copied as it is after the change', () => {
    expect(diffSide(diffLines(change)!, 'after')).toBe(
      '"trigger": true,\n"write": false,\n"v2": true,',
    );
    expect(
      diffSide(diffLines('@@ -1 @@\n if x:\n-  a\n+  b\n', 'diff')!, 'after'),
    ).toBe('if x:\n  b');
  });
});

describe('a change laid out side by side', () => {
  const rows = (code: string) =>
    sideBySide(diffLines(code, 'diff')!).map((r) => [
      r.left?.text,
      r.right?.text,
    ]);

  it('has what went next to what came in its place', () => {
    expect(rows(' a\n-b\n+c\n d')).toEqual([
      ['a', 'a'],
      ['b', 'c'],
      ['d', 'd'],
    ]);
  });

  it('leaves the other side empty where one has more lines', () => {
    expect(rows('-a\n-b\n+c\n x\n+d\n+e')).toEqual([
      ['a', 'c'],
      ['b', undefined],
      ['x', 'x'],
      [undefined, 'd'],
      [undefined, 'e'],
    ]);
  });

  it('keeps notes between the parts they stand between', () => {
    expect(rows('-a\n@@ -9 +9 @@\n+b')).toEqual([
      ['a', undefined],
      ['@@ -9 +9 @@', '@@ -9 +9 @@'],
      [undefined, 'b'],
    ]);
  });
});

describe('how changes are shown', () => {
  it('is remembered, and is one column until chosen or when storage fails', () => {
    const kept = new Map<string, string>();
    const s = {
      getItem: (k: string) => kept.get(k) ?? null,
      setItem: (k: string, v: string) => void kept.set(k, v),
    };
    expect(loadDiffView(s)).toBe('one');
    saveDiffView(s, 'two');
    expect(loadDiffView(s)).toBe('two');
    const broken = {
      getItem: () => {
        throw new Error('no');
      },
      setItem: () => {
        throw new Error('full');
      },
    };
    expect(loadDiffView(broken)).toBe('one');
    expect(() => saveDiffView(broken, 'two')).not.toThrow();
  });
});
