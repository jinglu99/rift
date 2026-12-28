import { describe, expect, it } from 'vitest';
import { diffAfter, diffLines } from '../../shared/diffblock';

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

  it('can be copied as it is after the change', () => {
    expect(diffAfter(diffLines(change)!)).toBe(
      '"trigger": true,\n"write": false,\n"v2": true,',
    );
    expect(
      diffAfter(diffLines('@@ -1 @@\n if x:\n-  a\n+  b\n', 'diff')!),
    ).toBe('if x:\n  b');
  });
});
