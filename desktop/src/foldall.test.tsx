import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import type { Boards } from '../../shared/board';
import { type Boss, bossesOf } from '../../shared/bosses';
import { bossWork } from '../../shared/bosswork';
import {
  bossFolds,
  givenFold,
  isFolded,
  withFolds,
} from '../../shared/foldall';
import type { DeviceTask } from '../../shared/state';
import type { Task, Todo } from '../../shared/types';
import { Bosses } from './Bosses';
import { Group, type RowContext } from './SessionList';
import { aTask } from './testtask';

const now = new Date('2026-12-29T12:00:00Z');
const t = (id: string, over: Partial<Task> = {}): DeviceTask => ({
  ...aTask({
    id,
    title: `任务 ${id}`,
    parent_task_id: 'b',
    active_at: '2026-12-29T11:00:00Z',
    updated_at: '2026-12-29T11:00:00Z',
    ...over,
  }),
  device: '',
  key: id,
});
const lead = t('b', {
  title: '小北',
  role: 'boss',
  category_id: 'work',
  parent_task_id: undefined,
});
const bossOf = (tasks: DeviceTask[]): Boss =>
  bossesOf({
    tasks: [lead, ...tasks],
    categories: {},
    order: [''],
    online: () => true,
    now,
  })[0];
const none = () => {};
const context = (over: Partial<RowContext> = {}): RowContext => ({
  me: 'u_me',
  now,
  selected: null,
  editing: null,
  deviceName: (d) => d || '本机',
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
const five = Array.from({ length: 5 }, (_, i) =>
  t(`g${i}`, { status: 'running' }),
);
const show = (p: {
  tasks?: DeviceTask[];
  folded?: string[];
  all?: boolean;
  unseen?: string[];
  boards?: Boards;
  names?: boolean;
  selected?: string;
}) => {
  const b = bossOf(p.tasks ?? five);
  return renderToStaticMarkup(
    <Bosses
      bosses={[{ ...b, shown: bossWork(b, p.boards ?? {}, () => true) }]}
      c={context({
        unseen: (x) => !!p.unseen?.includes(x.id),
        selected: p.selected ?? null,
      })}
      folded={new Set(p.folded)}
      onFold={none}
      expanded={new Set(p.all ? ['boss:work'] : [])}
      onExpand={none}
      onOlder={none}
      project={() => 'web-app'}
      names={() => !!p.names}
    />,
  );
};
const rows = (out: string) => out.match(/任务 [a-z]+\d*/g) ?? [];

describe('folding all at once', () => {
  it('shuts every part, and opens them again', () => {
    const shut = withFolds(new Set(['x']), [['a'], ['b']], true);
    expect([...shut]).toEqual(['x', 'a', 'b']);
    expect([...withFolds(shut, [['a'], ['b']], false)]).toEqual(['x']);
  });

  it('shuts and opens the line for what bosses gave away, which starts out shut', () => {
    const line = givenFold('repo:x');
    expect(isFolded(new Set(), line)).toBe(true);
    const open = withFolds(new Set(['repo:x']), [['repo:x'], line], false);
    expect(isFolded(open, line)).toBe(false);
    expect(open.has('repo:x')).toBe(false);
    expect([...withFolds(open, [['repo:x'], line], true)]).toEqual(['repo:x']);
  });

  it('still knows a boss that was folded by its conversation, and opens it', () => {
    const b = bossOf([]);
    const old = new Set([`boss:${b.key}`]);
    expect(isFolded(old, bossFolds(b))).toBe(true);
    expect([...withFolds(old, [bossFolds(b)], false)]).toEqual([]);
    expect([...withFolds(old, [bossFolds(b)], true)]).toEqual(['boss:work']);
  });
});

describe('the work below a boss in the sidebar', () => {
  it('begins with three and says how many more there are', () => {
    expect(rows(show({}))).toHaveLength(3);
    expect(show({})).toContain('查看更多，还有 2 件');
    expect(rows(show({ all: true }))).toHaveLength(5);
    expect(show({ all: true })).toContain('>收起<');
  });

  it('says of each the project, and the device where it is another', () => {
    const out = show({ tasks: [t('g', { status: 'running', branch: 'x/y' })] });
    expect(out).toContain('web-app');
    expect(out).not.toContain(' · ');
    expect(out).not.toContain('x/y');
    expect(out).not.toContain('CC');
    expect(show({ names: true })).toContain('web-app · 本机');
  });

  it('marks what the board has wait for the user, and says how it stands', () => {
    const todo = { id: 'x', title: 'x', task_id: 'g', column: 'you' };
    const boards = { '': { todos: [{ ...todo, wait: 'test' } as Todo] } };
    const out = show({ tasks: [t('g')], boards });
    expect(out).toContain('等你看');
    expect(out).toContain('class="ic"><i class="aw"');
    expect(show({ tasks: [t('g')] })).toContain('class="ic done"');
  });

  it('shows the one on screen wherever it is', () => {
    expect(rows(show({ selected: 'g4' }))).toHaveLength(4);
    expect(show({ selected: 'g4' })).toContain('查看更多，还有 1 件');
    expect(show({ selected: 'g4', folded: ['boss:work'] })).toContain(
      'boss-row here',
    );
  });

  it('leads to the board for what was over before, once all shows', () => {
    const old = t('old', {
      active_at: '2026-12-20T11:00:00Z',
      updated_at: '2026-12-20T11:00:00Z',
    });
    const tasks = [...five, old];
    const todo = { id: 'x', title: 'x', task_id: 'old', column: 'done' };
    const boards = { '': { todos: [todo as Todo] } };
    expect(show({ tasks, boards })).not.toContain('更早结束的');
    expect(show({ tasks, boards, all: true })).toContain('更早结束的');
    // It is not on the board, which would have nothing to show.
    expect(show({ tasks, all: true })).not.toContain('更早结束的');
  });

  it('marks what was not looked at where it is out of sight', () => {
    expect(show({ folded: ['boss:work'] })).not.toContain('还没看过');
    expect(show({ folded: ['boss:work'], unseen: ['g4'] })).toContain(
      '还没看过',
    );
    // Behind the line; the one in sight has its own mark.
    const dots = (out: string) => out.match(/aria-label="还没看过"/g) ?? [];
    expect(dots(show({ unseen: ['g4'] }))).toHaveLength(1);
    expect(dots(show({ unseen: ['g0'] }))).toHaveLength(1);
  });
});

describe('the heading of a project', () => {
  const head = (open: boolean) =>
    renderToStaticMarkup(
      <Group name="rift" open={open} onToggle={none} here unseen>
        rows
      </Group>,
    );
  it('tells what is in it only while it is folded', () => {
    expect(head(false)).toContain('sec-row here');
    expect(head(false)).toContain('还没看过');
    expect(head(true)).not.toContain('here');
    expect(head(true)).not.toContain('还没看过');
  });
});
