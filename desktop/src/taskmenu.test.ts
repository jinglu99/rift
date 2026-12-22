import { describe, expect, it } from 'vitest';
import type { DeviceTask } from '../../shared/state';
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
function menu(task: DeviceTask, online = true) {
  const got: string[] = [];
  const items = taskMenu(task, {
    me: 'u_me',
    online,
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
