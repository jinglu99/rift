import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { describe, expect, it } from 'vitest';
import { quoteText } from './quotetext';

function says(md: string): string {
  const got: string[] = [];
  renderToStaticMarkup(
    createElement(ReactMarkdown, {
      remarkPlugins: [remarkGfm],
      children: md,
      components: {
        blockquote: ({ node, children }) => {
          got.push(quoteText(node!));
          return children;
        },
      },
    }),
  );
  return got[0];
}

describe('quoteText', () => {
  it('is what the quote says, without its marks', () => {
    expect(
      says('> 把 **rift** 更新到 `dev`，看[这里](https://a.dev)。\n> 第二行'),
    ).toBe('把 rift 更新到 dev，看这里。\n第二行');
    expect(says('> 一\n>\n> 二')).toBe('一\n\n二');
  });

  it('keeps lists, code, tables and quotes in it readable', () => {
    expect(says('> 先：\n>\n> 3. 甲\n> 4. 乙\n>    - 丙')).toBe(
      '先：\n\n3. 甲\n4. 乙\n   - 丙',
    );
    expect(says('> ```sh\n> a\n>\n>   b\n> ```')).toBe('a\n\n  b');
    expect(says('> 外\n>\n> > 里')).toBe('外\n\n里');
    expect(says('> | a | b |\n> |---|---|\n> | 1 | 2 |')).toBe('a\tb\n1\t2');
  });
});
