// An "@" in a message to a boss opens the list of what it gave away (decision 0263), a "#" that of the user's projects
// (decision 0294). Inputs tell only what is in them now, on a phone not even where the cursor is, so all of this goes by
// how one text became the next.

// Mention is what is being looked for: text.slice(from, to) is the mark with what was typed after it.
export type Mention = { from: number; to: number };

export type Mark = '@' | '#';
const AT: readonly Mark[] = ['@'];

const markAs = (c: string | undefined): Mark | null =>
  c === '@' || c === '＠' ? '@' : c === '#' || c === '＃' ? '#' : null;

// markOf is the mark that what is looked for begins with.
export const markOf = (text: string, m: Mention): Mark =>
  markAs(text[m.from]) ?? '@';

// What a mark right after is part of, and opens nothing: an address, a heading or the name of a language.
const within: Record<Mark, RegExp> = {
  '@': /[\w.%+-]/,
  '#': /[\w.%+\-#＃/&=]/,
};
// What cannot follow a mark: a heading has a space there, a number is one of an issue.
const never: Record<Mark, RegExp> = { '@': /^\s|\n/, '#': /^[\s\d]|\n/ };

// opened is where a single one of marks was just typed.
function opened(
  before: string,
  after: string,
  marks: readonly Mark[],
): Mention | null {
  const most = Math.min(before.length, after.length);
  let head = 0;
  while (head < most && before[head] === after[head]) head++;
  let tail = 0;
  while (
    tail < most - head &&
    before[before.length - 1 - tail] === after[after.length - 1 - tail]
  )
    tail++;
  const mark = markAs(after[head]);
  if (after.length - tail - head !== 1 || !mark || !marks.includes(mark))
    return null;
  return within[mark].test(after[head - 1] ?? '')
    ? null
    : { from: head, to: head + 1 };
}

export const sought = (text: string, m: Mention): string =>
  text.slice(m.from + 1, m.to);

const MOST = 40;

// nextMention follows what is looked for as the text changes; null once nothing is.
export function nextMention(
  was: Mention | null,
  before: string,
  after: string,
  // Those that open a list here.
  marks: readonly Mark[] = AT,
): Mention | null {
  if (before === after) return was;
  if (was) {
    const to = after.length - (before.length - was.to);
    const now = { from: was.from, to };
    if (
      to > was.from &&
      after.startsWith(before.slice(0, was.from + 1)) &&
      after.endsWith(before.slice(was.to))
    ) {
      const q = sought(after, now);
      const mark = markOf(after, now);
      if (![...q].some((c) => markAs(c) === mark))
        return never[mark].test(q) || q.length > MOST ? null : now;
    }
  }
  return opened(before, after, marks);
}

// overWith is whether q cannot be a name any more when none has it: the user went on with the sentence.
export const overWith = (q: string): boolean =>
  /[\s，。！？、；：,.!?;:]$/.test(q);

// settled leaves off the letters at the end of q, which on a phone may be a word that is still being chosen for.
export const settled = (q: string): string => q.replace(/[a-z'’ ]+$/i, '');

// named puts the name in the place of the mark, as plain words; at is where the cursor goes.
export function named(
  text: string,
  m: Mention,
  name: string,
): { text: string; at: number } {
  const put = `「${name}」`;
  return {
    text: text.slice(0, m.from) + put + text.slice(m.to),
    at: m.from + put.length,
  };
}

// parted splits a name where it has q, to show what was found; ['', '', name] when it has it only in some other way.
export function parted(name: string, q: string): [string, string, string] {
  const want = q.trim();
  const i = want ? name.toLowerCase().indexOf(want.toLowerCase()) : -1;
  return i < 0
    ? ['', '', name]
    : [
        name.slice(0, i),
        name.slice(i, i + want.length),
        name.slice(i + want.length),
      ];
}
