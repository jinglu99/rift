import { asDiffView, type DiffView } from '@shared/diffblock';
import { createContext, type ReactNode, useContext, useMemo } from 'react';

import { useStored } from './stored';

type Chosen = { view: DiffView; setView(v: DiffView): void };

const DiffViewContext = createContext<Chosen>({
  view: 'one',
  setView: () => {},
});

export const useDiffView = () => useContext(DiffViewContext);

// DiffViewProvider keeps how changes are shown on this phone; all of them follow one choice.
export function DiffViewProvider(props: { children: ReactNode }) {
  const [view, change] = useStored('rift.diff_view', asDiffView);
  const value = useMemo(
    () => ({ view, setView: (v: DiffView) => change(() => v) }),
    [view, change],
  );
  return (
    <DiffViewContext.Provider value={value}>
      {props.children}
    </DiffViewContext.Provider>
  );
}
