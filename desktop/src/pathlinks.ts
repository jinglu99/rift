import type { DirListing } from '../../shared/types';
import { projectImagePath } from './mdimage';

// A place in the project an agent reply points at (decision 0067).
export type PathRef = { rel: string; dir: boolean; line?: number };

// An extension is 1–10 letters or digits with at least one letter, so v1.2 is not a file.
const ext = /\.(?=[A-Za-z0-9]{1,10}$)[A-Za-z0-9]*[A-Za-z][A-Za-z0-9]*$/;

// pathRef reads a link target, inline code or word as a project path, or null. Plain words need a
// "/" or an extension; ~/, URLs and anything outside the workdir are not paths.
export function pathRef(raw: string, workdir: string): PathRef | null {
  let s = raw.trim();
  if (!s || /\s/.test(s) || s.startsWith('~') || s.startsWith('//'))
    return null;
  if (/^file:\/\//i.test(s)) s = s.slice('file://'.length);
  else if (
    /^[a-z][a-z0-9+.-]*:\/\//i.test(s) ||
    /^(mailto|javascript|data):/i.test(s)
  )
    return null;
  let line: number | undefined;
  const m = /(?:#L(\d+)(?:-L?\d+)?|:(\d+)(?::\d+)?)$/.exec(s);
  if (m) {
    line = Number(m[1] ?? m[2]);
    s = s.slice(0, m.index);
  }
  const dir = s.endsWith('/');
  const base = s.replace(/\/+$/, '').split('/').pop() ?? '';
  if (!base || base === '.' || base === '..') return null;
  if (!s.includes('/') && !ext.test(base)) return null;
  const rel = projectImagePath(s, workdir);
  if (!rel) return null;
  return { rel, dir, line: line && line > 0 ? line : undefined };
}

const wordRe = /[^\s，。；：、！？（）()【】「」『』《》<>"'`|*[\]{}]+/g;

// findPaths returns the [start, end) spans of words in plain text that read as project paths.
export function findPaths(
  text: string,
  workdir: string,
): Array<[number, number]> {
  const out: Array<[number, number]> = [];
  for (const m of text.matchAll(wordRe)) {
    const lead = /^[,;!?]*/.exec(m[0])?.[0].length ?? 0;
    const start = m.index + lead;
    const word = m[0].slice(lead).replace(/[.,;:!?]+$/, '');
    if (!word || word.includes('://') || word.includes('@')) continue;
    if (pathRef(word, workdir)) out.push([start, start + word.length]);
  }
  return out;
}

// Just enough of mdast for the plugin; remark hands it the full tree.
type MdNode = {
  type: string;
  value?: string;
  url?: string;
  alt?: string;
  title?: string;
  data?: { hProperties?: Record<string, string> };
  children?: MdNode[];
};

// previewTitle marks an image the reply did not show itself but only mentioned (decision 0079).
export const previewTitle = 'rift:preview';

const previewExt = /\.(png|jpe?g|gif|webp|svg)$/i;

// previewRel gives the project image a link points at, or '' for anything else.
function previewRel(url: string, workdir: string): string {
  const ref = pathRef(url, workdir);
  return ref && !ref.dir && !ref.line && previewExt.test(ref.rel)
    ? ref.rel
    : '';
}

function collect(
  node: MdNode,
  workdir: string,
  links: string[],
  shown: Set<string>,
) {
  if (node.type === 'link' && node.url) {
    const rel = previewRel(node.url, workdir);
    if (rel) links.push(rel);
  }
  if (node.type === 'image' && node.url) {
    const ref = pathRef(node.url, workdir);
    if (ref) shown.add(ref.rel);
  }
  for (const c of node.children ?? []) collect(c, workdir, links, shown);
}

const previewAfter = new Set(['paragraph', 'heading', 'table']);

// addPreviews puts each project image a reply mentions after the block that mentions it, once.
function addPreviews(tree: MdNode, workdir: string) {
  const mentioned = new Map<MdNode, string[]>();
  const shown = new Set<string>();
  const walk = (node: MdNode) => {
    for (const c of node.children ?? []) {
      if (previewAfter.has(c.type)) {
        const links: string[] = [];
        collect(c, workdir, links, shown);
        mentioned.set(c, links);
      } else walk(c);
    }
  };
  walk(tree);
  const done = new Set(shown);
  const insert = (node: MdNode) => {
    if (!node.children) return;
    const next: MdNode[] = [];
    for (const c of node.children) {
      next.push(c);
      const links = mentioned.get(c);
      if (!links) {
        insert(c);
        continue;
      }
      for (const rel of links) {
        if (done.has(rel)) continue;
        done.add(rel);
        next.push({
          type: 'paragraph',
          data: { hProperties: { className: 'md-preview' } },
          children: [
            { type: 'image', url: rel, alt: rel, title: previewTitle },
          ],
        });
      }
    }
    node.children = next;
  };
  insert(tree);
}

const opaque = new Set([
  'link',
  'linkReference',
  'definition',
  'code',
  'html',
  'image',
  'imageReference',
]);

// remarkPathLinks turns project paths in plain text and inline code into links; the link renderer
// decides whether each one exists and can be clicked.
export function remarkPathLinks(workdir: string) {
  const visit = (node: MdNode) => {
    if (!node.children || opaque.has(node.type)) return;
    const next: MdNode[] = [];
    for (const c of node.children) {
      if (c.type === 'inlineCode' && c.value && pathRef(c.value, workdir)) {
        next.push({ type: 'link', url: c.value, children: [c] });
      } else if (c.type === 'text' && c.value) {
        let at = 0;
        for (const [s, e] of findPaths(c.value, workdir)) {
          if (s > at) next.push({ type: 'text', value: c.value.slice(at, s) });
          const word = c.value.slice(s, e);
          next.push({
            type: 'link',
            url: word,
            children: [{ type: 'text', value: word }],
          });
          at = e;
        }
        if (at === 0) next.push(c);
        else if (at < c.value.length)
          next.push({ type: 'text', value: c.value.slice(at) });
      } else {
        visit(c);
        next.push(c);
      }
    }
    node.children = next;
  };
  return () => (tree: MdNode) => {
    visit(tree);
    addPreviews(tree, workdir);
  };
}

export type Kind = 'file' | 'dir';

export type ExistsLoader = {
  peek(rel: string): Kind | null | undefined;
  // check looks again for a missing path when its result is older than gen, which grows as the agent changes files.
  check(rel: string, gen?: number): Promise<Kind | null>;
};

const parentOf = (rel: string) => {
  const i = rel.lastIndexOf('/');
  return i < 0 ? '' : rel.slice(0, i);
};

// existsLoader lists each parent folder at most once per generation to tell whether a path exists and what it is.
export function existsLoader(
  list: (rel: string) => Promise<DirListing | null>,
): ExistsLoader {
  type Names = Map<string, Kind> | null;
  const dirs = new Map<string, { p: Promise<Names>; gen: number }>();
  const done = new Map<string, { kind: Kind | null; gen: number }>();
  const listing = (rel: string, gen: number) => {
    let d = dirs.get(rel);
    if (!d || d.gen < gen) {
      const p = list(rel)
        .then((l) => {
          if (!l) return null;
          const m = new Map<string, Kind>();
          for (const e of l.entries) {
            if (e.kind === 'file' || e.kind === 'dir') m.set(e.name, e.kind);
          }
          return m;
        })
        .catch(() => null);
      d = { p, gen };
      dirs.set(rel, d);
    }
    return d.p;
  };
  return {
    peek: (rel) => done.get(rel)?.kind,
    async check(rel, gen = 0) {
      const known = done.get(rel);
      if (known && (known.kind || known.gen >= gen)) return known.kind;
      const m = await listing(parentOf(rel), gen);
      const kind = m?.get(rel.slice(rel.lastIndexOf('/') + 1)) ?? null;
      const newer = done.get(rel);
      if (newer && newer.gen > gen) return newer.kind;
      done.set(rel, { kind, gen });
      return kind;
    },
  };
}
