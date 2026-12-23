import { inline, parse, safeUrl } from './parse';

describe('parse blocks', () => {
  it('reads headings, paragraphs and rules', () => {
    expect(parse('# 标题\n\n第一行\n第二行\n\n---\n### 小标题')).toEqual([
      { kind: 'heading', level: 1, text: [{ kind: 'text', text: '标题' }] },
      {
        kind: 'para',
        text: [
          { kind: 'text', text: '第一行' },
          { kind: 'br' },
          { kind: 'text', text: '第二行' },
        ],
      },
      { kind: 'hr' },
      { kind: 'heading', level: 3, text: [{ kind: 'text', text: '小标题' }] },
    ]);
  });

  it('keeps fenced code verbatim, even when unclosed', () => {
    expect(parse('```go\nfunc a() {\n  **x**\n}\n```\n后面')).toEqual([
      { kind: 'code', lang: 'go', text: 'func a() {\n  **x**\n}' },
      { kind: 'para', text: [{ kind: 'text', text: '后面' }] },
    ]);
    expect(parse('```\n没有结束')).toEqual([
      { kind: 'code', lang: '', text: '没有结束' },
    ]);
  });

  it('reads lists with a nested level', () => {
    const [list] = parse('- 一\n  - 一点一\n- 二\n\n3. 三\n4. 四');
    expect(list).toEqual({
      kind: 'list',
      ordered: false,
      start: 1,
      items: [
        [
          { kind: 'para', text: [{ kind: 'text', text: '一' }] },
          {
            kind: 'list',
            ordered: false,
            start: 1,
            items: [
              [{ kind: 'para', text: [{ kind: 'text', text: '一点一' }] }],
            ],
          },
        ],
        [{ kind: 'para', text: [{ kind: 'text', text: '二' }] }],
      ],
    });
    expect(parse('3. 三\n4. 四')[0]).toMatchObject({
      kind: 'list',
      ordered: true,
      start: 3,
    });
  });

  it('keeps continuation lines with their list item and ends the list at a new block', () => {
    const item = (...lines: string[]) => [
      {
        kind: 'para',
        text: lines.flatMap((l, i) =>
          i
            ? [{ kind: 'br' as const }, { kind: 'text' as const, text: l }]
            : [{ kind: 'text' as const, text: l }],
        ),
      },
    ];
    // Indented, lazy, and after a blank line with indentation: all still the first item's.
    expect(parse('- 一行\n  接着写\n- 二')[0]).toEqual({
      kind: 'list',
      ordered: false,
      start: 1,
      items: [item('一行', '接着写'), item('二')],
    });
    expect(parse('- 一行\n接着写\n- 二')[0]).toEqual(
      parse('- 一行\n  接着写\n- 二')[0],
    );
    expect(parse('- 一\n\n  另一段\n- 二')[0]).toEqual({
      kind: 'list',
      ordered: false,
      start: 1,
      items: [item('一').concat(item('另一段')), item('二')],
    });
    // A heading or an unindented paragraph after a blank line is not the item's.
    const [list, after] = parse('- 一\n\n# 标题');
    expect(list).toEqual({
      kind: 'list',
      ordered: false,
      start: 1,
      items: [item('一')],
    });
    expect(after).toMatchObject({ kind: 'heading', level: 1 });
    expect(parse('- 一\n\n段落')).toHaveLength(2);
    expect(parse('1. 一\n2) 二')[0]).toMatchObject({
      kind: 'list',
      ordered: true,
      start: 1,
    });
  });

  it('reads quotes', () => {
    expect(parse('> 引用\n> 第二行')).toEqual([
      {
        kind: 'quote',
        blocks: [
          {
            kind: 'para',
            text: [
              { kind: 'text', text: '引用' },
              { kind: 'br' },
              { kind: 'text', text: '第二行' },
            ],
          },
        ],
      },
    ]);
  });

  it('reads tables and pads short rows', () => {
    expect(parse('| 名称 | 数量 |\n|---|---:|\n| a | 1 |\n| b |')).toEqual([
      {
        kind: 'table',
        head: [
          [{ kind: 'text', text: '名称' }],
          [{ kind: 'text', text: '数量' }],
        ],
        rows: [
          [[{ kind: 'text', text: 'a' }], [{ kind: 'text', text: '1' }]],
          [[{ kind: 'text', text: 'b' }], []],
        ],
      },
    ]);
  });

  it('treats a pipe line without a separator as a paragraph', () => {
    expect(parse('a | b')[0].kind).toBe('para');
  });

  it('shows raw HTML as text', () => {
    expect(parse('<script>alert(1)</script>')).toEqual([
      {
        kind: 'para',
        text: [{ kind: 'text', text: '<script>alert(1)</script>' }],
      },
    ]);
  });
});

describe('inline', () => {
  it('reads emphasis, code and strike', () => {
    expect(inline('a **粗** *斜* `x*y` ~~删~~')).toEqual([
      { kind: 'text', text: 'a ' },
      { kind: 'strong', children: [{ kind: 'text', text: '粗' }] },
      { kind: 'text', text: ' ' },
      { kind: 'em', children: [{ kind: 'text', text: '斜' }] },
      { kind: 'text', text: ' ' },
      { kind: 'code', text: 'x*y' },
      { kind: 'text', text: ' ' },
      { kind: 'del', children: [{ kind: 'text', text: '删' }] },
    ]);
  });

  it('ends a bare address in Chinese text where the address ends', () => {
    const link = (url: string) => ({
      kind: 'link',
      url,
      raw: url,
      children: [{ kind: 'text', text: url }],
    });
    expect(inline('见 https://a.dev/x。还有')).toEqual([
      { kind: 'text', text: '见 ' },
      link('https://a.dev/x'),
      { kind: 'text', text: '。还有' },
    ]);
    expect(inline('（https://a.dev）地址：https://a.dev/x，请看')).toEqual([
      { kind: 'text', text: '（' },
      link('https://a.dev'),
      { kind: 'text', text: '）地址：' },
      link('https://a.dev/x'),
      { kind: 'text', text: '，请看' },
    ]);
    expect(inline('见 https://a.dev/x. 还有（路径xhttps://a.dev）')).toEqual([
      { kind: 'text', text: '见 ' },
      link('https://a.dev/x'),
      { kind: 'text', text: '. 还有（路径xhttps://a.dev）' },
    ]);
    expect(inline('文档https://a.dev/x')).toEqual([
      { kind: 'text', text: '文档' },
      link('https://a.dev/x'),
    ]);
    // A closing bracket that nothing opened is not part of the address; brackets inside it stay.
    expect(inline('https://a.dev/a_(b)）')).toEqual([
      link('https://a.dev/a_(b)'),
      { kind: 'text', text: '）' },
    ]);
  });

  it('undoes backslash escapes and shows an address-like bracket without a close as text', () => {
    expect(inline('\\*不是强调\\* 和 \\`代码\\`')).toEqual([
      { kind: 'text', text: '*不是强调* 和 `代码`' },
    ]);
    expect(inline('[只有方括号] [没有右括号](x')).toEqual([
      { kind: 'text', text: '[只有方括号] [没有右括号](x' },
    ]);
  });

  it('leaves markers inside a word, after a space or closed after a space as they are', () => {
    expect(inline('snake_case_name 和 **粗 ** 后面')).toEqual([
      { kind: 'text', text: 'snake_case_name 和 ' },
      { kind: 'em', children: [{ kind: 'text', text: '*粗 *' }] },
      { kind: 'text', text: ' 后面' },
    ]);
  });

  it('leaves an unmatched marker as text', () => {
    expect(inline('2 * 3 = 6 **未闭合')).toEqual([
      { kind: 'text', text: '2 * 3 = 6 **未闭合' },
    ]);
  });

  it('reads links and images, keeping only web addresses', () => {
    expect(
      inline(
        '[文档](https://a.dev/x) [本地](file:///etc) ![图](https://a.dev/i.png)',
      ),
    ).toEqual([
      {
        kind: 'link',
        url: 'https://a.dev/x',
        raw: 'https://a.dev/x',
        children: [{ kind: 'text', text: '文档' }],
      },
      { kind: 'text', text: ' ' },
      {
        kind: 'link',
        url: null,
        raw: 'file:///etc',
        children: [{ kind: 'text', text: '本地' }],
      },
      { kind: 'text', text: ' ' },
      { kind: 'image', url: 'https://a.dev/i.png', alt: '图' },
    ]);
  });
});

it('safeUrl accepts only http and https', () => {
  expect(safeUrl('http://a.dev')).toBe('http://a.dev');
  expect(safeUrl(' https://a.dev/x ')).toBe('https://a.dev/x');
  expect(safeUrl('javascript:alert(1)')).toBeNull();
  expect(safeUrl('/relative')).toBeNull();
});
