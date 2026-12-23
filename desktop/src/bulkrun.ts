import { useState } from 'react';
import { type BulkOutcome, runBulk } from '../../shared/bulkrun';
import type { BulkPlan, BulkVerb } from '../../shared/sessiontable';
import type { DeviceTask } from '../../shared/state';

export type Bulk = {
  running: { verb: BulkVerb; finished: number; total: number } | null;
  // What came of the last run, until the next one or until it is put away.
  last: BulkOutcome | null;
  start: (
    verb: BulkVerb,
    plan: BulkPlan,
    worktree?: (t: DeviceTask) => boolean,
  ) => Promise<BulkOutcome>;
  putAway: () => void;
};

// useBulk keeps a run going, and what came of it, when the page that started it is left.
export function useBulk(
  onOver: (verb: BulkVerb, o: BulkOutcome) => void,
): Bulk {
  const [running, setRunning] = useState<Bulk['running']>(null);
  const [last, setLast] = useState<BulkOutcome | null>(null);
  return {
    running,
    last,
    putAway: () => setLast(null),
    start: async (verb, plan, worktree = () => false) => {
      const total = plan.take.length;
      setLast(null);
      setRunning({ verb, finished: 0, total });
      const o = await runBulk(window.rift, verb, plan, worktree, (finished) =>
        setRunning({ verb, finished, total }),
      );
      setRunning(null);
      setLast(o);
      onOver(verb, o);
      return o;
    },
  };
}
