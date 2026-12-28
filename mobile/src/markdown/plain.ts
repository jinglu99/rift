import type { Block, Inline } from './parse';

const words = (nodes: Inline[]): string =>
  nodes
    .map((n) => {
      switch (n.kind) {
        case 'br':
          return '\n';
        case 'text':
        case 'code':
          return n.text;
        case 'image':
          return n.alt;
        default:
          return words(n.children);
      }
    })
    .join('');

// plain is what blocks say, to be pasted elsewhere: as they read, without the marks they were written with, but with
// paragraphs, lists and code kept apart.
export const plain = (blocks: Block[]): string =>
  blocks.map(one).filter(Boolean).join('\n\n');

function one(b: Block): string {
  switch (b.kind) {
    case 'heading':
    case 'para':
      return words(b.text).trim();
    case 'code':
      return b.text;
    case 'image':
      return b.alt;
    case 'hr':
      return '';
    case 'quote':
      return plain(b.blocks);
    case 'list':
      return b.items
        .map((item, i) => {
          const mark = b.ordered ? `${b.start + i}. ` : '- ';
          return (
            mark + plain(item).replace(/\n+/g, `\n${' '.repeat(mark.length)}`)
          );
        })
        .join('\n');
    case 'table':
      return [b.head, ...b.rows]
        .map((row) => row.map((cell) => words(cell).trim()).join('\t'))
        .join('\n');
  }
}
