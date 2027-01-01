import { useCallback, useEffect, useRef, useState } from 'react';
import { type SidePage, turnTo } from '../../shared/sidepages';
import type { DeviceTask } from '../../shared/state';
import type { HereWork } from '../../shared/workview';
import type { SideBoss } from './Bosses';
import { loadPage, savePage } from './listview';

// useSidePage is the page of the task list that shows. Opening a task from anywhere but the list itself turns to the page
// it is on, so that it is found there (decision 0293).
export function useSidePage(p: {
  // The key of the task on screen, null for none; and the task, once its device has told of it.
  key: string | null;
  open: DeviceTask | undefined;
  bosses: SideBoss[];
  // Every device that is there has told of its tasks.
  told: boolean;
  // Read is whether those that keep works have told of them.
  works: { list: HereWork[]; read: boolean };
}) {
  const [page, setPage] = useState(() => loadPage(window.localStorage));
  const set = useCallback(
    (to: SidePage) => setPage(savePage(window.localStorage, to)),
    [],
  );
  // The one the page is still to be turned to. Once the user turns it themselves it stays as they have it.
  const due = useRef<string | null>(null);
  const turn = useCallback(
    (to: SidePage) => {
      due.current = null;
      set(to);
    },
    [set],
  );
  // How often one was opened: the same one again counts as well, as the user may have turned the page since.
  const [came, setCame] = useState(0);
  // The one last opened in the list itself, which stays as it is.
  const own = useRef<string | null>(null);
  const opened = useCallback((inList?: string) => {
    own.current = inList ?? null;
    setCame((n) => n + 1);
  }, []);
  const { key, open, bosses, told } = p;
  const { list, read } = p.works;
  useEffect(() => {
    due.current = own.current === key ? null : key;
    own.current = null;
  }, [key, came]);
  useEffect(() => {
    if (!open || due.current !== open.key) return;
    const to = turnTo(open, bosses, told, { list, read });
    if (!to) return;
    due.current = null;
    set(to);
  }, [key, came, open, bosses, told, list, read, set]);
  return { page, turn, opened, came };
}
