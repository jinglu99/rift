import { describe, expect, it } from 'vitest';
import type { Thing } from '../../shared/board';
import type { DeviceTask } from '../../shared/state';
import { endingOf } from '../../shared/taskmenu';
import type { Task } from '../../shared/types';
import type { MenuItem } from './Menu';
import { aTask } from './testtask';
import { taskMenu } from './taskmenu';

const t = (over: Partial<Task> = {}): DeviceTask => ({
  ...aTask(over),
  device: '',
  key: 't1',
});

// menu lists the entries: what is off in brackets, with why.
function menu(task: DeviceTask, online = true, ending?: 'end' | 'unend') {
  const got: string[] = [];
  const items = taskMenu(task, {
    me: 'u_me',
    online,
    ending,
    onRename: () => got.push('rename'),
    onAct: (a) => got.push(a),
  });
  const text = items.map((i) => {
    if ('note' in i) return i.note;
    if ('heading' in i) return i.heading;
    return i.disabled ? `(${i.label}${i.hint ? `：${i.hint}` : ''})` : i.label;
  });
  return { text, items: items as MenuItem[], got };
}

describe('taskMenu', () => {
  it.each<[string, DeviceTask, string[]]>([
    ['a finished task', t(), ['置顶', '重命名', '归档', '删除']],
    [
      'a pinned one',
      t({ pinned_at: '2026-12-22T00:00:00Z' }),
      ['取消置顶', '重命名', '归档', '删除'],
    ],
    [
      'a running one',
      t({ status: 'running' }),
      [
        '置顶',
        '重命名',
        '(归档：正在运行，不能归档)',
        '(删除：正在运行，不能删除)',
      ],
    ],
    [
      'somebody else’s, which only they pin',
      t({ created_by: 'u_amy', pinned_at: 'x' }),
      ['重命名', '归档', '删除'],
    ],
    [
      'an archived one',
      t({ archived: true, pinned_at: 'x' }),
      ['重命名', '取消归档', '删除'],
    ],
    [
      'an archived chat, whose folder is gone',
      t({ archived: true, chat: true }),
      ['重命名', '删除'],
    ],
  ])('%s', (_what, task, want) => {
    expect(menu(task).text).toEqual(want);
  });

  it('offers nothing on a device that is offline, and says so once', () => {
    expect(menu(t({ status: 'running' }), false).text).toEqual([
      '设备离线，现在不能操作',
      '(置顶)',
      '(重命名)',
      '(归档)',
      '(删除)',
    ]);
  });

  it('begins with ending what has yet to be checked, or taking that back', () => {
    const end = menu(t(), true, 'end');
    expect(end.text[0]).toBe('结束');
    expect(end.items[0].hint).toBe('不等检查了，不代表能用');
    const back = menu(t(), true, 'unend');
    expect(back.text[0]).toBe('撤回结束');
    end.items[0].onPick?.();
    back.items[0].onPick?.();
    expect([...end.got, ...back.got]).toEqual(['end', 'unend']);
    expect(menu(t(), false, 'end').text[1]).toBe('(结束)');
  });

  it('knows from the board which of the two there is', () => {
    const thing = {
      id: 'x',
      key: 'x',
      device: '',
      title: 'x',
      state: 'done',
      column: 'done',
      done_at: 'a',
      created_at: '',
      updated_at: '',
      version: 1,
    } satisfies Thing;
    const finished = { ...thing, column: 'now', shows: 'finished' } as Thing;
    const ended = { x: { was: finished, at: 'a' } };
    expect(endingOf(finished, {})).toBe('end');
    expect(endingOf(thing, ended)).toBe('unend');
    expect(endingOf(thing, {})).toBeUndefined();
    expect(endingOf(undefined, ended)).toBeUndefined();
  });

  it('does what it says', () => {
    const m = menu(t());
    for (const i of m.items) i.onPick?.();
    expect(m.got).toEqual(['pin', 'rename', 'archive', 'delete']);
    const p = menu(t({ pinned_at: 'x' }));
    p.items[0].onPick?.();
    const a = menu(t({ archived: true }));
    a.items[1].onPick?.();
    expect([...p.got, ...a.got]).toEqual(['unpin', 'unarchive']);
  });
});

describe('taskMenu in the list', () => {
  const labels = (task: DeviceTask, online = true) =>
    taskMenu(task, {
      me: 'u_me',
      online,
      onRename: () => {},
      onCopyPath: () => {},
      onAct: () => {},
    }).flatMap((i) => ('label' in i && !i.disabled ? [i.label] : []));

  it('says where the task works, before what cannot be undone', () => {
    expect(labels(t())).toEqual([
      '置顶',
      '重命名',
      '归档',
      '在哪里做',
      '复制文件夹路径',
      '删除',
    ]);
    expect(labels(t({ role: 'boss' }))).not.toContain('在哪里做');
  });

  it('does so while its device is away', () => {
    expect(labels(t(), false)).toEqual(['在哪里做', '复制文件夹路径']);
  });
});
