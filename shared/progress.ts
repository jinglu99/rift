import { replyParts } from './bossreply';
import { clockTime, dayText } from './format';
import { fromText, itsTurn } from './hub';
import { readable } from './quote';
import { type Block, standalone } from './state';
import type { Event, MessageFrom, TurnWord } from './types';

// What a boss is woken for and that asks nothing of the user goes into one line between two messages, kept up in place;
// all of it is there once that is opened (decision 0290). riftd says which turns those are.

// Passed is one such turn: the event that ended it, when, what came of it in a line, whose work it was about, and all
// that was said and done in it.
export type Passed = {
  seq: number;
  from: number;
  at: string;
  text: string;
  tasks: string[];
  items: Block[];
};

export type ProgressBlock = {
  kind: 'progress';
  key: string;
  turns: Passed[];
};

const numberOf = (b: Block): number =>
  Number(b.key.replace(/^(settled|handed):/, ''));

const results = new Set<MessageFrom['kind']>([
  'done',
  'failed',
  'stopped',
  'cut',
  'gone',
]);

// passes is whether a block may go out of sight with its turn. A client is not to hide what it was not made for, whatever
// riftd says of the turn.
function passes(b: Block): boolean {
  switch (b.kind) {
    case 'user':
      return !!b.from?.length && b.from.every((f) => results.has(f.kind));
    case 'say':
      return !b.streaming;
    case 'steps':
      return !b.steps.some((s) => standalone(s.tool));
    case 'note':
      return itsTurn({ text: b.text, from: b.from });
    case 'think':
    case 'handed':
    case 'memory':
      return true;
    default:
      return false;
  }
}

// What may come up between two turns stands by itself, above the one that began after it.
const between = (b: Block): boolean =>
  b.kind === 'answer' || (b.kind === 'note' && !passes(b));

const MOST = 80;

// gist is the first thing a reply says, or what each thing it reports comes to.
export function gist(text: string): string {
  const cut = replyParts(text);
  const said = cut
    ? cut.lead || cut.parts.map((p) => p.title).join('；')
    : text;
  const line =
    readable(said)
      .split('\n')
      .map((l) => l.trim())
      .find((l) => /[\p{L}\p{N}]/u.test(l)) ?? '';
  const first = cut && !cut.lead ? line : line.split(/(?<=[。！？!?；])/u)[0];
  const plain = first.replace(/[。；;.]+$/u, '').trim();
  return [...plain].length > MOST
    ? `${[...plain].slice(0, MOST).join('')}…`
    : plain;
}

function passed(items: Block[], end: Event): Passed {
  let text = '';
  let told = '';
  const tasks = new Set<string>();
  for (const b of items) {
    if (b.kind === 'say') text = gist(b.text) || text;
    if (b.kind !== 'user' || !b.from) continue;
    told ||= fromText(b.from, b.text);
    for (const f of b.from) tasks.add(f.task_id);
  }
  return {
    seq: end.seq,
    from: Math.min(...items.map(numberOf)),
    at: end.ts,
    text: text || told || '看过了，没有要说的',
    tasks: [...tasks],
    items,
  };
}

// foldProgress is items, as conversation made them of events, with the turns that ask nothing of the user in one line for
// as many as follow one another.
export function foldProgress(items: Block[], events: Event[]): Block[] {
  if (!events.some((e) => e.word === 'progress')) return items;
  const out: Block[] = [];
  let at = 0;
  // Up to where the turns before went.
  const upTo = (seq: number): Block[] => {
    const start = at;
    while (at < items.length && !(numberOf(items[at]) > seq)) at++;
    return items.slice(start, at);
  };
  for (const e of events) {
    if (e.parent_tool_use_id) continue;
    const over =
      e.type === 'turn_done' ||
      (e.type === 'status' &&
        (e.status === 'interrupted' || e.status === 'error'));
    if (!over) continue;
    const turn = upTo(e.seq);
    const from = turn.findIndex((b) => !between(b));
    if (e.word !== 'progress' || from < 0 || !turn.slice(from).every(passes)) {
      out.push(...turn);
      continue;
    }
    out.push(...turn.slice(0, from));
    const p = passed(turn.slice(from), e);
    const last = out[out.length - 1];
    if (last?.kind === 'progress') last.turns.push(p);
    else out.push({ kind: 'progress', key: `progress:${p.from}`, turns: [p] });
  }
  out.push(...items.slice(at));
  return out;
}

// goesFurther is whether the first thing that is loaded is such a line, which may have more turns before that: how many
// there are and since when is only known with those.
export const goesFurther = (rows: Block[], complete: boolean): boolean =>
  !complete && rows[0]?.kind === 'progress';

const turnsIn = (rows: Block[]): Passed[] =>
  rows.flatMap((b) => (b.kind === 'progress' ? b.turns : []));

// withoutPassed is events without what went into such lines: it is no news.
export function withoutPassed(events: Event[], rows: Block[]): Event[] {
  const turns = turnsIn(rows);
  if (!turns.length) return events;
  let i = 0;
  return events.filter((e) => {
    while (i < turns.length && turns[i].seq < e.seq) i++;
    return !(i < turns.length && turns[i].from <= e.seq);
  });
}

// progressLine is what such a line says.
export const progressLine = ({ turns }: ProgressBlock): string => {
  const { text } = turns[turns.length - 1];
  return turns.length > 1 ? `${turns.length} 条，最近：${text}` : text;
};

// Opened are the lines the reader opened and those they want the earlier turns of too, by any turn in them, the turns they
// look at all of, and the replies of many things they had the rest of shown, by their keys.
export type Opened = {
  lines: ReadonlySet<number>;
  earlier: ReadonlySet<number>;
  turns: ReadonlySet<number>;
  replies: ReadonlySet<string>;
};
export const noneOpened: Opened = {
  lines: new Set(),
  earlier: new Set(),
  turns: new Set(),
  replies: new Set(),
};

export const lineOpen = (o: Opened, b: ProgressBlock): boolean =>
  b.turns.some((t) => o.lines.has(t.seq));

// toggled is of with b in it, or no longer; as a line grows it stays the same one.
function toggled(of: ReadonlySet<number>, b: ProgressBlock) {
  const out = new Set(of);
  const was = b.turns.filter((t) => out.delete(t.seq)).length > 0;
  if (!was) out.add(b.turns[0].seq);
  return out;
}

export const toggleLine = (o: Opened, b: ProgressBlock): Opened => ({
  ...o,
  lines: toggled(o.lines, b),
});

export const toggleEarlier = (o: Opened, b: ProgressBlock): Opened => ({
  ...o,
  earlier: toggled(o.earlier, b),
});

export const openReply = (o: Opened, key: string): Opened =>
  o.replies.has(key) ? o : { ...o, replies: new Set(o.replies).add(key) };

// How many of the latest turns an open line begins with.
export const RECENT = 5;

const earlierOpen = (o: Opened, b: ProgressBlock): boolean =>
  b.turns.some((t) => o.earlier.has(t.seq));

// listed is what an open line shows: how many came before the latest and since when, unless there are none, and the turns
// by day, each with its day where that is not plain.
export function listed(
  o: Opened,
  b: ProgressBlock,
  now: Date,
): {
  earlier?: { text: string; open: boolean };
  days: { day: string; turns: Passed[] }[];
} {
  const before = Math.max(0, b.turns.length - RECENT);
  const open = earlierOpen(o, b);
  const days: { day: string; turns: Passed[] }[] = [];
  for (const t of open ? b.turns : b.turns.slice(before)) {
    const day = dayText(t.at, now);
    const last = days[days.length - 1];
    if (last?.day === day) last.turns.push(t);
    else days.push({ day, turns: [t] });
  }
  if (days.length === 1 && days[0].day === '今天') days[0].day = '';
  return {
    ...(before
      ? {
          earlier: {
            text: `更早的 ${before} 条，从${spaced(clockTime(b.turns[0].at, now))}起`,
            open,
          },
        }
      : {}),
    days,
  };
}

// spaced sets a time apart from the words around it.
const spaced = (at: string) => (/^\d/.test(at) ? ` ${at} ` : `${at} `);

export function toggleTurn(o: Opened, seq: number): Opened {
  const turns = new Set(o.turns);
  if (!turns.delete(seq)) turns.add(seq);
  return { ...o, turns };
}

// openAt opens what an event is in, for a reader who is led there; o itself when it is in no such line.
export function openAt(o: Opened, rows: Block[], seq: number): Opened {
  const b = rows.find(
    (x): x is ProgressBlock =>
      x.kind === 'progress' &&
      x.turns.some((t) => t.from <= seq && seq <= t.seq),
  );
  const at = b?.turns.findIndex((t) => t.from <= seq && seq <= t.seq) ?? -1;
  if (!b || at < 0) return o;
  const { seq: t } = b.turns[at];
  const early = at < b.turns.length - RECENT && !earlierOpen(o, b);
  if (lineOpen(o, b) && o.turns.has(t) && !early) return o;
  return {
    ...o,
    lines: new Set(o.lines).add(t),
    turns: new Set(o.turns).add(t),
    ...(early ? { earlier: new Set(o.earlier).add(t) } : {}),
  };
}

// hiddenIn are the blocks that are in such lines and not shown, by their keys.
export const hiddenIn = (rows: Block[], o: Opened): ReadonlySet<string> =>
  new Set(
    rows.flatMap((b) =>
      b.kind === 'progress'
        ? b.turns.flatMap((t, i) =>
            lineOpen(o, b) &&
            o.turns.has(t.seq) &&
            (i >= b.turns.length - RECENT || earlierOpen(o, b))
              ? []
              : t.items.map((x) => x.key),
          )
        : [],
    ),
  );

// rowOf is the block of rows that the one with that key is in, by its key.
export const rowOf = (rows: Block[], key: string): string =>
  rows.find(
    (b) =>
      b.kind === 'progress' &&
      b.turns.some((t) => t.items.some((x) => x.key === key)),
  )?.key ?? key;

// Mark stands above what a boss says of its own accord, and says why the user hears of it.
export type Mark = { text: string; bad?: boolean };

const marks: Partial<Record<TurnWord, Mark>> = {
  decide: { text: '要你定' },
  ready: { text: '可以试了' },
  read: { text: '可以看了' },
  asked: { text: '你说过要告诉你的' },
  stuck: { text: '出了问题，我解决不了', bad: true },
  failed: { text: '出了问题', bad: true },
};

export const markOf = (word?: TurnWord): Mark | undefined =>
  word && marks[word];
