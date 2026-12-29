import { reportText } from './hub';
import { readable } from './quote';
import type { Block } from './state';
import type { TurnEnd } from './turns';
import type { MessageFrom } from './types';

// How what a boss says is laid out in a conversation with it (decision 0239): each thing it reports in a bubble of its
// own, which can be quoted and leads to its task.

// A heading names the task it is about as a link to rift-task:<id>, which internal/boss/guide.go asks for.
const link =
  /\[((?:[^[\]\n]|\[[^[\]\n]*\])*)\]\(\s*<?rift-task:([\w-]*)[^)\n]*\)/g;
const bare = /\s*[（(<]?rift-task:([\w-]*)[)）>]?/g;

const idsIn = (heading: string): string[] =>
  [...heading.matchAll(/rift-task:([\w-]+)/g)].map((m) => m[1]);

// hideTasks takes the numbers of tasks out of a text that is shown.
export const hideTasks = (text: string): string =>
  text.includes('rift-task:')
    ? text
        .replace(link, (_, label: string) => (label === '任务' ? '' : label))
        .replace(bare, '')
        .replace(/^(#{1,6} .*?)[ \t]+$/gm, '$1')
    : text;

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
        title: readable(hideTasks(h.title)),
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

// Foot is what the line with the time says of a turn: whether it told of several things, and else the task it is about.
export type Foot = { several: boolean; task?: string };

const results = new Set<MessageFrom['kind']>([
  'done',
  'failed',
  'stopped',
  'cut',
]);

// replyTurns says where the face of the boss stands, above the first it says after a turn began or someone else spoke,
// and what goes on the line at the end of each turn, by the event that ended it.
export function replyTurns(
  items: Block[],
  ends: ReadonlyMap<string, TurnEnd>,
): { heads: Set<string>; feet: Map<number, Foot> } {
  const heads = new Set<string>();
  const feet = new Map<number, Foot>();
  let speaking = false;
  let parts = 0;
  let about = new Set<string>();
  for (const b of items) {
    if (b.kind === 'user' || b.kind === 'answer') speaking = false;
    if (b.kind === 'user')
      for (const f of b.from ?? [])
        if (results.has(f.kind)) about.add(f.task_id);
    if (b.kind === 'say' && b.text.trim()) {
      if (!speaking) heads.add(b.key);
      speaking = true;
      parts += replyParts(b.text)?.parts.length ?? 0;
    }
    const end = ends.get(b.key);
    if (!end) continue;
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
  }
  return { heads, feet };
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
