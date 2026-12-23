import { describe, expect, it } from 'vitest';
import type { Project, ProjectGroup } from '../../shared/types';
import type { MenuItem } from './Menu';
import { groupSetting } from '../../shared/projectgroup';

const project = (path: string, over: Partial<Project> = {}): Project => ({
  path,
  name: path.split('/').pop() ?? '',
  default_name: true,
  init_script: '',
  group: { mode: 'auto' },
  ...over,
});
const repo = 'github.com/x/rift';
const names: Record<string, string> = { d1: 'Astra', d2: 'mini' };

// setting is what the page of the project at path on device shows once group is chosen.
function setting(
  device: string,
  path: string,
  group: ProjectGroup,
  projects: Record<string, Project[]>,
  self = 'me',
) {
  const picked: ProjectGroup[] = [];
  const s = groupSetting({
    device,
    project: projects[device].find((x) => x.path === path)!,
    group,
    projects,
    order: ['', 'd1', 'd2'],
    self,
    deviceName: (d) => names[d],
    onPick: (g) => picked.push(g),
  });
  const items = s.menu.filter((m): m is MenuItem => 'label' in m);
  return {
    ...s,
    picked,
    items,
    names: items.map((m) => (m.path ? `${m.label} ${m.path}` : m.label)),
    checked: items.filter((m) => m.checked).map((m) => m.label),
  };
}

const all = {
  '': [
    project('/me/rift', { repo }),
    project('/me/junction', { repo: 'github.com/x/junction' }),
    project('/me/dev'),
  ],
  d1: [project('/srv/rift', { repo }), project('/srv/notes')],
  d2: [project('/w/Dev'), project('/w/tools')],
};

describe('who a project is put together with', () => {
  it('auto names who it found and what it went by', () => {
    const s = setting('', '/me/rift', { mode: 'auto' }, all);
    expect(s.label).toBe('自动：和 Astra 的 rift 一组');
    expect(s.hint).toBe(
      '按 git 仓库 github.com/x/rift 认出来的。只影响列表怎么分组，每台设备的项目设置还是各管各的。',
    );
    expect(s.checked).toEqual(['自动']);
    const web = setting(
      '',
      '/me/rift',
      { mode: 'auto' },
      {
        '': [project('/me/rift', { repo, repo_dir: 'apps/web' })],
      },
    );
    expect(web.hint).toContain('github.com/x/rift/apps/web');
    expect(web.label).toBe('自动：没有和别的项目合成一组');

    const dev = setting('', '/me/dev', { mode: 'auto' }, all);
    expect(dev.label).toBe('自动：和 mini 的 Dev 一组');
    expect(dev.hint).toContain('这个项目没有远程 git 仓库，按名称认。');
  });

  it('counts the rest when it is together with many', () => {
    const s = setting(
      '',
      '/me/a',
      { mode: 'auto' },
      {
        '': ['/me/a', '/x/a', '/y/a', '/z/a'].map((p) => project(p)),
      },
    );
    expect(s.label).toBe('自动：和本机的 a、本机的 a 等 3 个项目一组');
  });

  it('offers the likely ones first, then by device and name, never itself', () => {
    expect(setting('', '/me/rift', { mode: 'auto' }, all).names).toEqual([
      '自动',
      '单独一组',
      'rift · Astra /srv/rift',
      'dev · 本机 /me/dev',
      'junction · 本机 /me/junction',
      'notes · Astra /srv/notes',
      'Dev · mini /w/Dev',
      'tools · mini /w/tools',
    ]);
    expect(setting('d2', '/w/Dev', { mode: 'auto' }, all).names[2]).toBe(
      'dev · 本机 /me/dev',
    );
  });

  it('stores another project by the device’s own id, also for one on this device', () => {
    const s = setting('d1', '/srv/notes', { mode: 'auto' }, all);
    for (const m of s.items) m.onPick?.();
    expect(s.picked.slice(0, 3)).toEqual([
      { mode: 'auto' },
      { mode: 'alone' },
      { mode: 'with', device_id: 'me', path: '/me/dev' },
    ]);
    // Until this device's id is known its projects cannot be named to others.
    expect(
      setting('d1', '/srv/notes', { mode: 'auto' }, all, '').names,
    ).toEqual([
      '自动',
      '单独一组',
      'rift · Astra /srv/rift',
      'Dev · mini /w/Dev',
      'tools · mini /w/tools',
    ]);
  });

  it('shows what was chosen before it is saved', () => {
    const with_ = {
      mode: 'with',
      device_id: 'd1',
      path: '/srv/notes',
    } as const;
    const s = setting('', '/me/dev', with_, all);
    expect(s.label).toBe('和 Astra 的 notes 一组');
    expect(s.checked).toEqual(['notes · Astra']);
    const here = { mode: 'with', device_id: 'me', path: '/me/dev' } as const;
    expect(setting('d1', '/srv/notes', here, all).label).toBe(
      '和本机的 dev 一组',
    );
    expect(s.hint).toBe('只影响列表怎么分组，每台设备的项目设置还是各管各的。');
    const alone = setting('', '/me/rift', { mode: 'alone' }, all);
    expect(alone.label).toBe('单独一组');
    expect(alone.checked).toEqual(['单独一组']);
  });

  it('goes by what is chosen, not by what is saved', () => {
    const saved = {
      ...all,
      '': [project('/me/rift', { repo, group: { mode: 'alone' } })],
    };
    expect(setting('', '/me/rift', { mode: 'auto' }, saved).label).toBe(
      '自动：和 Astra 的 rift 一组',
    );
  });

  it('tells folders of one path on two devices apart', () => {
    const same = {
      '': [project('/me/rift')],
      d1: [project('/srv/app')],
      d2: [project('/srv/app')],
    };
    const s = setting(
      '',
      '/me/rift',
      { mode: 'with', device_id: 'd2', path: '/srv/app' },
      same,
    );
    expect(s.label).toBe('和 mini 的 app 一组');
    expect(s.checked).toEqual(['app · mini']);
  });

  it('says so when it stands alone but another was put with it', () => {
    const s = setting(
      '',
      '/me/rift',
      { mode: 'alone' },
      {
        '': [project('/me/rift')],
        d1: [
          project('/srv/x', {
            group: { mode: 'with', device_id: 'me', path: '/me/rift' },
          }),
        ],
      },
    );
    expect(s.hint).toContain('Astra 的 x 指定了和它一组。');
  });

  it('says so when the project it was put with is not there any more', () => {
    const gone = { mode: 'with', device_id: 'd9', path: '/x' } as const;
    const s = setting('', '/me/rift', gone, all);
    expect(s.label).toBe('指定的项目找不到了，先按自动处理');
    expect(s.checked).toEqual([]);
  });
});
