import { useCallback, useEffect, useRef, useState } from 'react';
import { pageOf, type SidePage } from '../../shared/sidepages';
import type { DeviceTask } from '../../shared/state';
import type { SideBoss } from './Bosses';
import { loadPage, savePage } from './listview';

// useSidePage is the page of the task list that shows. Opening a task from anywhere but the list itself turns to the page
// it is on, so that it is found there (decision 0293).
export function useSidePage(p: {
  // The task on screen, if any.
  open: DeviceTask | undefined;
  bosses: SideBoss[];
}) {
  const [page, setPage] = useState(() => loadPage(window.localStorage));
  const turn = useCallback(
    (to: SidePage) => setPage(savePage(window.localStorage, to)),
    [],
  );
  // How often one was opened: the same one again counts as well, as the user may have turned the page since.
  const [came, setCame] = useState(0);
  // The one last opened in the list itself, which stays as it is.
  const own = useRef<string | null>(null);
  const opened = useCallback((inList?: string) => {
    own.current = inList ?? null;
    setCame((n) => n + 1);
  }, []);
  const latest = useRef(p);
  latest.current = p;
  const key = p.open?.key;
  useEffect(() => {
    const { open, bosses } = latest.current;
    if (!open) return;
    const inList = own.current === open.key;
    own.current = null;
    if (!inList) turn(pageOf(open, bosses));
  }, [key, came, turn]);
  return { page, turn, opened, came };
}
