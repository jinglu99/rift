import { forEachTask } from './bulk';
import { deleteReply, leftBehind } from './deletion';
import type { DeleteOptions } from './routes';
import { placeKey } from './sameproject';
import type { DeviceTask } from './state';
import { type BulkPlan, bulkResult, type BulkVerb } from './sessiontable';
import type { DeleteTaskResponse } from './types';

type Reply<T> =
  | { ok: true; status: number; data: T }
  | { ok: false; status: number; error: string; data?: unknown };
export type BulkCalls = {
  setArchived(
    device: string,
    id: string,
    archived: boolean,
    deleteWorktree?: boolean,
  ): Promise<Reply<unknown>>;
  deleteTask(
    device: string,
    id: string,
    opt: DeleteOptions,
  ): Promise<Reply<DeleteTaskResponse>>;
};

export type BulkOutcome = {
  verb: BulkVerb;
  text: string;
  // By task key: what was done, and why the rest was not.
  done: string[];
  failed: Record<string, string>;
  // The folders that are still there, with why.
  left: string[];
};

// runBulk does what was planned and says what came of it. worktree says whose worktree goes as well; one with changes
// always stays.
export async function runBulk(
  calls: BulkCalls,
  verb: BulkVerb,
  plan: BulkPlan,
  worktree: (t: DeviceTask) => boolean,
  onProgress: (finished: number) => void,
): Promise<BulkOutcome> {
  // By folder. Tasks that share one are deleted one after the other: each says that the next still uses it, until the
  // last takes it along.
  const left = new Map<string, string>();
  const gone = new Set<string>();
  const one = async (t: DeviceTask) => {
    if (verb !== 'delete') {
      const r = await calls.setArchived(t.device, t.id, verb === 'archive');
      return r.ok ? '' : r.error;
    }
    const r = await calls.deleteTask(t.device, t.id, {
      worktree: worktree(t),
      keepDirty: true,
    });
    const got = deleteReply(r);
    if (got.background) return '后台还有命令在运行';
    if (r.ok) {
      const folder = placeKey(t.device, t.workdir);
      const { chat_folder, worktree } = r.data;
      if ([chat_folder?.state, worktree?.state].includes('deleted'))
        gone.add(folder);
      const stays = leftBehind(t, r.data);
      if (stays) left.set(folder, stays);
    }
    return got.error ?? '';
  };
  const { done, failed } = await forEachTask(plan.take, one, onProgress);
  return {
    verb,
    text: bulkResult(
      verb,
      done.length,
      failed.map((f) => f.error),
      // Before a deletion these were named in the question.
      verb === 'delete' ? [] : plan.skipped,
    ),
    done: done.map((t) => t.key),
    failed: Object.fromEntries(failed.map((f) => [f.task.key, f.error])),
    left: [...left].filter(([f]) => !gone.has(f)).map(([, l]) => l),
  };
}
