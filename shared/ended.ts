import { placeOf, type Thing } from './board';
import type { Todo } from './types';

// What the user ended without waiting for the check since the app began (decision 0273), by key: how it was, and when it
// ended. Until they leave the page it keeps its place there, and it can be taken back.
export type Ended = Record<string, { was: Thing; at: string }>;

// withEnded notes what became of a change when it ended something that had yet to be checked.
export const withEnded = (e: Ended, was: Thing, now: Todo): Ended =>
  now.state === 'done' && now.done_at && placeOf(was) === 'finished'
    ? { ...e, [was.key]: { was, at: now.done_at } }
    : e;

// isEnded is whether it is still over by that, and not by something later.
export const isEnded = (e: Ended, t: Thing): boolean =>
  t.state === 'done' && !!t.done_at && e[t.key]?.at === t.done_at;

// endedSince leaves out what had ended before.
export const endedSince = (e: Ended, before: Ended): Ended =>
  Object.fromEntries(Object.entries(e).filter(([k, v]) => before[k] !== v));

// inPlace is a list with what was ended on this page where it was, also once that was taken back.
export const inPlace = (list: Thing[], here: Ended): Thing[] =>
  list.map((t) => {
    const was = here[t.key]?.was;
    if (!was) return t;
    if (isEnded(here, t))
      return {
        ...was,
        version: t.version,
        ended: true,
        ...(t.off ? { off: t.off } : {}),
      };
    return placeOf(t) === 'finished' ? { ...t, updated_at: was.updated_at } : t;
  });
