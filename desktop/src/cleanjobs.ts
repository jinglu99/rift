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
  // What was put here may be newer than an answer that is on its way.
  const puts = useRef(0);
  const devices = useRef(ask);
  devices.current = ask;
  const names = JSON.stringify(ask.map((o) => o.at));
  const put = useCallback((own: OwnDevice, job: CleanJob) => {
    puts.current++;
    setJobs((j) => ({ ...j, [own.at]: { own, job } }));
  }, []);
  const read = useCallback(async () => {
    const n = puts.current;
    const got = await Promise.all(
      devices.current.map(async (own) => ({
        own,
        r: id ? await window.rift.cleanJob(own.at, id) : undefined,
      })),
    );
    if (n !== puts.current) return;
    setJobs((was) => {
      const next: Record<string, JobAt> = {};
      for (const { own, r } of got) {
        // One that does not answer for a moment is still at it.
        if (r?.ok && r.data.job) next[own.at] = { own, job: r.data.job };
        else if (r && !r.ok && was[own.at]) next[own.at] = was[own.at]!;
      }
      return JSON.stringify(next) === JSON.stringify(was) ? was : next;
    });
  }, [id]);
  const batch = batchOf(Object.values(jobs));
  const going = jobGoing(batch);
  useEffect(() => {
    if (names === '[]' || !id) {
      setJobs({});
      return;
    }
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
