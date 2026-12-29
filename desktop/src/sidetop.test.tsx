import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { Row } from '../../shared/sessionlist';
import type { Event, Task } from '../../shared/types';
import { Recent } from './Recent';
import type { RowContext } from './SessionList';
import { aTask } from './testtask';
import { type Asked, Waiting } from './Waiting';

const now = new Date('2026-12-24T08:00:00Z');
const row = (id: string, over: Partial<Task> = {}): Row => ({
  task: { ...aTask({ id, title: `任务 ${id}`, ...over }), device: '', key: id },
  project: 'rift',
  offline: false,
  time: '2026-12-24T07:57:00Z',
});
const none = () => {};
const context = (over: Partial<RowContext> = {}): RowContext => ({
  me: 'u_me',
  now,
  selected: null,
  editing: null,
  deviceName: (d) => d,
  deviceOnline: () => true,
  deleting: new Set(),
  forkedFrom: () => undefined,
  unseen: () => false,
  unread: () => 0,
  onSelect: none,
  onMenu: none,
  onRename: none,
  onEdited: none,
  ...over,
});
const count = (out: string, what: string | RegExp) =>
  out.match(new RegExp(what, 'g'))?.length ?? 0;

const asks = (tool: string, input: Record<string, unknown> = {}): Asked => ({
  request: {
    type: 'permission_request',
    request_id: 'r1',
    tool,
    input,
  } as Event,
  problem: '',
});
const waits = (id: string) => row(id, { status: 'waiting' });
const waiting = (
  rows: Row[],
  asked: Record<string, Asked>,
  c: Partial<RowContext> = {},
) =>
  renderToStaticMarkup(
    <Waiting
      rows={rows}
      asked={new Map(Object.entries(asked))}
      c={context(c)}
      onDecide={async () => null}
    />,
  );

describe('Waiting', () => {
  it('has the first one as a card to answer, and what the others wait for', () => {
    const out = waiting([waits('a'), waits('b')], {
      a: asks('Bash', { command: 'git push origin dev' }),
      b: asks('AskUserQuestion'),
    });
    expect(out).toContain('2 件事等你');
    expect(out.replace(/<[^>]+>/g, '')).toContain('rift · 想执行命令');
    expect(out).toContain('git push origin dev');
    expect(count(out, '>批准<')).toBe(1);
    expect(count(out, '>拒绝<')).toBe(1);
    expect(count(out, 'class="item')).toBe(1);
    expect(out).toContain('有问题想问你');
  });

  it('only leads to a question or a plan, which need the page to answer', () => {
    const question = waiting([waits('a')], { a: asks('AskUserQuestion') });
    expect(question).toContain('去回答');
    expect(question).not.toContain('批准');
    const plan = waiting([waits('a')], { a: asks('ExitPlanMode') });
    expect(plan).toContain('去确认');
    expect(plan).not.toContain('批准<');
  });

  it('has no card for the task on screen, whose page has the buttons', () => {
    const asked = {
      a: asks('Bash', { command: 'one' }),
      b: asks('Bash', { command: 'two' }),
    };
    const both = waiting([waits('a'), waits('b')], asked, { selected: 'a' });
    expect(both).toContain('two');
    expect(both).not.toContain('one');
    const alone = waiting([waits('a')], asked, { selected: 'a' });
    expect(alone).toContain('1 件事等你');
    expect(alone).toContain('想执行命令');
    expect(alone).not.toContain('批准');
  });

  it('has no buttons before the request is there, and says why it is not', () => {
    const loading = waiting([waits('a')], {});
    expect(loading).toContain('等你处理');
    expect(loading).not.toContain('批准');
    const failed = waiting([waits('a'), waits('b')], {
      a: { problem: '设备没有回应' },
      b: { problem: '设备没有回应' },
    });
    expect(count(failed, '没能加载：设备没有回应')).toBe(2);
    expect(failed).not.toContain('批准');
  });

  it('is a row while its task is renamed', () => {
    const out = waiting(
      [waits('a')],
      { a: asks('Bash', { command: 'one' }) },
      { editing: 'a' },
    );
    expect(out).toContain('aria-label="任务名称"');
    expect(out).not.toContain('批准');
  });

  it('takes no room when nothing waits', () => {
    expect(waiting([], {})).toBe('');
  });
});

const recent = (rows: Row[], unseen: string[] = []) =>
  renderToStaticMarkup(
    <Recent
      rows={rows}
      c={context({ unseen: (t) => unseen.includes(t.key) })}
      onDismiss={none}
    />,
  );

describe('Recent', () => {
  const six = ['a', 'b', 'c', 'd', 'e', 'f'].map((id) => row(id));

  it('shows the first four and how many more there are', () => {
    const out = recent(six);
    expect(count(out, 'class="item')).toBe(4);
    expect(out).toContain('aria-label="更多，还有 2 个"');
    expect(out).not.toContain('任务 e');
    expect(recent(six.slice(0, 4))).not.toContain('更多');
  });

  it('never folds away a pinned one, and marks it', () => {
    const out = recent([
      ...six,
      row('g', { pinned_at: '2026-12-01T00:00:00Z' }),
    ]);
    expect(out).toContain('任务 g');
    expect(out).toContain('aria-label="更多，还有 2 个"');
    expect(count(out, 'aria-label="已置顶"')).toBe(1);
  });

  it('marks what was not looked at, also when it is folded away', () => {
    const out = recent(six, ['b']);
    expect(count(out, 'aria-label="还没看过"')).toBe(1);
    expect(out).not.toContain('全部看过');
    const folded = recent(six, ['e']);
    expect(folded).toContain('aria-label="更多，还有 2 个，有没看过的"');
    expect(recent(six, ['b', 'e'])).toContain('全部看过');
  });

  it('takes no room when there is nothing', () => {
    expect(recent([])).toBe('');
  });
});
