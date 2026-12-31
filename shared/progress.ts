import { replyParts } from './bossreply';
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

// Opened are the lines the reader opened, by any turn in them, and the turns they look at all of.
export type Opened = {
  lines: ReadonlySet<number>;
  turns: ReadonlySet<number>;
};
export const noneOpened: Opened = { lines: new Set(), turns: new Set() };

export const lineOpen = (o: Opened, b: ProgressBlock): boolean =>
  b.turns.some((t) => o.lines.has(t.seq));

export function toggleLine(o: Opened, b: ProgressBlock): Opened {
  const lines = new Set(o.lines);
  if (lineOpen(o, b)) for (const t of b.turns) lines.delete(t.seq);
  else lines.add(b.turns[0].seq);
  return { ...o, lines };
}

export function toggleTurn(o: Opened, seq: number): Opened {
  const turns = new Set(o.turns);
  if (!turns.delete(seq)) turns.add(seq);
  return { ...o, turns };
}

// openAt opens what an event is in, for a reader who is led there; o itself when it is in no such line.
export function openAt(o: Opened, rows: Block[], seq: number): Opened {
  const t = turnsIn(rows).find((x) => x.from <= seq && seq <= x.seq);
  if (!t || (o.lines.has(t.seq) && o.turns.has(t.seq))) return o;
  return {
    lines: new Set(o.lines).add(t.seq),
    turns: new Set(o.turns).add(t.seq),
  };
}

// hiddenIn are the blocks that are in such lines and not shown, by their keys.
export const hiddenIn = (rows: Block[], o: Opened): ReadonlySet<string> =>
  new Set(
    rows.flatMap((b) =>
      b.kind === 'progress'
        ? b.turns.flatMap((t) =>
            lineOpen(o, b) && o.turns.has(t.seq)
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
