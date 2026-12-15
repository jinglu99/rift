import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import { Markdown, MdImages, MdLink } from './Markdown';
import type { ImageLoader } from './mdimage';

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

  it('keeps file links as text', () => {
    const out = withImages('[看](file:///w/out/a.png)');
    expect(out).not.toContain('href');
  });
});

describe('MdLink', () => {
  it('opens http and https links through the main process', () => {
    const open = vi.fn();
    const preventDefault = vi.fn();
    const el = MdLink({ href: 'https://example.com', children: 'x', open });
    (el.props as { onClick: (e: unknown) => void }).onClick({ preventDefault });
    expect(preventDefault).toHaveBeenCalled();
    expect(open).toHaveBeenCalledWith('https://example.com/');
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
