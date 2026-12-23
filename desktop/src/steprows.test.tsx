import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { conversation } from '../../shared/state';
import { endedSteps, recentRows, turnTimes } from '../../shared/turns';
import type { Event } from '../../shared/types';
import { Blocks } from './TaskView';

let seq = 0;
const ev = (type: Event['type'], over: Partial<Event> = {}) =>
  ({
    task_id: 't1',
    seq: ++seq,
    ts: '2026-12-23T08:00:00Z',
    type,
    ...over,
  }) as Event;
const none = () => {};

const show = (events: Event[]) => {
  const items = conversation(events);
  const turns = turnTimes(events);
  return renderToStaticMarkup(
    <Blocks
      items={items}
      workdir="/w"
      onOpen={none}
      onStep={none}
      ended={endedSteps(items, turns.ended)}
      recent={recentRows(items, turns)}
    />,
  );
};
const run = (count: number) => {
  seq = 0;
  return [
    ev('user_message', { text: '查' }),
    ...Array.from({ length: count }, (_, i) => [
      ev('tool_call', {
        tool: 'Bash',
        tool_use_id: `u${i}`,
        input: { command: `cmd${i + 1}` },
      }),
      ...(i < count - 1
        ? [ev('tool_result', { tool_use_id: `u${i}`, text: 'ok' })]
        : []),
    ]).flat(),
  ];
};
const rows = (html: string) =>
  [...html.matchAll(/class="tl-row (\w+)"/g)].map((m) => m[1]);

describe('steps while the agent works', () => {
  it('sums them up in a line from the first one on', () => {
    const out = show(run(1));
    expect(out).toContain('class="n grow on">运行了 1 条命令<');
    expect(rows(out)).toEqual(['live']);
    expect(out).not.toContain('展开前');
  });

  it('keeps the newest five in sight and says how many are folded', () => {
    const out = show(run(7));
    expect(out).toContain('运行了 7 条命令');
    expect(out).toContain('展开前 2 步');
    expect(rows(out)).toEqual(['over', 'over', 'over', 'over', 'live']);
    expect(out).not.toContain('运行 cmd2');
    expect(out).toContain('运行 cmd3');
  });

  it('colours only the line of the group the agent is at', () => {
    const out = show([
      ...run(2),
      ev('assistant_text', { text: '看完了' }),
      ev('tool_call', {
        tool: 'Read',
        tool_use_id: 'r',
        input: { file_path: '/w/a' },
      }),
    ]);
    expect(out).toContain('class="n grow">运行了 2 条命令<');
    expect(out).toContain('class="n grow on">读取 1 个文件<');
  });

  it('leaves only the folded line once the turn is over', () => {
    const out = show([...run(7), ev('turn_done')]);
    expect(rows(out)).toEqual([]);
    expect(out).not.toContain('tl-head');
    expect(out).toContain('<details class="tool tool-group">');
    expect(out).toContain('运行了 7 条命令');
  });
});
