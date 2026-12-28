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

// diffAfter is what the changed part says once the change is made.
export function diffAfter(lines: DiffLine[]): string {
  const kept = lines.filter((l) => l.mark === '+' || l.mark === ' ');
  // Often one more space keeps the marks apart from the text; it belongs to neither.
  const apart = kept.every((l) => l.text === '' || l.text[0] === ' ');
  const all = lines.filter((l) => l.mark !== '@' && l.text !== '');
  const cut = apart && all.every((l) => l.text[0] === ' ') ? shared(all) : 0;
  return kept.map((l) => l.text.slice(cut)).join('\n');
}

const shared = (lines: DiffLine[]): number =>
  Math.min(...lines.map((l) => l.text.length - l.text.trimStart().length));
