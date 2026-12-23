import { useCallback, useState } from 'react';
import { loadPanels, type Panels, panelsKey, savePanels } from './state';

// usePanels is the task's open panels, read again when the task changes and saved on every change.
export function usePanels(
  device: string,
  id: string,
): [Panels, (f: (p: Panels) => Panels) => void] {
  const key = panelsKey(device, id);
  const [state, setState] = useState(() => ({
    key,
    panels: loadPanels(window.localStorage, key),
  }));
  const current =
    state.key === key
      ? state
      : { key, panels: loadPanels(window.localStorage, key) };
  if (current !== state) setState(current);
  const update = useCallback(
    (f: (p: Panels) => Panels) =>
      setState((s) => {
        const panels = f(s.panels);
        savePanels(window.localStorage, s.key, panels);
        return { key: s.key, panels };
      }),
    [],
  );
  return [current.panels, update];
}
