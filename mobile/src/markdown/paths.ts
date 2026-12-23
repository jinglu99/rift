import { findPaths, type PathRef, pathRef } from '@shared/pathlinks';

import type { Block, Inline } from './parse';

const picture = /\.(png|jpe?g|gif|webp|svg)$/i;

// withPaths makes links of the project paths a reply names, and shows each image it only mentions under the block that
// does, once: what remarkPathLinks does on the desktop (decisions 0067 and 0079).
export function withPaths(doc: Block[], workdir: string): Block[] {
  const shown = new Set<string>();
  const note = (ref: PathRef | null) => ref && shown.add(ref.rel);
  each(doc, (b) => {
    if (b.kind === 'image') note(pathRef(b.url, workdir));
  });
  const spans = (nodes: Inline[], found: PathRef[]): Inline[] =>
    nodes.flatMap((n): Inline[] => {
      if (n.kind === 'text') {
        const out: Inline[] = [];
        let at = 0;
        for (const [s, e] of findPaths(n.text, workdir)) {
          const word = n.text.slice(s, e);
          const ref = pathRef(word, workdir)!;
          if (s > at) out.push({ kind: 'text', text: n.text.slice(at, s) });
          out.push({
            kind: 'path',
            ref,
            children: [{ kind: 'text', text: word }],
          });
          found.push(ref);
          at = e;
        }
        if (at < n.text.length)
          out.push({ kind: 'text', text: n.text.slice(at) });
        return out;
      }
      if (n.kind === 'code' || (n.kind === 'link' && !n.url)) {
        const ref = pathRef(n.kind === 'code' ? n.text : n.raw, workdir);
        if (!ref) return [n];
        found.push(ref);
        return [
          { kind: 'path', ref, children: n.kind === 'code' ? [n] : n.children },
        ];
      }
      if (n.kind === 'strong' || n.kind === 'em' || n.kind === 'del')
        return [{ ...n, children: spans(n.children, found) }];
      return [n];
    });
  const blocks = (list: Block[]): Block[] =>
    list.flatMap((b): Block[] => {
      const found: PathRef[] = [];
      let out: Block;
      switch (b.kind) {
        case 'para':
        case 'heading':
          out = { ...b, text: spans(b.text, found) };
          break;
        case 'table':
          out = {
            ...b,
            head: b.head.map((x) => spans(x, found)),
            rows: b.rows.map((r) => r.map((x) => spans(x, found))),
          };
          break;
        case 'quote':
          return [{ ...b, blocks: blocks(b.blocks) }];
        case 'list':
          return [{ ...b, items: b.items.map(blocks) }];
        default:
          return [b];
      }
      const images = found.filter(
        (r) => !r.dir && !r.line && picture.test(r.rel) && !shown.has(r.rel),
      );
      return [
        out,
        ...images.flatMap((r): Block[] => {
          if (shown.has(r.rel)) return [];
          shown.add(r.rel);
          return [{ kind: 'image', url: r.rel, alt: r.rel, mentioned: true }];
        }),
      ];
    });
  return blocks(doc);
}

function each(doc: Block[], fn: (b: Block) => void) {
  for (const b of doc) {
    fn(b);
    if (b.kind === 'quote') each(b.blocks, fn);
    if (b.kind === 'list') for (const item of b.items) each(item, fn);
  }
}
