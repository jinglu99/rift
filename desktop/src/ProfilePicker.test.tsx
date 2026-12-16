import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { ProfilePicker } from './ProfilePicker';

const base = {
  state: { ok: true as const, profiles: [], stale: false },
  current: null,
  fallback: 'Claude Code · opus',
  title: 't',
  availability: () => ({ ok: true, note: '' }),
  onPick: () => {},
  effort: '' as const,
  onEffort: () => {},
  onManage: () => {},
};

describe('ProfilePicker without profiles', () => {
  it('offers to add one in the composer of a new task', () => {
    const html = renderToStaticMarkup(<ProfilePicker {...base} addWhenEmpty />);
    expect(html).toContain('添加 Agent 配置');
  });

  it('still shows what a running task uses, so its effort can change', () => {
    const html = renderToStaticMarkup(<ProfilePicker {...base} />);
    expect(html).toContain('Claude Code · opus');
    expect(html).not.toContain('添加 Agent 配置');
  });
});
