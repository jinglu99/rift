import type { Block, DeviceTask } from './state';
import { bossy } from './bosses';
import type { Event, SetSeenRequest } from './types';

// Which replies of a conversation the user has had before them as a whole. What is only there to be read goes from the
// board once they have (decision 0271), so nothing counts that merely marks a conversation as looked at.

// Where a block is, in the units of the screen, from the top of what one can see of the conversation.
export type Box = { key: string; top: number; bottom: number };

export type Shown = {
  // The blocks whose beginning, and whose end once there was no more to come, have been in sight.
  begun: Set<string>;
  ended: Set<string>;
  // The replies that were whole, and those of them the device knows of.
  whole: Set<number>;
  told: Set<number>;
};

export const nothingShown = (): Shown => ({
  begun: new Set(),
  ended: new Set(),
  whole: new Set(),
  told: new Set(),
});

// readsMatter is whether anything goes by what the user has read in t: a talk with a boss, or work one gave away.
export const readsMatter = (t: DeviceTask): boolean =>
  bossy(t) || !!t.parent_task_id;

// How many of the last replies are looked at: what is further up was over long ago.
const LAST = 20;

export const lastReplies = (items: Block[]): string[] =>
  items
    .filter((b) => b.kind === 'say' && b.text.trim())
    .slice(-LAST)
    .map((b) => b.key);

const goesOn = new Set<Event['type']>([
  'text_delta',
  'thinking_delta',
  'thinking',
]);

// repliedAt is the event a reply ended with, by the key of its block; undefined while more of it is to come, or when it
// was cut off.
export function repliedAt(events: Event[], key: string): number | undefined {
  const from = Number(key);
  const at = events.findIndex((e) => e.seq === from);
  if (at < 0) return undefined;
  for (const e of events.slice(at)) {
    if (e.parent_tool_use_id) continue;
    if (e.type === 'assistant_text') return e.seq;
    if (!goesOn.has(e.type)) return undefined;
  }
  return undefined;
}

// A line at the very edge may be off by less than the eye can tell.
const EDGE = 2;

// look notes what is in sight now of a conversation of which high can be seen.
export function look(
  s: Shown,
  boxes: Box[],
  high: number,
  endOf: (key: string) => number | undefined,
): void {
  if (high <= 0) return;
  for (const { key, top, bottom } of boxes) {
    if (top >= -EDGE && top < high) s.begun.add(key);
    const end = endOf(key);
    if (end === undefined) continue;
    if (bottom <= high + EDGE && bottom > 0) s.ended.add(key);
    if (s.begun.has(key) && s.ended.has(key)) s.whole.add(end);
  }
}

// toTell is what the device has yet to hear, or null.
export function toTell(s: Shown): SetSeenRequest | null {
  const shown = [...s.whole].filter((seq) => !s.told.has(seq));
  return shown.length ? { shown } : null;
}

export const wasTold = (s: Shown, req: SetSeenRequest): void =>
  req.shown?.forEach((seq) => s.told.add(seq));
