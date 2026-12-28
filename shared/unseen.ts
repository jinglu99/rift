import type { Thing } from './board';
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

// seenUntil is up to when the user knows what happened in t, on whichever client they looked: what came after is new.
// undefined while it is not known yet. What others start is not news to them, as with isUnseen.
export function seenUntil(
  t: DeviceTask,
  me: string,
  seen?: Seen,
): number | undefined {
  if (!seen) return undefined;
  if (t.created_by && t.created_by !== me) return Infinity;
  return Math.max(
    seen.at[t.key]?.up ?? 0,
    ms(t.seen_at),
    ms(t.opened_at),
    seen.since,
  );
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
  const last = ms(events[events.length - 1]?.ts);
  if (until < ms(created) && last - ms(created) < FRESH) return null;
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

// asksNew is whether something that waits for the user's yes came since they last looked and before they opened the
// conversation. Its card is at the very end, so they are not kept further up, where nothing would tell of it.
export const asksNew = (asks: Thing[], until: number, opened: number) =>
  asks.some(
    (t) =>
      t.wait === 'major' &&
      ms(t.updated_at) > until &&
      ms(t.updated_at) <= opened,
  );

// unseenIndex is the block that event is in: the last one that starts at or before it, as an answer the user saw the
// beginning of goes on in the same block.
export function unseenIndex(blocks: Block[], seq: number): number {
  let at = 0;
  blocks.forEach((b, i) => {
    if (Number(b.key) <= seq) at = i;
  });
  return at;
}
