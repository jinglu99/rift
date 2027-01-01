import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import type { WorkStand } from '../../shared/types';
import { standOf, type WorkPart } from '../../shared/works';

const cases = JSON.parse(
  readFileSync(
    new URL('../../shared/examples/works/stands.json', import.meta.url),
    'utf8',
  ),
) as { name: string; ended: boolean; parts: WorkPart[]; stand: WorkStand }[];

describe('where a work stands, as riftd has it', () => {
  it.each(cases)('$name', ({ ended, parts, stand }) => {
    expect(standOf(ended, parts)).toEqual(stand);
  });
});
