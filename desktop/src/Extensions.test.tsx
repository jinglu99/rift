import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { PickDialog, type PickRow } from './Extensions';

const row = (over: Partial<PickRow>): PickRow => ({
  id: 'a',
  name: 'a',
  detail: '',
  blocked: '',
  ...over,
});

const base = {
  title: '从其他设备导入到 mbp',
  lead: '',
  verb: '复制',
  footnote: '',
  loading: false,
  busy: false,
  error: '',
  empty: '没有',
  onToggle: () => {},
  onCancel: () => {},
  onConfirm: () => {},
};

describe('PickDialog', () => {
  const groups = [
    {
      key: 'mcp',
      title: 'MCP · 2',
      rows: [
        row({ id: 'x_1', name: 'ollama', warning: '会一起复制到 mbp' }),
        row({ id: 'x_2', name: 'feishu', blocked: '这台设备已有同名的' }),
      ],
    },
  ];

  it('counts the picked entries on the button and warns about the secrets they carry', () => {
    const html = renderToStaticMarkup(
      <PickDialog {...base} groups={groups} selected={new Set(['x_1'])} />,
    );
    expect(html).toContain('复制 1 项');
    expect(html).toContain('会一起复制到 mbp');
    expect(html).toContain('这台设备已有同名的');
  });

  it('keeps the button off and the warning hidden until something is picked', () => {
    const html = renderToStaticMarkup(
      <PickDialog {...base} groups={groups} selected={new Set()} />,
    );
    expect(html).toMatch(
      /<button class="btn primary" disabled="">复制<\/button>/,
    );
    expect(html).not.toContain('会一起复制到 mbp');
  });
});
