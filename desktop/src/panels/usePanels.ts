import { useCallback, useState } from 'react';
import { loadPanels, type Panels, panelsKey, savePanels } from './state';

// usePanels is the task's open panels, read again when the task changes and saved on every change.
// While away is set another window has them; they are read again when it gives them back.
export function usePanels(
  device: string,
  id: string,
  away = false,
): [Panels, (f: (p: Panels) => Panels) => void] {
  const key = panelsKey(device, id);
  const [state, setState] = useState(() => ({
    key,
    away,
    panels: loadPanels(window.localStorage, key),
  }));
  const current =
    state.key === key && state.away === away
      ? state
      : { key, away, panels: loadPanels(window.localStorage, key) };
  if (current !== state) setState(current);
  const update = useCallback(
    (f: (p: Panels) => Panels) =>
      setState((s) => {
        const panels = f(s.panels);
        savePanels(window.localStorage, s.key, panels);
        return { ...s, panels };
      }),
    [],
  );
  return [current.panels, update];
}
