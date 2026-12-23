import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { RunState } from '../../shared/state';
import { BackgroundBar } from './BackgroundBar';
import type { BackgroundEntry } from './panels/background';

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
const bar = (entries: BackgroundEntry[]) =>
  renderToStaticMarkup(
    <BackgroundBar
      entries={entries}
      disabled={false}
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
    expect(out.match(/终止/g)).toHaveLength(1);
  });

  it('takes no room when nothing runs', () => {
    expect(bar([])).toBe('');
    expect(bar([step('1', 'done'), step('2', 'error')])).toBe('');
  });

  it('shows three and says how many more there are', () => {
    const out = bar(['1', '2', '3', '4', '5'].map((k) => step(k)));
    expect(out).toContain('命令 3');
    expect(out).not.toContain('命令 4');
    expect(out).toContain('还有 2 个后台任务在运行');
  });
});
