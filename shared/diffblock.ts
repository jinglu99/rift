export type DiffLine = {
  // What stands before the line: added, taken away, the same, or a note on where it is.
  mark: '+' | '-' | ' ' | '@';
  text: string;
};

const HEADER =
  /^(diff --git |index [0-9a-f]+\.\.|--- |\+\+\+ |@@ |\\ No newline)/;

// diffLines reads a block of code that shows a change, by its language or by how all of its lines begin; undefined for
// any other.
export function diffLines(code: string, lang = ''): DiffLine[] | undefined {
  const lines = code.replace(/\n$/, '').split('\n');
  const marked = lines.map((l): DiffLine => {
    if (HEADER.test(l)) return { mark: '@', text: l };
    const m = l[0];
    return m === '+' || m === '-' || m === ' '
      ? { mark: m, text: l.slice(1) }
      : { mark: ' ', text: l };
  });
  const has = (m: DiffLine['mark']) => marked.some((l) => l.mark === m);
  if (/^(diff|patch)$/i.test(lang))
    return has('+') || has('-') ? marked : undefined;
  // Without being told: something went and something came, and every other line leaves room for the marks.
  return has('+') &&
    has('-') &&
    lines.every((l) => l === '' || HEADER.test(l) || /^[-+ ]/.test(l))
    ? marked
    : undefined;
}

export type DiffSide = 'before' | 'after';

// What the buttons that copy one side of a change say.
export const copySide: [DiffSide, string][] = [
  ['before', '复制改前的'],
  ['after', '复制改后的'],
];

// diffSide is what the changed part said before the change, or says once it is made.
export function diffSide(lines: DiffLine[], side: DiffSide): string {
  const mark = side === 'before' ? '-' : '+';
  const kept = lines.filter((l) => l.mark === mark || l.mark === ' ');
  // Often one more space keeps the marks apart from the text; it belongs to neither.
  const apart = kept.every((l) => l.text === '' || l.text[0] === ' ');
  const all = lines.filter((l) => l.mark !== '@' && l.text !== '');
  const cut = apart && all.every((l) => l.text[0] === ' ') ? shared(all) : 0;
  return kept.map((l) => l.text.slice(cut)).join('\n');
}

const shared = (lines: DiffLine[]): number =>
  Math.min(...lines.map((l) => l.text.length - l.text.trimStart().length));

// A line of a change laid out side by side: what was there on the left, what is there now on the right.
export type DiffRow = { left?: DiffLine; right?: DiffLine };

// sideBySide puts what was taken away next to what came in its place; lines that stay, and notes, are on both sides.
export function sideBySide(lines: DiffLine[]): DiffRow[] {
  const rows: DiffRow[] = [];
  let gone: DiffLine[] = [];
  let come: DiffLine[] = [];
  const flush = () => {
    for (let i = 0; i < Math.max(gone.length, come.length); i++)
      rows.push({ left: gone[i], right: come[i] });
    gone = [];
    come = [];
  };
  for (const l of lines) {
    if (l.mark === '-') gone.push(l);
    else if (l.mark === '+') come.push(l);
    else {
      flush();
      rows.push({ left: l, right: l });
    }
  }
  flush();
  return rows;
}

// How changes are shown on this device: in one column, or before and after next to each other.
export type DiffView = 'one' | 'two';

export const asDiffView = (stored: unknown): DiffView =>
  stored === 'two' ? 'two' : 'one';

export const otherView = (v: DiffView): DiffView =>
  v === 'one' ? 'two' : 'one';

// What the button that changes it says.
export const viewSwitch: Record<DiffView, string> = {
  one: '左右分开',
  two: '合在一起',
};
