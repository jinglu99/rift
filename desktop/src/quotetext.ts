import type { ExtraProps } from 'react-markdown';

// A piece of an answer as react-markdown hands it to what draws it.
export type Element = NonNullable<ExtraProps['node']>;
type ElementContent = Element['children'][number];

const BLOCK =
  /^(p|h[1-6]|ul|ol|li|pre|blockquote|table|thead|tbody|tr|hr|div)$/;

const inline = (n: ElementContent): string => {
  if (n.type === 'text') return n.value;
  if (n.type !== 'element') return '';
  if (n.tagName === 'br') return '\n';
  if (n.tagName === 'img') return String(n.properties.alt ?? '');
  return n.children.map(inline).join('');
};

// quoteText is what a quote says, to be pasted elsewhere: as it reads, without the marks it was written with, but with
// its paragraphs, lists and code kept apart.
export function quoteText(el: Element): string {
  const out: string[] = [];
  let run = '';
  const flush = () => {
    if (run.trim()) out.push(run.trim());
    run = '';
  };
  for (const n of el.children) {
    if (n.type !== 'element' || !BLOCK.test(n.tagName)) {
      run += inline(n);
      continue;
    }
    flush();
    switch (n.tagName) {
      case 'ul':
      case 'ol': {
        let at = Number(n.properties.start ?? 1);
        const items = n.children
          .filter((x): x is Element => x.type === 'element')
          .map((li) => {
            const mark = n.tagName === 'ol' ? `${at++}. ` : '- ';
            const pad = ' '.repeat(mark.length);
            return mark + quoteText(li).replace(/\n+/g, `\n${pad}`);
          });
        out.push(items.join('\n'));
        break;
      }
      case 'pre':
        out.push(inline(n).replace(/\n$/, ''));
        break;
      case 'table':
      case 'thead':
      case 'tbody':
        out.push(rows(n).join('\n'));
        break;
      case 'hr':
        break;
      default: {
        const text = quoteText(n);
        if (text) out.push(text);
      }
    }
  }
  flush();
  return out.join('\n\n');
}

const rows = (el: Element): string[] =>
  el.children
    .filter((x): x is Element => x.type === 'element')
    .flatMap((x) =>
      x.tagName === 'tr'
        ? [
            x.children
              .filter((c) => c.type === 'element')
              .map((c) => inline(c).trim())
              .join('\t'),
          ]
        : rows(x),
    );
