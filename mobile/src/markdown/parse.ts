import type { PathRef } from '@shared/pathlinks';

// A small Markdown reader for agent replies. The app may add only one dependency (decision 0059),
// so this covers what agents write: headings, lists, quotes, code, tables and inline formatting.

export type Inline =
  | { kind: 'text'; text: string }
  | { kind: 'br' }
  | { kind: 'code'; text: string }
  | { kind: 'strong' | 'em' | 'del'; children: Inline[] }
  // url is null when the address, as written in raw, is not a web page; the text then shows as plain text.
  | { kind: 'link'; url: string | null; raw: string; children: Inline[] }
  // An image has a block of its own but in a heading or a table, where only its text shows.
  | { kind: 'image'; url: string; alt: string }
  // A place in the project; only withPaths makes these.
  | { kind: 'path'; ref: PathRef; children: Inline[] };

export type Block =
  | { kind: 'heading'; level: number; text: Inline[] }
  | { kind: 'para'; text: Inline[] }
  | { kind: 'code'; lang: string; text: string }
  | { kind: 'hr' }
  // mentioned: the reply only named it, so it shows when it is there and says nothing when not.
  | { kind: 'image'; url: string; alt: string; mentioned?: true }
  | { kind: 'quote'; blocks: Block[] }
  | { kind: 'list'; ordered: boolean; start: number; items: Block[][] }
  | { kind: 'table'; head: Inline[][]; rows: Inline[][][] };

// Only web pages open from a reply; anything else (file:, javascript:, app links) stays text.
export function safeUrl(raw: string): string | null {
  const url = raw.trim();
  return /^https?:\/\/\S+$/i.test(url) ? url : null;
}

const fence = /^ {0,3}(```|~~~)\s*([\w+-]*)/;
const heading = /^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$/;
const rule = /^ {0,3}([-*_])(\s*\1){2,}\s*$/;
const bullet = /^( *)([-*+]|(\d{1,9})[.)])\s+(.*)$/;
const quote = /^ {0,3}> ?(.*)$/;
const tableSep = /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/;

const isTableRow = (line: string) => line.includes('|');

function cells(line: string): string[] {
  let s = line.trim();
  if (s.startsWith('|')) s = s.slice(1);
  if (s.endsWith('|') && !s.endsWith('\\|')) s = s.slice(0, -1);
  return s.split(/(?<!\\)\|/).map((c) => c.trim().replace(/\\\|/g, '|'));
}

// starts says whether a line begins a block other than a paragraph, which ends the paragraph.
function starts(line: string, next: string | undefined): boolean {
  return (
    fence.test(line) ||
    heading.test(line) ||
    rule.test(line) ||
    bullet.test(line) ||
    quote.test(line) ||
    (isTableRow(line) && next !== undefined && tableSep.test(next))
  );
}

export function parse(src: string): Block[] {
  return blocks(src.replace(/\r\n?/g, '\n').split('\n'));
}

function blocks(lines: string[]): Block[] {
  const out: Block[] = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) {
      i++;
      continue;
    }
    const f = fence.exec(line);
    if (f) {
      const body: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trimStart().startsWith(f[1]))
        body.push(lines[i++]);
      i++;
      out.push({ kind: 'code', lang: f[2], text: body.join('\n') });
      continue;
    }
    const h = heading.exec(line);
    if (h) {
      out.push({ kind: 'heading', level: h[1].length, text: inline(h[2]) });
      i++;
      continue;
    }
    if (rule.test(line)) {
      out.push({ kind: 'hr' });
      i++;
      continue;
    }
    if (quote.test(line)) {
      const body: string[] = [];
      while (i < lines.length && quote.test(lines[i]))
        body.push(quote.exec(lines[i++])![1]);
      out.push({ kind: 'quote', blocks: blocks(body) });
      continue;
    }
    if (
      isTableRow(line) &&
      i + 1 < lines.length &&
      tableSep.test(lines[i + 1])
    ) {
      const head = cells(line);
      i += 2;
      const rows: Inline[][][] = [];
      while (i < lines.length && lines[i].trim() && isTableRow(lines[i])) {
        const r = cells(lines[i++]);
        rows.push(head.map((_, j) => (r[j] ? inline(r[j]) : [])));
      }
      out.push({ kind: 'table', head: head.map(inline), rows });
      continue;
    }
    const b = bullet.exec(line);
    if (b) {
      const [list, next] = readList(lines, i, b[1].length);
      out.push(list);
      i = next;
      continue;
    }
    const para: string[] = [];
    while (
      i < lines.length &&
      lines[i].trim() &&
      (para.length === 0 || !starts(lines[i], lines[i + 1]))
    )
      para.push(lines[i++].trim());
    out.push(...paragraph(joinLines(para)));
  }
  return out;
}

// paragraph gives the images in a paragraph blocks of their own.
function paragraph(nodes: Inline[]): Block[] {
  const out: Block[] = [];
  let text: Inline[] = [];
  const flush = () => {
    while (text[0]?.kind === 'br') text.shift();
    while (text[text.length - 1]?.kind === 'br') text.pop();
    const empty = text.every((n) => n.kind === 'text' && !n.text.trim());
    if (!empty) out.push({ kind: 'para', text });
    text = [];
  };
  for (const n of nodes) {
    if (n.kind !== 'image') {
      text.push(n);
      continue;
    }
    flush();
    out.push(n);
  }
  flush();
  return out;
}

// readList reads the list starting at lines[i]; deeper-indented lines belong to the current item.
function readList(lines: string[], i: number, indent: number): [Block, number] {
  const first = bullet.exec(lines[i])!;
  const ordered = first[3] !== undefined;
  const items: Block[][] = [];
  let item: string[] | null = null;
  const flush = () => {
    if (item) items.push(blocks(item));
  };
  while (i < lines.length) {
    const line = lines[i];
    const b = bullet.exec(line);
    if (b && b[1].length <= indent + 1 && (b[3] !== undefined) === ordered) {
      flush();
      item = [b[4]];
      i++;
      continue;
    }
    if (!line.trim()) {
      // A blank line ends the list unless the next line still belongs to it.
      const next = lines[i + 1];
      if (next === undefined || !/^\s/.test(next)) break;
      item?.push('');
      i++;
      continue;
    }
    const lead = line.length - line.trimStart().length;
    if (lead > indent) {
      item?.push(line.slice(Math.min(lead, indent + 2)));
      i++;
      continue;
    }
    // A lazy continuation of the item's text, unless it starts something else.
    if (item && !starts(line, lines[i + 1])) {
      item.push(line.trim());
      i++;
      continue;
    }
    break;
  }
  flush();
  return [
    { kind: 'list', ordered, start: ordered ? Number(first[3]) : 1, items },
    i,
  ];
}

function joinLines(lines: string[]): Inline[] {
  const out: Inline[] = [];
  lines.forEach((l, j) => {
    if (j > 0) out.push({ kind: 'br' });
    out.push(...inline(l));
  });
  return merge(out);
}

const pairs: [string, 'strong' | 'em' | 'del'][] = [
  ['**', 'strong'],
  ['__', 'strong'],
  ['~~', 'del'],
  ['*', 'em'],
  ['_', 'em'],
];

// A bare address lasts until whitespace or punctuation, Chinese punctuation included, since agents
// write Chinese sentences without a space after the address. An address may also follow Chinese text.
const bareAddress = /^https?:\/\/[^\s<>\u3000-\u303f\uff01-\uff65]+/i;
const inAddress = /[\w/.#-]/;
const count = (s: string, c: string) => s.split(c).length - 1;

// trimAddress drops what closes the sentence or the bracket around the address rather than being its last character.
function trimAddress(url: string): string {
  for (;;) {
    const last = url[url.length - 1];
    const unmatched = last === ')' && count(url, ')') > count(url, '(');
    if (!last || (!/[.,;:!?]/.test(last) && !unmatched)) return url;
    url = url.slice(0, -1);
  }
}

export function inline(src: string): Inline[] {
  const out: Inline[] = [];
  let text = '';
  const push = (n: Inline) => {
    if (text) out.push({ kind: 'text', text });
    text = '';
    out.push(n);
  };
  let i = 0;
  scan: while (i < src.length) {
    const ch = src[i];
    if (
      ch === '\\' &&
      i + 1 < src.length &&
      /[\\`*_~[\]()#|>!-]/.test(src[i + 1])
    ) {
      text += src[i + 1];
      i += 2;
      continue;
    }
    if (ch === '`') {
      const run = /^`+/.exec(src.slice(i))![0];
      const end = src.indexOf(run, i + run.length);
      if (end > 0) {
        push({ kind: 'code', text: src.slice(i + run.length, end).trim() });
        i = end + run.length;
        continue;
      }
    }
    if (ch === '!' && src[i + 1] === '[') {
      const l = link(src, i + 1);
      if (l) {
        push({ kind: 'image', url: l.url, alt: l.label });
        i = l.end;
        continue;
      }
    }
    if (ch === '[') {
      const l = link(src, i);
      if (l) {
        push({
          kind: 'link',
          url: safeUrl(l.url),
          raw: l.url,
          children: inline(l.label),
        });
        i = l.end;
        continue;
      }
    }
    for (const [mark, kind] of pairs) {
      if (!src.startsWith(mark, i)) continue;
      const after = src[i + mark.length];
      if (!after || /\s/.test(after)) continue;
      // Underscores inside a word, like snake_case, are not emphasis.
      if (mark[0] === '_' && i > 0 && /\w/.test(src[i - 1])) continue;
      let end = src.indexOf(mark, i + mark.length + 1);
      while (
        end > 0 &&
        (/\s/.test(src[end - 1]) || (mark === '*' && src[end + 1] === '*'))
      )
        end = src.indexOf(mark, end + 1);
      if (end < 0) continue;
      push({ kind, children: inline(src.slice(i + mark.length, end)) });
      i = end + mark.length;
      continue scan;
    }
    if (
      bareAddress.test(src.slice(i)) &&
      (i === 0 || !inAddress.test(src[i - 1]))
    ) {
      const url = trimAddress(bareAddress.exec(src.slice(i))![0]);
      push({
        kind: 'link',
        url,
        raw: url,
        children: [{ kind: 'text', text: url }],
      });
      i += url.length;
      continue;
    }
    text += ch;
    i++;
  }
  if (text) out.push({ kind: 'text', text });
  return merge(out);
}

function link(
  src: string,
  i: number,
): { label: string; url: string; end: number } | null {
  let depth = 0;
  let j = i;
  for (; j < src.length; j++) {
    if (src[j] === '[') depth++;
    else if (src[j] === ']' && --depth === 0) break;
  }
  if (j >= src.length || src[j + 1] !== '(') return null;
  const close = src.indexOf(')', j + 2);
  if (close < 0) return null;
  const url =
    src
      .slice(j + 2, close)
      .trim()
      .split(/\s+/)[0] ?? '';
  return { label: src.slice(i + 1, j), url, end: close + 1 };
}

function merge(list: Inline[]): Inline[] {
  const out: Inline[] = [];
  for (const n of list) {
    const last = out[out.length - 1];
    if (n.kind === 'text' && last?.kind === 'text') last.text += n.text;
    else out.push(n.kind === 'text' ? { ...n } : n);
  }
  return out;
}
