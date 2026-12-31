import type { Boss } from './bosses';
import { bossFold } from './bosswork';

// A part of the list that folds, by the keys a client keeps that under: the first is written, the others were written by
// versions from before.
export type Fold = readonly [string, ...string[]];

// bossFolds: the sidebar kept it by the conversation of the boss before (decision 0237).
export const bossFolds = (b: Boss): Fold => [bossFold(b), `boss:${b.key}`];

// What starts out folded is kept by a key of this kind while it is open, everything else by its key while it is folded.
const OPEN = 'open:';
const keptOpen = (f: Fold) => f[0].startsWith(OPEN);

// givenFold is the line of a group for what bosses gave away, which is folded until the user opens it.
export const givenFold = (group: string): Fold => [`${OPEN}given:${group}`];

export const isFolded = (folded: ReadonlySet<string>, f: Fold): boolean =>
  f.some((k) => folded.has(k)) !== keptOpen(f);

// withFolds is folded with all of folds shut or open.
export function withFolds(
  folded: ReadonlySet<string>,
  folds: Fold[],
  shut: boolean,
): Set<string> {
  const next = new Set(folded);
  for (const f of folds) {
    for (const k of f) next.delete(k);
    if (shut !== keptOpen(f)) next.add(f[0]);
  }
  return next;
}

// openedBoss is what the phone keeps instead: there the work of a boss is folded until the user opens it.
export const openedBoss = (b: Boss): string => `${OPEN}${bossFold(b)}`;

// foldAllText names the one button for all of them: as long as any is open it shuts them.
export const foldAllText = (anyOpen: boolean): string =>
  anyOpen ? '全部收起' : '全部展开';
