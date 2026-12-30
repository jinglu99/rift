// The share of the page beside a boss that its work takes, once the user moved the line; kept in localStorage, one for
// all bosses (decision 0269).
export const SPLIT_KEY = 'rift.boss.split';

// null is as it divides itself.
export function loadSplit(s: Pick<Storage, 'getItem'>): number | null {
  try {
    const v = Number(s.getItem(SPLIT_KEY) ?? '');
    return v > 0 && v < 1 ? v : null;
  } catch {
    return null;
  }
}

export function saveSplit(
  s: Pick<Storage, 'setItem' | 'removeItem'>,
  at: number | null,
): void {
  try {
    if (at === null) s.removeItem(SPLIT_KEY);
    else s.setItem(SPLIT_KEY, at.toFixed(4));
  } catch {
    // It still moves for now when storage is full or unavailable.
  }
}
