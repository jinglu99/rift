import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { newId } from './uuid';

const v4 =
  /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;

describe('newId', () => {
  it('works where the page has no crypto.randomUUID (plain http)', () => {
    const insecure = {
      getRandomValues: (a: Uint8Array<ArrayBuffer>) =>
        crypto.getRandomValues(a),
    };
    const a = newId(insecure);
    const b = newId(insecure);
    expect(a).toMatch(v4);
    expect(b).toMatch(v4);
    expect(a).not.toBe(b);
  });

  it('uses crypto.randomUUID when the page has it', () => {
    expect(
      newId({ getRandomValues: (a) => a, randomUUID: () => 'from-browser' }),
    ).toBe('from-browser');
  });

  it('is what the app uses instead of crypto.randomUUID', () => {
    const files = (dir: string): string[] =>
      readdirSync(dir).flatMap((n) => {
        const p = join(dir, n);
        if (statSync(p).isDirectory()) return files(p);
        return /\.tsx?$/.test(n) && !/\.test\.tsx?$/.test(n) ? [p] : [];
      });
    const offenders = files(__dirname).filter(
      (f) =>
        !f.endsWith('uuid.ts') &&
        readFileSync(f, 'utf8').includes('crypto.randomUUID'),
    );
    expect(offenders).toEqual([]);
  });
});
