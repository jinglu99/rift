export type LoadResult = { ok: boolean; error?: string };
export type Load = (device: string, id: string) => Promise<LoadResult>;
export type HistoryStatus = { loading: boolean; error: string };
type Target = { key: string; device: string; id: string };

// HistoryLoader loads an opened task's history at most once at a time, and keeps why it failed
// until the user retries, so a broken device is not asked again on every render (decision 0095).
export class HistoryLoader {
  private busy = new Set<string>();
  private errors = new Map<string, string>();

  constructor(
    private readonly load: Load,
    // Called with the key of the task whose status is another one now.
    private readonly changed: (key: string) => void,
  ) {}

  status(key: string): HistoryStatus {
    return { loading: this.busy.has(key), error: this.errors.get(key) ?? '' };
  }

  // ensure starts loading a task whose history is not loaded, unless it is loading or failed.
  ensure(t: Target, loaded: boolean) {
    if (loaded || this.busy.has(t.key) || this.errors.has(t.key)) return;
    this.busy.add(t.key);
    this.changed(t.key);
    void this.load(t.device, t.id).then((r) => {
      this.busy.delete(t.key);
      if (!r.ok) this.errors.set(t.key, r.error || '没能加载任务记录');
      this.changed(t.key);
    });
  }

  retry(t: Target) {
    this.errors.delete(t.key);
    this.ensure(t, false);
  }
}
