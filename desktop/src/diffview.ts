import { createContext } from 'react';
import { asDiffView, type DiffView } from '../../shared/diffblock';

// How changes are shown on this computer, kept in localStorage; all of them follow one choice.
const KEY = 'rift.diff_view';

export const DiffViews = createContext<{
  view: DiffView;
  setView: (v: DiffView) => void;
}>({ view: 'one', setView: () => {} });

export function loadDiffView(s: Pick<Storage, 'getItem'>): DiffView {
  try {
    return asDiffView(s.getItem(KEY));
  } catch {
    return 'one';
  }
}

export function saveDiffView(s: Pick<Storage, 'setItem'>, v: DiffView): void {
  try {
    s.setItem(KEY, v);
  } catch {
    // The choice still holds for this session when storage is full or unavailable.
  }
}
