import {
  createContext,
  useCallback,
  useContext,
  useState,
  useSyncExternalStore,
} from 'react';

// Drafts is what the user began on a page and has not sent, by where they did, for as long as the app runs.
export class Drafts {
  private readonly all = new Map<string, unknown>();
  private readonly told = new Set<() => void>();

  readonly get = (key: string): unknown => this.all.get(key);

  readonly set = (key: string, to: unknown): void => {
    if (Object.is(this.all.get(key), to)) return;
    if (to === undefined) this.all.delete(key);
    else this.all.set(key, to);
    for (const tell of this.told) tell();
  };

  readonly subscribe = (tell: () => void): (() => void) => {
    this.told.add(tell);
    return () => void this.told.delete(tell);
  };
}

export const DraftsHere = createContext(new Drafts());

export type SetDraft<T> = (to: T | ((was: T) => T)) => void;

// useDraft is a useState that is still there when the page comes back. What it returned for a key goes on changing that
// one, also after the page moved on to another: an answer can come that late.
export function useDraft<T>(key: string, empty: T): [T, SetDraft<T>] {
  const drafts = useContext(DraftsHere);
  const [none] = useState(empty);
  const now = useCallback(
    () => (drafts.get(key) as T | undefined) ?? none,
    [drafts, key, none],
  );
  const value = useSyncExternalStore(drafts.subscribe, now, now);
  const set = useCallback<SetDraft<T>>(
    (to) =>
      drafts.set(
        key,
        typeof to === 'function' ? (to as (was: T) => T)(now()) : to,
      ),
    [drafts, key, now],
  );
  return [value, set];
}
