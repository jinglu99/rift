import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { RunState } from '../../shared/state';
import { BackgroundBarView } from './BackgroundBar';
import type { BackgroundEntry } from '../../shared/background';

const step = (
  key: string,
  state: RunState = 'background',
): BackgroundEntry => ({
  kind: 'step',
  key,
  label: `命令 ${key}`,
  step: {
    kind: 'tool',
    key,
    id: `toolu_${key}`,
    tool: 'Bash',
    input: {},
    state,
    background: true,
    startedAt: '2026-12-23T08:00:00Z',
  },
});
const none = () => {};
const bar = (entries: BackgroundEntry[], open = false) =>
  renderToStaticMarkup(
    <BackgroundBarView
      entries={entries}
      disabled={false}
      open={open}
      onToggle={none}
      onOpen={none}
      onOpenAll={none}
      onStop={none}
    />,
  );

describe('BackgroundBar', () => {
  it('shows only what still runs, each with its start time and a stop button', () => {
    const out = bar([step('1', 'done'), step('2'), step('3', 'stopped')]);
    expect(out).toContain('命令 2');
    expect(out).toMatch(/后台运行中 · \d\d:\d\d 开始/);
    expect(out).not.toContain('命令 1');
    expect(out).not.toContain('命令 3');
    expect(out.match(/aria-label="终止"/g)).toHaveLength(1);
  });

  it('stops with an icon button that names itself on hover', () => {
    const out = bar([step('1')]);
    expect(out).toMatch(/<button class="iact"[^>]*aria-label="终止"/);
    expect(out).toContain('<span class="tip">终止</span>');
    expect(out).not.toContain('class="sbtn"');
  });

  it('takes no room when nothing runs', () => {
    expect(bar([])).toBe('');
    expect(bar([step('1', 'done'), step('2', 'error')])).toBe('');
  });

  it('folds several into one line until opened', () => {
    const out = bar([step('1'), step('2')]);
    expect(out).toContain('2 个后台任务在运行');
    expect(out).toContain('aria-expanded="false"');
    expect(out).not.toContain('命令 1');
    expect(out).not.toContain('aria-label="终止"');
  });

  it('lists each with its stop button once opened', () => {
    const out = bar([step('1'), step('2')], true);
    expect(out).toContain('2 个后台任务在运行');
    expect(out).toContain('aria-expanded="true"');
    expect(out).toContain('命令 1');
    expect(out).toContain('命令 2');
    expect(out.match(/aria-label="终止"/g)).toHaveLength(2);
  });

  it('shows three when opened and says how many more there are', () => {
    const out = bar(
      ['1', '2', '3', '4', '5'].map((k) => step(k)),
      true,
    );
    expect(out).toContain('命令 3');
    expect(out).not.toContain('命令 4');
    expect(out).toContain('还有 2 个后台任务在运行');
  });
});
