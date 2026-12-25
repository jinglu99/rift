import {
  type RefObject,
  useEffect,
  useLayoutEffect,
  useReducer,
  useRef,
  useState,
} from 'react';
import { HistoryLoader, type HistoryStatus } from '../../shared/history';
import type { DeviceTask } from '../../shared/state';
import type { Event } from '../../shared/types';

export type TaskHistory = HistoryStatus & {
  // The latest page is in memory. A new task holds live events before that, while nothing is loading yet.
  ready: boolean;
  earlier: HistoryStatus;
  retry: () => void;
  retryEarlier: () => void;
  ensureEarlier: (before: number, complete: boolean) => void;
};

// useHistories loads the history of the tasks given that are not in memory yet (decision 0095), and tells how that goes.
export function useHistories(
  tasks: DeviceTask[],
  loaded: (key: string) => boolean,
): (key: string | undefined) => TaskHistory {
  const [, changed] = useReducer((n: number) => n + 1, 0);
  const [loader] = useState(
    () =>
      new HistoryLoader(
        (d, id) => window.rift.loadHistory(d, id),
        changed,
        (d, id, before) => window.rift.loadEarlier(d, id, before),
      ),
  );
  const now = useRef({ tasks, loaded });
  now.current = { tasks, loaded };
  // Not with every render: a load can be over a moment before its history counts as loaded, and would start again.
  const wanted = JSON.stringify(tasks.map((t) => [t.key, loaded(t.key)]));
  useEffect(() => {
    for (const { key, device, id } of now.current.tasks)
      loader.ensure({ key, device, id }, now.current.loaded(key));
  }, [loader, wanted]);
  return (key) => {
    const t = tasks.find((x) => x.key === key);
    const target = t ? { key: t.key, device: t.device, id: t.id } : null;
    const status = key ? loader.status(key) : { loading: false, error: '' };
    return {
      ...status,
      ready: !!key && loaded(key) && !status.loading && !status.error,
      earlier: key ? loader.earlierStatus(key) : { loading: false, error: '' },
      retry: () => {
        if (target) loader.retry(target);
      },
      retryEarlier: () => {
        if (target) loader.retryEarlier(target);
      },
      ensureEarlier: (before, complete) => {
        if (target) loader.ensureEarlier(target, before, complete);
      },
    };
  };
}

// useHistory loads the shown task's latest page when it is not in memory yet, and older pages on demand.
export function useHistory(
  task: DeviceTask | undefined,
  loaded: boolean,
): TaskHistory {
  return useHistories(task ? [task] : [], () => loaded)(task?.key);
}

export type EarlierFeed = {
  complete: boolean;
  canLoad: boolean;
  loading: boolean;
  error: string;
  done: boolean;
  load: () => void;
  retry: () => void;
};

// useEarlierFeed loads older pages as the reader comes to the top, and keeps the same message under
// their eyes when a page is added above it.
export function useEarlierFeed(args: {
  history: TaskHistory;
  events: Event[];
  complete: boolean;
  feed: RefObject<HTMLElement | null>;
  reset: string;
}): EarlierFeed {
  const { history, events, complete, feed, reset } = args;
  const { ready } = history;
  const first = events[0]?.seq;
  const [hadMore, setHadMore] = useState(false);
  const prev = useRef<{
    reset: string;
    first?: number;
    height: number;
  }>({ reset, height: 0 });

  useEffect(() => {
    setHadMore(false);
  }, [reset]);

  useEffect(() => {
    if (ready && !complete && first !== undefined) setHadMore(true);
  }, [ready, complete, first]);

  useLayoutEffect(() => {
    const el = feed.current;
    const p = prev.current;
    if (
      el &&
      p.reset === reset &&
      p.first !== undefined &&
      first !== undefined &&
      first < p.first
    ) {
      el.scrollTop += el.scrollHeight - p.height;
    }
    prev.current = {
      reset,
      first,
      height: el?.scrollHeight ?? 0,
    };
  }, [reset, first, events.length, feed]);

  const load = () => {
    if (first !== undefined && !complete)
      history.ensureEarlier(first, complete);
  };

  useEffect(() => {
    const el = feed.current;
    if (!el || !ready || complete || first === undefined) return;
    const onScroll = () => {
      if (el.scrollTop <= 160) load();
    };
    el.addEventListener('scroll', onScroll, { passive: true });
    return () => el.removeEventListener('scroll', onScroll);
  });

  return {
    complete,
    canLoad: ready && first !== undefined && !complete,
    loading: history.earlier.loading,
    error: history.earlier.error,
    done: complete && hadMore,
    load,
    retry: history.retryEarlier,
  };
}
