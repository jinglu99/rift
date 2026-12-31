import { useCallback, useEffect, useRef, useState } from 'react';
import type { OwnDevice } from '../../shared/bosspage';
import { batchOf, type JobAt, jobGoing, jobKeys } from '../../shared/cleanjob';
import type { CleanJob } from '../../shared/types';

// How soon the devices are asked again, while one of them cleans and while none does.
const GOING_MS = 1000;
const IDLE_MS = 20_000;

// cleansLater is whether a device cleans in the background. One from before would take the question for another one.
export const cleansLater = (o: OwnDevice): boolean => !!o.d.info.hears_cleaned;

// useCleanJobs is what the user had cleaned last of a boss's tasks, on all of their devices, and how far that is. A device
// from before knows of no such thing and is left out.
export function useCleanJobs(id: string, all: OwnDevice[]) {
  const ask = all.filter(cleansLater);
  const [jobs, setJobs] = useState<Record<string, JobAt>>({});
  // By device, how often something was put here: an answer that was on its way then is older.
  const puts = useRef<Record<string, number>>({});
  const asking = useRef(new Set<string>());
  const devices = useRef(ask);
  devices.current = ask;
  const names = JSON.stringify(ask.map((o) => o.at));
  const put = useCallback((own: OwnDevice, job: CleanJob | undefined) => {
    puts.current[own.at] = (puts.current[own.at] ?? 0) + 1;
    setJobs((was) => {
      if (JSON.stringify(was[own.at]?.job) === JSON.stringify(job)) return was;
      const { [own.at]: _, ...rest } = was;
      return job ? { ...rest, [own.at]: { own, job } } : rest;
    });
  }, []);
  // Each device by itself: one that does not answer keeps none of the others from being shown.
  const read = useCallback(async () => {
    await Promise.all(
      devices.current.map(async (own) => {
        const key = `${id}/${own.at}`;
        if (!id || asking.current.has(key)) return;
        asking.current.add(key);
        const n = puts.current[own.at];
        const r = await window.rift.cleanJob(own.at, id);
        asking.current.delete(key);
        // One that does not answer for a moment is still at it.
        if (r.ok && n === puts.current[own.at] && of.current === id)
          put(own, r.data.job);
      }),
    );
  }, [id, put]);
  const of = useRef(id);
  of.current = id;
  const batch = batchOf(Object.values(jobs));
  const going = jobGoing(batch);
  // Those of another boss, or of a device that is away, are not shown here.
  useEffect(() => {
    const here = JSON.parse(names) as string[];
    setJobs((was) =>
      Object.fromEntries(Object.entries(was).filter(([k]) => here.includes(k))),
    );
  }, [names]);
  useEffect(() => () => setJobs({}), [id]);
  useEffect(() => {
    if (names === '[]' || !id) return;
    void read();
    const t = setInterval(() => void read(), going ? GOING_MS : IDLE_MS);
    return () => clearInterval(t);
  }, [id, names, going, read]);
  return { batch, going, put, read };
}

const SEEN = 'rift.clean.told';
const KEPT = 50;

type Store = Pick<Storage, 'getItem' | 'setItem'>;

function told(store: Store): string[] {
  try {
    const got: unknown = JSON.parse(store.getItem(SEEN) ?? '[]');
    return Array.isArray(got) ? got.map(String) : [];
  } catch {
    return [];
  }
}

// wasTold is whether the user has seen what came of all of these jobs.
export const wasTold = (store: Store, batch: JobAt[]): boolean => {
  const seen = told(store);
  return jobKeys(batch).every((k) => seen.includes(k));
};

export function setTold(store: Store, batch: JobAt[]) {
  try {
    const all = [...new Set([...told(store), ...jobKeys(batch)])];
    store.setItem(SEEN, JSON.stringify(all.slice(-KEPT)));
  } catch {
    // Full or forbidden: they are told once more.
  }
}
