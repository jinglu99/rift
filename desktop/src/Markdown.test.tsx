import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import { DiffViews } from './diffview';
import { Markdown, MdImages, MdLink, MdLinks } from './Markdown';
import type { ImageLoader } from '../../shared/mdimage';
import type { ExistsLoader } from '../../shared/pathlinks';

const html = (text: string) =>
  renderToStaticMarkup(<Markdown text={text} open={() => {}} />);

describe('Markdown', () => {
  it('renders headings, lists, emphasis and code', () => {
    const out = html(
      '## 结果\n\n- **vet** 通过\n- 运行 `go test`\n\n```go\nfunc main() {}\n```',
    );
    expect(out).toContain('<h2>结果</h2>');
    expect(out).toContain('<li><strong>vet</strong> 通过</li>');
    expect(out).toContain('<code>go test</code>');
    expect(out).toContain('<pre><code class="language-go">func main() {}');
  });

  it('reads emphasis that touches Chinese text and punctuation', () => {
    expect(html('提交。**要不要我接着修这两处？**我会先查')).toContain(
      '提交。<strong>要不要我接着修这两处？</strong>我会先查',
    );
    expect(html('请看**“说明”**这一节')).toContain(
      '请看<strong>“说明”</strong>这一节',
    );
    expect(html('这是*重点。*然后')).toContain('这是<em>重点。</em>然后');
    // Marks with a space inside, and English text, follow the usual rules.
    expect(html('结果 ** 不是加粗。** 后面')).not.toContain('<strong>');
    expect(html('a**"b"**c')).not.toContain('<strong>');
  });

  it('ends a bare address in Chinese text where the address ends', () => {
    const out = html(
      '见 https://a.dev/x。还有（https://a.dev）和 https://a.dev/x，请看；地址 https://a.dev/a_(b)。',
    );
    expect(out).toContain(
      '<a href="https://a.dev/x" title="https://a.dev/x">https://a.dev/x</a>。还有',
    );
    expect(out).toContain('。还有（<a href="https://a.dev/"');
    expect(out).toContain('>https://a.dev</a>）');
    expect(out).toContain('>https://a.dev/x</a>，请看');
    expect(out).toContain(
      'href="https://a.dev/a_(b)" title="https://a.dev/a_(b)"',
    );
    // An address written as a Markdown link keeps exactly what was written.
    const written = html('[文档](https://a.dev/x，请看)');
    expect(written).toContain('href="https://a.dev/x');
    expect(written).toContain('>文档</a>');
  });

  it('has a button to copy code and quotes, once each', () => {
    const out = html('```sh\nls\n```\n\n> 引用\n>\n> > 里面的\n\n正文 `x`');
    expect(out.match(/aria-label="复制代码"/g)).toHaveLength(1);
    // What a quote quotes in turn goes along with it.
    expect(out.match(/aria-label="复制引用"/g)).toHaveLength(1);
    expect(html('正文 `x`')).not.toContain('<button');
    // Nothing there yet while the answer is still being written.
    expect(html('```sh')).not.toContain('<button');
  });

  it('shows what a change takes away and adds, and copies what it comes to', () => {
    const out = html('```diff\n a\n-b\n+c\n```');
    expect(out).toContain('<span class="d-del"><i>−</i>b\n</span>');
    expect(out).toContain('<span class="d-add"><i>+</i>c\n</span>');
    expect(out).toContain('复制改前的');
    expect(out).toContain('复制改后的');
    // Nothing was there before.
    expect(html('```diff\n+c\n```')).not.toContain('复制改前的');
    expect(html('```js\na - b\n```')).not.toContain('复制改后的');
  });

  it('shows a change side by side when that was chosen', () => {
    const out = renderToStaticMarkup(
      <DiffViews.Provider value={{ view: 'two', setView: () => {} }}>
        <Markdown text={'```diff\n a\n-b\n+c\n```\n\n```\nx\n```'} />
      </DiffViews.Provider>,
    );
    expect(out).toContain(
      '<span class="half d-del"><i>−</i><span>b</span></span><span class="half d-add"><i>+</i><span>c</span></span>',
    );
    expect(out.match(/合在一起/g)).toHaveLength(1);
    expect(html('```diff\n-b\n+c\n```')).toContain('左右分开');
  });

  it('renders tables', () => {
    const out = html('| a | b |\n|---|---|\n| 1 | 2 |');
    expect(out).toContain('<table>');
    expect(out).toContain('<td>1</td>');
  });

  it('drops raw HTML and does not load images', () => {
    const out = html(
      '<script>alert(1)</script><b>粗</b>\n\n![图](https://x/a.png)',
    );
    expect(out).not.toContain('<script');
    expect(out).not.toContain('<b>');
    expect(out).not.toContain('<img');
    expect(out).toContain('图');
  });

  it('keeps http links and turns other schemes into text', () => {
    const out = html('[文档](https://example.com/d) [坏](javascript:alert(1))');
    expect(out).toContain('href="https://example.com/d"');
    expect(out).not.toContain('javascript:');
    expect(out).toContain('坏');
  });
});

describe('Markdown images', () => {
  const url = 'data:image/png;base64,AAA=';
  const loader: ImageLoader = {
    peek: (rel) => (rel === 'out/a.png' ? url : undefined),
    load: async () => null,
  };
  const withImages = (text: string) =>
    renderToStaticMarkup(
      <MdImages.Provider value={{ workdir: '/w', loader }}>
        <Markdown text={text} open={() => {}} />
      </MdImages.Provider>,
    );

  it('shows project images that have been read', () => {
    for (const src of ['./out/a.png', '/w/out/a.png', 'file:///w/out/a.png']) {
      const out = withImages(`![效果](${src})`);
      expect(out).toContain(`<img class="md-img" src="${url}" alt="效果"`);
    }
  });

  it('shows the alt text for network images, outside paths and images not read yet', () => {
    for (const src of ['https://x/out/a.png', '/etc/a.png', 'out/b.png']) {
      const out = withImages(`![效果](${src})`);
      expect(out).not.toContain('<img');
      expect(out).toContain('效果');
    }
  });

  it('shows images the agent delivered from its own attachments', () => {
    const attachments: ImageLoader = {
      peek: (id) => (id === 'a_1' ? url : undefined),
      load: async () => null,
    };
    const render = (text: string, open?: () => void) =>
      renderToStaticMarkup(
        <MdImages.Provider
          value={{ workdir: '/w', loader, attachments, openAttachment: open }}
        >
          <Markdown text={text} open={() => {}} />
        </MdImages.Provider>,
      );
    expect(render('![图](rift-attachment://a_1)', () => {})).toContain(
      `<img class="md-img zoom" src="${url}" alt="图"`,
    );
    expect(render('![图](rift-attachment://a_1)')).toContain(
      `<img class="md-img" src="${url}"`,
    );
    for (const src of ['rift-attachment://a_2', 'rift-attachment://../x']) {
      expect(render(`![图](${src})`)).not.toContain('<img');
    }
    // A project loader never answers for an attachment address.
    expect(withImages('![图](rift-attachment://a_1)')).not.toContain('<img');
  });

  it('says why an image that was handed over cannot be seen', () => {
    const wrong: Record<string, string> = {
      a_1: '图在「书房」上，现在连不上那台设备',
      a_2: '',
    };
    const attachments: ImageLoader = {
      peek: (id) => (id in wrong ? null : undefined),
      load: async () => null,
      why: (id) => wrong[id],
    };
    const render = (text: string) =>
      renderToStaticMarkup(
        <MdImages.Provider value={{ workdir: '/w', loader, attachments }}>
          <Markdown text={text} open={() => {}} />
        </MdImages.Provider>,
      );
    expect(render('![首页](rift-attachment://a_1)')).toContain(
      '<span>首页（看不到这张图：图在「书房」上，现在连不上那台设备）</span>',
    );
    expect(render('![](rift-attachment://a_2)')).toContain(
      '<span>图片（看不到这张图）</span>',
    );
    // Not while it is on its way, and not for images of the project.
    expect(render('![首页](rift-attachment://a_3)')).not.toContain('看不到');
    expect(render('![首页](none.png)')).not.toContain('看不到');
  });

  it('keeps file links as text', () => {
    const out = withImages('[看](file:///w/out/a.png)');
    expect(out).not.toContain('href');
  });
});

describe('Markdown paths', () => {
  const kinds: Record<string, 'file' | 'dir'> = {
    'a/b.go': 'file',
    docs: 'dir',
    'c.ts': 'file',
  };
  const exists: ExistsLoader = {
    peek: (rel) => kinds[rel] ?? null,
    check: async (rel) => kinds[rel] ?? null,
  };
  const withLinks = (text: string) =>
    renderToStaticMarkup(
      <MdLinks.Provider
        value={{ workdir: '/w', exists, openPath: () => {}, openUrl: () => {} }}
      >
        <Markdown text={text} />
      </MdLinks.Provider>,
    );
  const links = (out: string) =>
    [...out.matchAll(/<a href="#" class="path-link"[^>]*>(.*?)<\/a>/g)].map(
      (m) => m[1],
    );

  it('links existing project paths from text, inline code and Markdown links', () => {
    const out = withLinks(
      '改了 a/b.go:3，见 `c.ts` 和 docs/。[入口](a/b.go) [绝对](file:///w/a/b.go#L2) [行](c.ts:9)',
    );
    expect(links(out)).toEqual([
      'a/b.go:3',
      '<code>c.ts</code>',
      'docs/',
      '入口',
      '绝对',
      '行',
    ]);
    expect(out).toContain('title="在文件浏览器里打开 a/b.go:3"');
    expect(out).toContain('title="在文件浏览器里展开 docs"');
  });

  it('leaves missing, outside and mismatched paths as text', () => {
    const out = withLinks(
      'x/y.go a/b.go/ /etc/hosts ~/a/b.go `npm test` [坏](javascript:alert(1))\n\n```\na/b.go\n```',
    );
    expect(links(out)).toEqual([]);
    expect(out).not.toContain('javascript:');
    expect(out).toContain('x/y.go');
  });

  it('does not touch paths without a task', () => {
    expect(html('改了 a/b.go')).not.toContain('<a');
  });
});

describe('Markdown image previews', () => {
  const url = 'data:image/png;base64,AAA=';
  const svg = 'data:image/svg+xml;base64,PHN2Zy8+';
  const loader: ImageLoader = {
    peek: (rel) =>
      ({ 'out/a.png': url, 'p.svg': svg })[rel] ?? (rel ? null : undefined),
    load: async () => null,
  };
  const exists: ExistsLoader = {
    peek: (rel) =>
      ['out/a.png', 'p.svg', 'gone.png'].includes(rel) ? 'file' : null,
    check: async () => null,
  };
  const render = (text: string) =>
    renderToStaticMarkup(
      <MdLinks.Provider
        value={{ workdir: '/w', exists, openPath: () => {}, openUrl: () => {} }}
      >
        <MdImages.Provider value={{ workdir: '/w', loader }}>
          <Markdown text={text} />
        </MdImages.Provider>
      </MdLinks.Provider>,
    );
  const imgs = (out: string) =>
    [...out.matchAll(/<img class="md-img" src="([^"]*)" alt="([^"]*)"/g)].map(
      (m) => [m[1], m[2]],
    );

  it('shows a project image after the paragraph that mentions it', () => {
    const out = render(
      '已保存到 [pelican.svg](p.svg)（已校验）。\n\n还有 `out/a.png` 和 /w/out/a.png。',
    );
    expect(imgs(out)).toEqual([
      [svg, 'p.svg'],
      [url, 'out/a.png'],
    ]);
    expect(out.indexOf('（已校验）')).toBeLessThan(out.indexOf(svg));
    expect(out).toContain('<p class="md-preview"><img');
    expect(out).toContain('class="path-link"');
  });

  it('works in lists and tables', () => {
    expect(imgs(render('- 图：out/a.png\n- 别的'))).toEqual([
      [url, 'out/a.png'],
    ]);
    expect(imgs(render('| 文件 | 说明 |\n|---|---|\n| p.svg | 图 |'))).toEqual([
      [svg, 'p.svg'],
    ]);
  });

  it('skips images already shown, lines, folders, other files and unreadable files', () => {
    expect(imgs(render('![效果](out/a.png)\n\n见 out/a.png'))).toEqual([
      [url, '效果'],
    ]);
    const out = render(
      'out/a.png:3 out/ c.ts gone.png /etc/x.png https://x/y.png',
    );
    expect(out).not.toContain('<img');
    expect(out).toContain('<p class="md-preview"></p>');
    expect(out).not.toContain('<span>gone.png</span>');
  });

  it('shows nothing without a task', () => {
    expect(html('见 out/a.png')).not.toContain('<img');
  });
});

describe('MdLink', () => {
  it('opens http and https links through the main process', () => {
    const open = vi.fn();
    const preventDefault = vi.fn();
    const el = MdLink({ href: 'https://example.com', children: 'x', open });
    (el.props as { onClick: (e: unknown) => void }).onClick({ preventDefault });
    expect(preventDefault).toHaveBeenCalled();
    expect(open).toHaveBeenCalledWith('https://example.com/', false);
    (el.props as { onClick: (e: unknown) => void }).onClick({
      preventDefault,
      metaKey: true,
    });
    expect(open).toHaveBeenLastCalledWith('https://example.com/', true);
    (el.props as { onAuxClick: (e: unknown) => void }).onAuxClick({
      preventDefault,
      button: 1,
    });
    expect(open).toHaveBeenLastCalledWith('https://example.com/', true);
  });

  it('never makes a link out of other schemes', () => {
    for (const href of [
      'javascript:alert(1)',
      'file:///etc/passwd',
      undefined,
    ]) {
      const el = MdLink({ href, children: 'x', open: () => {} });
      expect(el.type).toBe('span');
    }
  });
});
