import { describe, expect, it } from 'vitest';
import {
  FOLDED_KEY,
  loadFolded,
  loadRecentHours,
  loadView,
  RECENT_KEY,
  saveRecentHours,
  saveView,
  toggleFolded,
  VIEW_KEY,
  viewMenu,
} from './listview';
import { viewLabel } from '../../shared/sessionlist';
import type { MenuItem } from './Menu';

function memory(init: Record<string, string> = {}) {
  const data = { ...init };
  return {
    data,
    getItem: (k: string) => data[k] ?? null,
    setItem: (k: string, v: string) => {
      data[k] = v;
    },
  };
}
const full = {
  getItem: () => null,
  setItem: () => {
    throw new Error('quota');
  },
};

describe('how the list is grouped and sorted', () => {
  it('is by project and activity until changed, and stays changed', () => {
    const s = memory();
    expect(viewLabel(loadView(s))).toBe('按项目 · 最近活动');
    saveView(s, { group: 'device', sort: 'name' });
    expect(viewLabel(loadView(s))).toBe('按设备 · 名称');
  });

  it.each(['not json', '[1]', '"x"', '{"group":"team","sort":"size"}'])(
    'ignores a broken saved value: %s',
    (bad) => {
      expect(loadView(memory({ [VIEW_KEY]: bad }))).toEqual({
        group: 'project',
        sort: 'activity',
      });
    },
  );

  it('offers every way with the current one marked, and changes only what is picked', () => {
    const got: unknown[] = [];
    const items = viewMenu({ group: 'device', sort: 'created' }, (v) =>
      got.push(v),
    );
    expect(
      items.map((i) =>
        'heading' in i
          ? i.heading
          : `${(i as MenuItem).checked ? '*' : ''}${(i as MenuItem).label}`,
      ),
    ).toEqual([
      '分组',
      '按项目',
      '*按设备',
      '不分组',
      '排序',
      '最近活动',
      '*创建时间',
      '名称',
    ]);
    (items[3] as MenuItem).onPick?.();
    (items[7] as MenuItem).onPick?.();
    expect(got).toEqual([
      { group: 'none', sort: 'created' },
      { group: 'device', sort: 'name' },
    ]);
  });

  it('still applies when storage refuses to save', () => {
    const v = { group: 'none', sort: 'name' } as const;
    expect(saveView(full, v)).toEqual(v);
  });
});

describe('how long a task stays under 最近', () => {
  it('is kept, and is two hours before and for anything it does not know', () => {
    const s = memory();
    expect(loadRecentHours(s)).toBe(2);
    expect(saveRecentHours(s, 24)).toBe(24);
    expect(loadRecentHours(s)).toBe(24);
    for (const bad of ['not json', '5', '"24"'])
      expect(loadRecentHours(memory({ [RECENT_KEY]: bad }))).toBe(2);
  });

  it('still applies when storage refuses to save', () => {
    expect(saveRecentHours(full, 8)).toBe(8);
  });
});

describe('folded groups', () => {
  it('remembers what was folded across loads', () => {
    const s = memory();
    let c = toggleFolded(s, loadFolded(s), 'dev:nA');
    c = toggleFolded(s, c, 'repo:x/rift#');
    expect([...loadFolded(s)].sort()).toEqual(['dev:nA', 'repo:x/rift#']);
    c = toggleFolded(s, c, 'dev:nA');
    expect([...loadFolded(s)]).toEqual(['repo:x/rift#']);
    expect(c.has('dev:nA')).toBe(false);
  });

  it('starts open after an update: what was folded by device and folder no longer fits', () => {
    const s = memory({ 'rift.sidebar.collapsed': '["dev:nA","chats"]' });
    expect(loadFolded(s).size).toBe(0);
  });

  it('ignores a broken saved value, and works when storage refuses to save', () => {
    for (const bad of ['not json', '{"a":1}', '[1,"x"]'])
      expect([...loadFolded(memory({ [FOLDED_KEY]: bad }))]).toEqual(
        bad === '[1,"x"]' ? ['x'] : [],
      );
    expect(toggleFolded(full, new Set(), 'dev:').has('dev:')).toBe(true);
  });
});
