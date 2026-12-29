import type { Block, DeviceTask } from './state';
import type { Seen } from './seen';
import type { Event } from './types';

const ms = (at?: string) => (at && Date.parse(at)) || 0;

// Opened this soon after it was made, a task is watched from its start and nothing in it is old.
const FRESH = 60_000;

// asOf is t as the user has it before them, with all it said so far: riftd sends the task itself only now and then
// while it runs, and what is new later counts from what was seen last.
export function asOf<T extends DeviceTask>(t: T, events: Event[] = []): T {
  const last = events[events.length - 1]?.ts;
  return last && ms(last) > ms(t.updated_at) ? { ...t, updated_at: last } : t;
}

// seenUntil is up to when the user knows what happened in t: what came after is new. Here that is how far they read;
// looked at on another client since, all of it counts, as only the time of that is known. Infinity is all there is: for
// what others start, as with isUnseen, and for a task older than the record that has nothing in it. undefined while the
// record is not read yet.
export function seenUntil(
  t: DeviceTask,
  me: string,
  seen?: Seen,
): number | undefined {
  if (!seen) return undefined;
  if (t.created_by && t.created_by !== me) return Infinity;
  const here = seen.at[t.key];
  const [there, open] = [ms(t.seen_at), ms(t.opened_at)];
  if (here?.to !== undefined && there <= here.up && open <= here.on)
    return here.to;
  const until = Math.max(here?.up ?? 0, there, open);
  if (!until && ms(t.created_at) < seen.since) return Infinity;
  return Math.max(until, seen.since);
}

// What shows in a conversation as something said or done. Results, approvals and turn ends belong to what is there.
const shows = new Set<Event['type']>([
  'user_message',
  'text_delta',
  'assistant_text',
  'thinking_delta',
  'thinking',
  'tool_call',
  'answer',
  'notice',
  'error',
]);

// theirs: the user wrote it, or it only repeats what they said, so it is no news to them.
const theirs = (e: Event) =>
  e.from?.length ? e.from.every((f) => !!f.answer) : e.type === 'user_message';

// watched: made and opened just now, with nothing in it that could have been missed; until is before it was made.
export const watched = (events: Event[], until: number, created?: string) =>
  until < ms(created) &&
  ms(events[events.length - 1]?.ts) - ms(created) < FRESH;

// Unseen is the first event the user has not seen. more says that older pages may hold an earlier one.
export type Unseen = { seq: number; more: boolean };

// firstUnseen finds it among events, which are the newest of the conversation, or all of it when complete. created is
// when the task was made.
export function firstUnseen(
  events: Event[],
  until: number,
  complete: boolean,
  created?: string,
): Unseen | null {
  if (watched(events, until, created)) return null;
  let first: Event | undefined;
  // Whether what is loaded reaches back to what the user knows.
  let reaches = complete || (!!events[0] && ms(events[0].ts) <= until);
  for (const e of events) {
    // A fork starts with a copy of what the user forked.
    if (e.type === 'forked') {
      first = undefined;
      reaches = true;
      continue;
    }
    if (first || ms(e.ts) <= until) continue;
    if (e.parent_tool_use_id || !shows.has(e.type) || theirs(e)) continue;
    first = e;
  }
  return first ? { seq: first.seq, more: !reaches } : null;
}

// lineAt is the event the line above what is new goes before: the first the user has not seen, with something above it
// that they have. null is that there is to be no line, undefined that older pages have to be loaded to know.
export function lineAt(
  events: Event[],
  until: number,
  complete: boolean,
  created?: string,
): number | null | undefined {
  const first = firstUnseen(events, until, complete, created);
  if (!first) return null;
  if (first.more) return undefined;
  const known = events.some(
    (e) => e.seq < first.seq && (e.type === 'forked' || ms(e.ts) <= until),
  );
  return known ? first.seq : null;
}

// unseenIndex is the block that event is in: the last one that starts at or before it, as an answer the user saw the
// beginning of goes on in the same block.
export function unseenIndex(blocks: Block[], seq: number): number {
  let at = 0;
  blocks.forEach((b, i) => {
    if (Number(b.key) <= seq) at = i;
  });
  return at;
}

// readOn is how far the user has read by now, from read on: to the end when that is on screen, else up to the first block
// they have not seen the whole of. blocks are those of events, and whole says whether all of one has been in sight.
export function readOn(
  events: Event[],
  blocks: Block[],
  read: number,
  end: boolean,
  whole: (key: string) => boolean,
): number {
  const last = ms(events[events.length - 1]?.ts);
  if (end || read >= last) return Math.max(read, last);
  const first = firstUnseen(events, read, true);
  if (!first) return last;
  const next = blocks
    .slice(unseenIndex(blocks, first.seq))
    .find((b) => !Number.isNaN(Number(b.key)) && !whole(b.key));
  if (!next) return last;
  const start = events.find((e) => e.seq === Number(next.key));
  return Math.max(read, ms(start?.ts) - 1);
}
