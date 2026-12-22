export type LoadResult = { ok: boolean; error?: string };
export type Load = (device: string, id: string) => Promise<LoadResult>;
export type HistoryStatus = { loading: boolean; error: string };
type Target = { key: string; device: string; id: string };
// stale: the device has answered again since this load began, so its failure says nothing.
type Run = Target & { stale?: boolean };

// HistoryLoader loads an opened task's history at most once at a time, and keeps why it failed until the user retries or
// the device answers again, so a broken device is not asked again on every render (decision 0095).
export class HistoryLoader {
  private busy = new Map<string, Run>();
  private failed = new Map<string, Target & { error: string }>();

  constructor(
    private readonly load: Load,
    // Called with the key of the task whose status is another one now.
    private readonly changed: (key: string) => void,
  ) {}

  status(key: string): HistoryStatus {
    return {
      loading: this.busy.has(key),
      error: this.failed.get(key)?.error ?? '',
    };
  }

  // ensure starts loading a task whose history is not loaded, unless it is loading or failed.
  ensure(t: Target, loaded: boolean) {
    if (loaded || this.busy.has(t.key) || this.failed.has(t.key)) return;
    const run: Run = { ...t };
    this.busy.set(t.key, run);
    this.changed(t.key);
    void this.load(t.device, t.id).then((r) => {
      this.busy.delete(t.key);
      if (!r.ok && run.stale) return this.ensure(t, false);
      if (!r.ok)
        this.failed.set(t.key, { ...t, error: r.error || '没能加载任务记录' });
      this.changed(t.key);
    });
  }

  retry(t: Target) {
    this.failed.delete(t.key);
    this.ensure(t, false);
  }

  // reconnected is for a device that answers again: what failed on it before is asked for once more.
  reconnected(device: string) {
    for (const run of this.busy.values())
      if (run.device === device) run.stale = true;
    for (const t of this.failed.values())
      if (t.device === device) this.retry(t);
  }
}
