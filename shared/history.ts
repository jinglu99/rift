export type LoadResult = { ok: boolean; error?: string };
export type Load = (device: string, id: string) => Promise<LoadResult>;
export type LoadEarlier = (
  device: string,
  id: string,
  before: number,
) => Promise<LoadResult>;
export type HistoryStatus = { loading: boolean; error: string };
type Target = { key: string; device: string; id: string };
// stale: the device has answered again since this load began, so its failure says nothing.
type Run = Target & { stale?: boolean };
type EarlierRun = Run & { before: number };
type EarlierFailed = Target & { before: number; error: string };

const noEarlier: LoadEarlier = async () => ({
  ok: false,
  error: '这台设备上的 Rift 版本太旧，没法加载更早的消息',
});

// HistoryLoader loads an opened task's latest page at most once at a time, loads older pages on
// demand, and keeps why a load failed until the user retries or the device answers again.
export class HistoryLoader {
  private busy = new Map<string, Run>();
  private failed = new Map<string, Target & { error: string }>();
  private earlierBusy = new Map<string, EarlierRun>();
  private earlierFailed = new Map<string, EarlierFailed>();

  constructor(
    private readonly load: Load,
    // Called with the key of the task whose status is another one now.
    private readonly changed: (key: string) => void,
    private readonly loadEarlier: LoadEarlier = noEarlier,
  ) {}

  status(key: string): HistoryStatus {
    return {
      loading: this.busy.has(key),
      error: this.failed.get(key)?.error ?? '',
    };
  }

  earlierStatus(key: string): HistoryStatus {
    return {
      loading: this.earlierBusy.has(key),
      error: this.earlierFailed.get(key)?.error ?? '',
    };
  }

  // ensure starts loading a task whose latest page is not loaded, unless it is loading or failed.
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
      if (r.ok) this.earlierFailed.delete(t.key);
      this.changed(t.key);
    });
  }

  // ensureEarlier starts loading the page before before, unless the task is complete, loading, or failed.
  ensureEarlier(t: Target, before: number, complete: boolean) {
    if (
      complete ||
      this.earlierBusy.has(t.key) ||
      this.earlierFailed.has(t.key)
    )
      return;
    const run: EarlierRun = { ...t, before };
    this.earlierBusy.set(t.key, run);
    this.changed(t.key);
    void this.loadEarlier(t.device, t.id, before).then((r) => {
      this.earlierBusy.delete(t.key);
      if (!r.ok && run.stale) return this.ensureEarlier(t, before, false);
      if (!r.ok)
        this.earlierFailed.set(t.key, {
          ...t,
          before,
          error: r.error || '没能加载更早的记录',
        });
      this.changed(t.key);
    });
  }

  retry(t: Target) {
    this.failed.delete(t.key);
    this.ensure(t, false);
  }

  retryEarlier(t: Target) {
    const failed = this.earlierFailed.get(t.key);
    if (!failed) return;
    this.earlierFailed.delete(t.key);
    this.ensureEarlier(t, failed.before, false);
  }

  // reconnected is for a device that answers again: what failed on it before is asked for once more.
  reconnected(device: string) {
    for (const run of this.busy.values())
      if (run.device === device) run.stale = true;
    for (const run of this.earlierBusy.values())
      if (run.device === device) run.stale = true;
    for (const t of this.failed.values())
      if (t.device === device) this.retry(t);
    for (const t of this.earlierFailed.values())
      if (t.device === device) this.retryEarlier(t);
  }
}
