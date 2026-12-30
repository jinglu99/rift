import type { Event } from './types';

// hiddenSeqs are the events conversation rewinds went back on, except those of the rewinds in shown (by the seq of
// their rewound event); riftd leaves out the same ones (decision 0144).
export function hiddenSeqs(
  events: Event[],
  shown: ReadonlySet<number> = new Set(),
): Set<number> {
  const spans: [number, number][] = [];
  for (const e of events) {
    if (e.type === 'rewound' && e.rewind?.conversation && !shown.has(e.seq))
      spans.push([e.rewind.to_seq, e.seq]);
  }
  const out = new Set<number>();
  if (spans.length === 0) return out;
  for (const e of events) {
    if (spans.some(([from, to]) => e.seq >= from && e.seq < to)) out.add(e.seq);
  }
  return out;
}

// visibleEvents is the history as the conversation stands after its rewinds.
export function visibleEvents(
  events: Event[],
  shown?: ReadonlySet<number>,
): Event[] {
  const hidden = hiddenSeqs(events, shown);
  return hidden.size === 0 ? events : events.filter((e) => !hidden.has(e.seq));
}

const turnEnded = (e: Event) =>
  e.type === 'turn_done' ||
  (e.type === 'status' &&
    (e.status === 'idle' ||
      e.status === 'interrupted' ||
      e.status === 'error'));

// rewindTargets are the seqs of the messages that opened a turn: what a task can go back to. A message sent while a
// turn ran (a steer) is not one.
export function rewindTargets(events: Event[], complete = true): Set<string> {
  const out = new Set<string>();
  // A partial window may begin in the middle of a turn: its first message is not known to open one.
  let open = !complete;
  // Another agent has none of what was before it, so nothing leads back across a switch (decision 0267).
  let crossing = false;
  for (const e of events) {
    if (e.parent_tool_use_id) continue;
    if (e.switched) {
      out.clear();
      crossing = true;
    } else if (e.type === 'user_message') {
      if (!open && !crossing) out.add(String(e.seq));
      open = true;
      crossing = false;
    } else if (turnEnded(e)) open = false;
  }
  return out;
}

// retryFrom goes back to before a message, then sends it as it was changed; each step answers why it failed, or null.
// Nothing is sent unless it went back; went with an error means the message is gone and still unsent.
export async function retryFrom(
  back: () => Promise<string | null>,
  send: () => Promise<string | null>,
): Promise<{ went: boolean; error: string | null }> {
  const refused = await back();
  if (refused !== null) return { went: false, error: refused };
  return { went: true, error: await send() };
}

// rewoundText says what a rewind went back on, for the line that stands in for it.
export function rewoundText(e: Event): string {
  const r = e.rewind;
  if (!r) return '';
  const files = r.files?.length ?? 0;
  if (!r.conversation) {
    const said = (e.text ?? '').replace(/\s+/g, ' ').trim();
    const short = said.length > 20 ? `${said.slice(0, 20)}…` : said;
    return `已把 ${files} 个文件恢复到「${short}」发出之前`;
  }
  return `已回退 ${r.turns ?? 0} 轮${r.code ? `，恢复了 ${files} 个文件` : ''}`;
}
