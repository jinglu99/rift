import { parse } from './parse';
import { withPaths } from './paths';

const of = (text: string) => withPaths(parse(text), '/w/rift');

describe('withPaths', () => {
  it('makes links of paths in words, code and addresses, and leaves the rest', () => {
    const [b] = of(
      '改了 src/a.ts:12，见 `docs/` 和 [这里](/w/rift/b.go)，不是 v1.2',
    );
    expect(b.kind === 'para' && b.text).toEqual([
      { kind: 'text', text: '改了 ' },
      {
        kind: 'path',
        ref: { rel: 'src/a.ts', dir: false, line: 12 },
        children: [{ kind: 'text', text: 'src/a.ts:12' }],
      },
      { kind: 'text', text: '，见 ' },
      {
        kind: 'path',
        ref: { rel: 'docs', dir: true, line: undefined },
        children: [{ kind: 'code', text: 'docs/' }],
      },
      { kind: 'text', text: ' 和 ' },
      {
        kind: 'path',
        ref: { rel: 'b.go', dir: false, line: undefined },
        children: [{ kind: 'text', text: '这里' }],
      },
      { kind: 'text', text: '，不是 v1.2' },
    ]);
  });

  it('leaves web pages and what is outside of the project alone', () => {
    const text = 'https://a.dev/x.ts 和 /etc/passwd.txt 和 ~/a.ts';
    expect(of(text)).toEqual(parse(text));
  });

  it('shows an image that is only named once, after where it is named', () => {
    const kinds = of(
      '![a](a.png)\n\n- 见 b.png\n- 又是 `b.png`、a.png\n\n> c.png，另见 d.png:3',
    ).map((b) =>
      b.kind === 'list'
        ? b.items.map((i) =>
            i.map((x) => (x.kind === 'image' ? x.url : x.kind)),
          )
        : b.kind === 'quote'
          ? b.blocks.map((x) => (x.kind === 'image' ? x.url : x.kind))
          : b.kind,
    );
    expect(kinds).toEqual([
      'image',
      [['para', 'b.png'], ['para']],
      ['para', 'c.png'],
    ]);
  });
});
