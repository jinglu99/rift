import { describe, expect, it } from 'vitest';
import type { Place } from '../../shared/sameproject';
import type { DeviceTask } from '../../shared/state';
import type { Project, Task } from '../../shared/types';
import type { MenuItem } from './Menu';
import { newIn, projectMenu, type ProjectMenu } from '../../shared/projectmenu';
import { aTask } from './testtask';

const place = (device: string, path: string, used = ''): Place => ({
  device,
  path,
  project: {
    path,
    name: 'rift',
    default_name: true,
    init_script: '',
    group: { mode: 'auto' },
    ...(used ? { last_used_at: used } : {}),
  } as Project,
});
const task = (device: string, over: Partial<Task> = {}): DeviceTask => ({
  ...aTask({ workdir: '/rift', ...over }),
  device,
  key: `${device}/${over.id ?? 't1'}`,
});
const names: Record<string, string> = { '': '本机', d1: 'Astra', d2: 'Air' };

function menu(places: Place[], over: Partial<ProjectMenu> = {}) {
  const did: string[] = [];
  const at = (what: string) => (p: Place) =>
    did.push(`${what} ${p.device}:${p.path}`);
  const all = (what: string) => (ps: Place[]) =>
    did.push(`${what} ${ps.map((p) => p.device).join(',')}`);
  const items = projectMenu({
    tasks: [task('')],
    places,
    me: 'u_me',
    web: false,
    online: (d) => d !== 'd2',
    deviceName: (d) => names[d],
    muted: new Set(),
    onSettings: at('settings'),
    onNew: at('new'),
    onSearch: () => did.push('search'),
    onShowInFinder: at('finder'),
    onCopy: at('copy'),
    onMute: (ps, on) => all(on ? 'mute' : 'unmute')(ps),
    onArchiveAll: () => did.push('archive'),
    onHide: all('hide'),
    ...over,
  }) as MenuItem[];
  const item = (label: string) => {
    const it = items.find((i) => i.label === label);
    if (!it) throw new Error(`no ${label} among ${items.map((i) => i.label)}`);
    return it;
  };
  return { items, item, did };
}

describe('projectMenu', () => {
  it('acts at once on a project that is on one device', () => {
    const m = menu([place('', '/rift')]);
    expect(m.items.map((i) => i.label)).toEqual([
      '项目设置',
      '新建任务',
      '搜索任务',
      '在访达中打开',
      '复制路径',
      '消息免打扰',
      '归档所有任务',
      '隐藏项目',
    ]);
    expect(m.items.some((i) => i.disabled || i.sub)).toBe(false);
    for (const i of m.items) i.onPick?.();
    expect(m.did).toEqual([
      'settings :/rift',
      'new :/rift',
      'search',
      'finder :/rift',
      'copy :/rift',
      'mute ',
      'archive',
      'hide ',
    ]);
  });

  it('asks which device for what differs between them, and acts on all for the rest', () => {
    const m = menu([
      place('', '/rift'),
      place('d1', '/srv/rift'),
      place('d2', '/air'),
    ]);
    const settings = m.item('项目设置').sub ?? [];
    expect(settings.map((i) => [i.label, i.path, i.hint])).toEqual([
      ['本机', '/rift', undefined],
      ['Astra', '/srv/rift', undefined],
      ['Air', '/air', '设备离线'],
    ]);
    expect(settings.map((i) => !!i.disabled)).toEqual([false, false, true]);
    settings[1].onPick?.();
    m.item('复制路径').sub?.[2].onPick?.();
    m.item('消息免打扰').onPick?.();
    m.item('隐藏项目').onPick?.();
    m.item('在访达中打开').onPick?.();
    expect(m.did).toEqual([
      'settings d1:/srv/rift',
      'copy d2:/air',
      'mute ,d1,d2',
      'hide ,d1,d2',
      'finder :/rift',
    ]);
  });

  it('leaves out Finder on the web, and turns it off for a project elsewhere', () => {
    const there = [place('d1', '/srv/rift')];
    expect(menu(there).item('在访达中打开')).toMatchObject({
      disabled: true,
      hint: '项目在另一台设备上',
    });
    const web = menu(there, { web: true });
    expect(web.items.map((i) => i.label)).not.toContain('在访达中打开');
  });

  it('unmutes once every device is muted', () => {
    const places = [place('', '/rift'), place('d1', '/srv/rift')];
    const one = menu(places, { muted: new Set(['dir::/rift']) });
    one.item('消息免打扰').onPick?.();
    const both = menu(places, {
      muted: new Set(['dir::/rift', 'dir:d1:/srv/rift']),
    });
    both.item('取消免打扰').onPick?.();
    expect([...one.did, ...both.did]).toEqual(['mute ,d1', 'unmute ,d1']);
  });

  it('has nothing to archive when nothing is finished', () => {
    const m = menu([place('', '/rift')], {
      tasks: [task('', { status: 'running' })],
    });
    expect(m.item('归档所有任务')).toMatchObject({
      disabled: true,
      hint: '没有能归档的任务',
    });
  });

  it('leaves out folders that are no projects where only projects have it', () => {
    const plain = { device: 'd1', path: '/old/rift' };
    const m = menu([place('', '/rift'), plain]);
    expect(m.item('项目设置').sub).toBeUndefined();
    expect(m.item('复制路径').sub?.length).toBe(2);
  });
});

describe('where a new task of a project goes', () => {
  const places = [
    place('', '/rift', '2026-12-01T00:00:00Z'),
    place('d1', '/srv/rift', '2026-12-20T00:00:00Z'),
    place('d2', '/air', '2026-12-22T00:00:00Z'),
  ];
  const online = (d: string) => d !== 'd2';
  const to = (tasks: DeviceTask[]) => newIn({ tasks, places, online })?.device;

  it('is the device that is online and used it last, a task made since included', () => {
    expect(to([])).toBe('d1');
    expect(to([task('', { created_at: '2026-12-21T00:00:00Z' })])).toBe('');
    expect(
      to([
        task('', {
          created_at: '2026-12-21T00:00:00Z',
          workdir: '/trees/1',
          worktree_of: '/rift',
        }),
      ]),
    ).toBe('');
  });

  it('is nowhere when every device is offline', () => {
    const off = () => false;
    expect(newIn({ tasks: [], places, online: off })).toBeUndefined();
    expect(menu(places, { online: off }).item('新建任务')).toMatchObject({
      disabled: true,
      hint: '设备离线',
    });
  });
});
