import { describe, expect, it } from 'vitest';
import { externalUrl, remarkTrimAddresses } from './links';

type Node = {
  type: string;
  value?: string;
  url?: string;
  title?: string | null;
  lang?: string;
  children?: Node[];
};
const text = (value: string): Node => ({ type: 'text', value });
const bare = (url: string): Node => ({
  type: 'link',
  url,
  children: [text(url)],
});

describe('remarkTrimAddresses', () => {
  const run = (children: Node[]) => {
    const tree: Node = { type: 'root', children };
    remarkTrimAddresses()(tree as never);
    return tree.children;
  };

  it('ends a bare address at Chinese punctuation and keeps the rest of the sentence as text', () => {
    expect(run([text('见 '), bare('https://a.dev/x。还有')])).toEqual([
      text('见 '),
      bare('https://a.dev/x'),
      text('。还有'),
    ]);
    expect(run([bare('https://a.dev/x）后面')])).toEqual([
      bare('https://a.dev/x'),
      text('）后面'),
    ]);
  });

  it('links the addresses GFM took for part of the one before, trimmed like any other', () => {
    expect(
      run([bare('https://a.dev/x（https://b.dev/y，https://c.dev/z.')]),
    ).toEqual([
      bare('https://a.dev/x'),
      text('（'),
      bare('https://b.dev/y'),
      text('，'),
      bare('https://c.dev/z'),
      text('.'),
    ]);
  });

  it('leaves an address that ends cleanly, brackets inside it and links that were written out', () => {
    const clean = [
      bare('https://a.dev/x?q=1'),
      bare('https://a.dev/a_(b)'),
      bare('https://a.dev/文档'),
    ];
    expect(run(clean)).toEqual(clean);
    const written: Node = {
      type: 'link',
      url: 'https://a.dev/x，请看',
      children: [text('文档')],
    };
    const titled: Node = {
      type: 'link',
      url: 'https://a.dev/x，请看',
      title: '写出来的',
      children: [text('https://a.dev/x，请看')],
    };
    const nested: Node = {
      type: 'link',
      url: 'https://a.dev/x',
      children: [text('前'), bare('https://b.dev/y，后'), text('尾')],
    };
    expect(run([written, titled, nested])).toEqual([
      written,
      titled,
      {
        ...nested,
        children: [
          text('前'),
          bare('https://b.dev/y'),
          text('，后'),
          text('尾'),
        ],
      },
    ]);
  });

  it('looks inside quotes and lists and does not touch code', () => {
    const quote: Node = {
      type: 'blockquote',
      children: [
        {
          type: 'paragraph',
          children: [text('见 '), bare('https://a.dev/x。')],
        },
      ],
    };
    expect(run([quote])).toEqual([
      {
        ...quote,
        children: [
          {
            type: 'paragraph',
            children: [text('见 '), bare('https://a.dev/x'), text('。')],
          },
        ],
      },
    ]);
    const code: Node = {
      type: 'code',
      value: '见 https://a.dev/x。',
      lang: 'text',
    };
    expect(run([code])).toEqual([code]);
  });
});

describe('externalUrl', () => {
  it.each([
    ['https://example.com/a?b=1', 'https://example.com/a?b=1'],
    ['http://127.0.0.1:8080', 'http://127.0.0.1:8080/'],
    ['javascript:alert(1)', null],
    ['file:///etc/passwd', null],
    ['mailto:a@b.c', null],
    ['/relative', null],
    ['', null],
    [42, null],
  ])('%s', (href, want) => {
    expect(externalUrl(href)).toBe(want);
  });
});
