import { reportText } from './hub';
import { type Mark, markOf, type Opened } from './progress';
import { readable } from './quote';
import type { Block } from './state';
import type { TurnEnd } from './turns';
import type { AskedFor, AskedWords, MessageFrom } from './types';

// How what a boss says is laid out in a conversation with it (decision 0239): each thing it reports in a bubble of its
// own, which can be quoted and leads to its task.

const idsIn = (heading: string): string[] =>
  [...heading.matchAll(/rift-task:([\w-]+)/g)].map((m) => m[1]);

// taskIn is the task a heading is about, when it names exactly one and there is such a task.
export function taskIn<T>(
  ids: string[],
  find: (id: string) => T | undefined,
): T | undefined {
  return new Set(ids).size === 1 ? find(ids[0]) : undefined;
}

export type Part = {
  title: string;
  // What is below the heading, and the whole of it as it was written.
  body: string;
  text: string;
  // The tasks its heading names, not looked up yet.
  ids: string[];
};

type Heading = { at: number; level: number; title: string };

function headings(lines: string[]): Heading[] {
  const out: Heading[] = [];
  let fence = '';
  lines.forEach((line, at) => {
    const mark = /^ {0,3}(```+|~~~+)/.exec(line)?.[1];
    if (fence) {
      if (mark?.startsWith(fence)) fence = '';
      return;
    }
    if (mark) {
      fence = mark;
      return;
    }
    const h = /^ {0,3}(#{1,6})[ \t]+(.*?)(?:[ \t]+#+)?[ \t]*$/.exec(line);
    if (h?.[2]) out.push({ at, level: h[1].length, title: h[2] });
  });
  return out;
}

// replyParts cuts what a boss says at the headings it gave each thing, the largest there are several of; lead is what
// comes before the first. It is null for what is about one thing, or has no headings.
export function replyParts(
  text: string,
): { lead: string; parts: Part[] } | null {
  const lines = text.split('\n');
  const all = headings(lines);
  // One that names a task counts by itself: smaller headings below the only thing there is do not make it several.
  const cut = Math.min(
    ...all
      .filter(
        (h) =>
          idsIn(h.title).length > 0 ||
          all.filter((o) => o.level === h.level).length > 1,
      )
      .map((h) => h.level),
  );
  const at = all.filter((h) => h.level === cut);
  if (at.length < 2) return null;
  return {
    lead: lines.slice(0, at[0].at).join('\n').trim(),
    parts: at.map((h, i) => {
      const end = at[i + 1]?.at;
      return {
        title: readable(h.title),
        body: lines
          .slice(h.at + 1, end)
          .join('\n')
          .trim(),
        text: lines.slice(h.at, end).join('\n').trim(),
        ids: idsIn(h.title),
      };
    }),
  };
}

// How many things a boss tells of on its own accord are shown at once.
const FEW = 3;

const asksIn = (p: Part): boolean => /[?？]/.test(p.text);

// laterParts are those of parts that are put behind a line, by their places: all but the first few, of which what asks
// something goes first.
export function laterParts(parts: Part[]): ReadonlySet<number> {
  const order = parts
    .map((_, i) => i)
    .sort(
      (a, b) => Number(asksIn(parts[b])) - Number(asksIn(parts[a])) || a - b,
    );
  return new Set(order.slice(FEW));
}

// laterText is what that line says.
export function laterText(parts: Part[], later: ReadonlySet<number>): string {
  const rest = parts.filter((_, i) => later.has(i));
  const what = rest.length === 1 ? `：${rest[0].title}` : ` ${rest.length} 件`;
  return `还有${what}${rest.some(asksIn) ? '，要你定' : ''}`;
}

// cutShort are the replies some things of which are behind such a line now, by their keys: they have not been seen whole.
export const cutShort = (
  items: Block[],
  marks: ReadonlyMap<string, Mark>,
  o: Opened,
): ReadonlySet<string> =>
  new Set(
    items.flatMap((b) =>
      b.kind === 'say' &&
      marks.has(b.key) &&
      !o.replies.has(b.key) &&
      (replyParts(b.text)?.parts.length ?? 0) > FEW
        ? [b.key]
        : [],
    ),
  );

// Foot is what the line with the time says of a turn: whether it told of several things, and else the task it is about.
export type Foot = { several: boolean; task?: string };

const results = new Set<MessageFrom['kind']>([
  'done',
  'failed',
  'stopped',
  'cut',
]);

// SaidFor are the words of the user that led to what a reply is about: above all of it, or above its parts, one for each
// (decision 0257).
export type SaidFor = {
  all?: AskedWords[];
  parts?: (AskedWords[] | undefined)[];
};

const wordsKey = (words: AskedWords[]) =>
  words.map((w) => `${w.chat_id ?? ''}/${w.seq}`).join();

// shared are the words when all of them are the same ones; one of which nobody knows any is not.
function shared(all: (AskedWords[] | undefined)[]): AskedWords[] | undefined {
  const [first] = all;
  return first?.length &&
    all.every((w) => w?.length && wordsKey(w) === wordsKey(first))
    ? first
    : undefined;
}

function asksOf(text: string, turn: AskedFor[], own: AskedFor[]): SaidFor {
  const cut = replyParts(text);
  if (!cut)
    return { all: shared((own.length ? own : turn).map((a) => a.words)) };
  const known = new Map(
    [...turn, ...own]
      .filter((a) => a.words?.length)
      .map((a) => [a.task_id, a.words]),
  );
  const parts = cut.parts.map((p) => taskIn(p.ids, (id) => known.get(id)));
  const all = cut.lead ? shared(parts) : undefined;
  return all ? { all } : { parts };
}

// replyTurns says where the face of the boss stands, above the first it says after a turn began or someone else spoke,
// what goes on the line at the end of each turn, by the event that ended it, and which words of the user each reply shows,
// by its block. What a turn has shown it does not show again further down. marks say of what a boss says of its own accord
// why the user hears of it, in place of its face.
export function replyTurns(
  items: Block[],
  ends: ReadonlyMap<string, TurnEnd>,
): {
  heads: Set<string>;
  feet: Map<number, Foot>;
  asks: Map<string, SaidFor>;
  marks: Map<string, Mark>;
} {
  const heads = new Set<string>();
  const feet = new Map<number, Foot>();
  const asks = new Map<string, SaidFor>();
  const marks = new Map<string, Mark>();
  let first = '';
  let asked: AskedFor[] = [];
  let shown = new Set<string>();
  let speaking = false;
  let parts = 0;
  let about = new Set<string>();
  for (const b of items) {
    if (b.kind === 'user' || b.kind === 'answer') speaking = false;
    if (b.kind === 'user')
      for (const f of b.from ?? [])
        if (results.has(f.kind)) about.add(f.task_id);
    if (b.kind === 'user' && b.from) {
      asked = b.asked ?? [];
      shown = new Set();
    }
    if (b.kind === 'say' && b.text.trim()) {
      if (!speaking) heads.add(b.key);
      first ||= b.key;
      speaking = true;
      parts += replyParts(b.text)?.parts.length ?? 0;
      const a = asksOf(b.text, asked, b.asked ?? []);
      const fresh = (w?: AskedWords[]) =>
        w && !shown.has(wordsKey(w)) ? w : undefined;
      const all = fresh(a.all);
      const each = a.parts?.map(fresh);
      if (all) asks.set(b.key, { all });
      else if (each?.some(Boolean)) asks.set(b.key, { parts: each });
      for (const w of [all, ...(each ?? [])]) if (w) shown.add(wordsKey(w));
    }
    const end = ends.get(b.key);
    if (!end) continue;
    const mark = markOf(end.word);
    if (first && mark) marks.set(first, mark);
    first = '';
    const [task] = about;
    feet.set(
      end.endSeq,
      parts > 1
        ? { several: true }
        : { several: false, ...(about.size === 1 ? { task } : {}) },
    );
    speaking = false;
    parts = 0;
    about = new Set();
    asked = [];
    shown = new Set();
  }
  return { heads, feet, asks, marks };
}

export type Report = { from: MessageFrom; text: string; note: string };

const section = /^## 「.*」（(t_\w+)(?:，(在「.*」上))?）(.*)$/;

// reportsOf are the results in a message riftd made of them, by task; null for any other message. note says where that
// was, and how it went unless it is simply done.
export function reportsOf(from: MessageFrom[], text: string): Report[] | null {
  const got = new Map<string, { said: string[][]; note: string }>();
  let now: string[] | undefined;
  for (const line of reportText(text).split('\n')) {
    const m = section.exec(line);
    const f = m && from.find((x) => x.task_id === m[1]);
    if (!f) {
      now?.push(line);
      continue;
    }
    const plain = f.kind === 'done' && !f.waits;
    const one = got.get(f.task_id) ?? { said: [], note: '' };
    one.note = [m[2], plain ? '' : m[3]].filter(Boolean).join('，');
    one.said.push((now = []));
    got.set(f.task_id, one);
  }
  if (!from.length || from.some((f) => !got.has(f.task_id))) return null;
  return from.map((f) => {
    const { said, note } = got.get(f.task_id)!;
    return {
      from: f,
      text: said
        .map((l) => l.join('\n').trim())
        .filter(Boolean)
        .join('\n\n'),
      note,
    };
  });
}
