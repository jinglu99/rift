import type { DeviceTask } from './state';

// How many requests one device gets at the same time: enough to be quick, few enough not to keep it from its own work.
export const perDevice = 4;

export type BulkResult<T extends DeviceTask> = {
  done: T[];
  failed: { task: T; error: string }[];
};

// forEachTask does one thing to many tasks, device by device side by side, and goes on when one fails. run resolves
// with what went wrong, or ''.
export async function forEachTask<T extends DeviceTask>(
  tasks: T[],
  run: (t: T) => Promise<string>,
  onProgress: (finished: number) => void = () => {},
): Promise<BulkResult<T>> {
  const out: BulkResult<T> = { done: [], failed: [] };
  const queues = new Map<string, T[]>();
  for (const t of tasks)
    queues.set(t.device, [...(queues.get(t.device) ?? []), t]);
  let finished = 0;
  const work = async (queue: T[]) => {
    for (let t = queue.shift(); t; t = queue.shift()) {
      const error = await run(t).catch((e: unknown) => String(e));
      if (error) out.failed.push({ task: t, error });
      else out.done.push(t);
      onProgress(++finished);
    }
  };
  await Promise.all(
    [...queues.values()].flatMap((q) =>
      Array.from({ length: perDevice }, () => work(q)),
    ),
  );
  return out;
}
