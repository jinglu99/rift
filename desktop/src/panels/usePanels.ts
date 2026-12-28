import { useCallback, useMemo, useState } from 'react';
import {
  bossOpen,
  loadChoice,
  loadPanels,
  type Panels,
  panelsKey,
  type Room,
  saveChoice,
  savePanels,
  withBoss,
} from './state';

const read = (key: string, boss: boolean): Panels => {
  const p = loadPanels(window.localStorage, key);
  return boss ? withBoss(p) : p;
};

// usePanels is the task's open panels, read again when the task changes and saved on every change.
// While away is set another window has them; they are read again when it gives them back.
export function usePanels(
  device: string,
  id: string,
  away = false,
  boss = false,
): [Panels, (f: (p: Panels) => Panels) => void] {
  const key = panelsKey(device, id);
  const [state, setState] = useState(() => ({
    key,
    away,
    boss,
    panels: read(key, boss),
  }));
  const current =
    state.key === key && state.away === away && state.boss === boss
      ? state
      : { key, away, boss, panels: read(key, boss) };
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

// useOpenBeside is whether the panels beside a boss show, for its conversation and the talks with it alike; '' as of is
// no boss. show holds for now, and choose from now on (decision 0228).
export function useOpenBeside(
  of: string,
  // The conversation on screen: what lies over one is not over the next.
  on: string,
  room: Room,
): { open: boolean; show: (open: boolean) => void; choose: () => void } {
  const at = `${of} ${room} ${room === 'none' ? on : ''}`;
  const [now, setNow] = useState({ at: '', open: false });
  const saved = useMemo(
    () => bossOpen(of ? loadChoice(window.localStorage, of) : {}, room),
    // oxlint-disable-next-line react-hooks/exhaustive-deps -- read again wherever it may have changed since
    [at],
  );
  const open = now.at === at ? now.open : saved;
  const show = useCallback((open: boolean) => setNow({ at, open }), [at]);
  const choose = useCallback(() => {
    show(!open);
    saveChoice(window.localStorage, of, room, !open);
  }, [show, of, room, open]);
  return { open, show, choose };
}
