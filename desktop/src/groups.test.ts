import { describe, expect, it } from 'vitest';
import { dirName, groupTasks, type DeviceTask } from '../../shared/state';
import type { Task } from '../../shared/types';

const task = (
  device: string,
  id: string,
  workdir: string,
  updated: string,
  status: Task['status'] = 'idle',
): DeviceTask => ({
  id,
  title: id,
  agent: 'claude-code',
  workdir,
  permission_mode: 'ask',
  status,
  agent_session_id: '',
  model: '',
  created_at: '2026-12-14T08:00:00Z',
  updated_at: `2026-12-14T${updated}:00Z`,
  last_seq: 0,
  last_error: '',
  device,
  key: device ? `${device}/${id}` : id,
});

const names: Record<string, string> = { '': '本机', nA: 'mbp', nB: 'box' };
const name = (d: string) => names[d] ?? d;

const shape = (tasks: DeviceTask[], order: string[]) =>
  groupTasks(tasks, order, name).map((g) => [
    g.name,
    g.dirs.map((d) => [d.name, d.tasks.map((t) => t.id)]),
  ]);

describe('groupTasks', () => {
  it('files a worktree task under the project it was made from', () => {
    const wt = {
      ...task('', 'w', '/home/me/Rift/worktrees/rift-abc123/rift-x', '10:00'),
      worktree_of: '/Users/me/rift',
      branch: 'rift/x',
    };
    expect(shape([task('', 'a', '/Users/me/rift', '09:00'), wt], [])).toEqual([
      ['本机', [['rift', ['w', 'a']]]],
    ]);
    const [dir] = groupTasks([wt], [], name)[0].dirs;
    expect(dir.workdir).toBe('/Users/me/rift');
  });

  it('groups by device, then working directory', () => {
    expect(
      shape(
        [
          task('nA', 'a', '/src/rift', '09:00'),
          task('', 'b', '/Users/me/rift', '08:00'),
          task('nA', 'c', '/src/web', '10:00'),
          task('nA', 'd', '/src/rift', '07:00'),
        ],
        ['nA'],
      ),
    ).toEqual([
      ['本机', [['rift', ['b']]]],
      [
        'mbp',
        [
          ['web', ['c']],
          ['rift', ['a', 'd']],
        ],
      ],
    ]);
  });

  it('puts this device first, then the device list order, then unknown devices', () => {
    const groups = groupTasks(
      [
        task('zz', 'u', '/w', '12:00'),
        task('nA', 'a', '/w', '11:00'),
        task('nB', 'b', '/w', '10:00'),
        task('', 'l', '/w', '08:00'),
      ],
      ['nB', 'nA'],
      name,
    );
    expect(groups.map((g) => [g.device, g.name])).toEqual([
      ['', '本机'],
      ['nB', 'box'],
      ['nA', 'mbp'],
      ['zz', 'zz'],
    ]);
  });

  it('orders directories by their latest task and tasks newest first', () => {
    const [g] = groupTasks(
      [
        task('', 'old', '/a', '08:00'),
        task('', 'mid', '/b', '09:00'),
        task('', 'new', '/a', '10:00'),
        task('', 'x', '/b', '07:00'),
      ],
      [],
      name,
    );
    expect(g.dirs.map((d) => [d.workdir, d.tasks.map((t) => t.id)])).toEqual([
      ['/a', ['new', 'old']],
      ['/b', ['mid', 'x']],
    ]);
  });

  it('counts tasks waiting for you per device and directory', () => {
    const [g] = groupTasks(
      [
        task('', 'a', '/a', '08:00', 'waiting'),
        task('', 'b', '/a', '09:00', 'running'),
        task('', 'c', '/b', '10:00', 'waiting'),
        task('', 'd', '/b', '11:00', 'error'),
      ],
      [],
      name,
    );
    expect(g.waiting).toBe(2);
    expect(g.dirs.map((d) => [d.workdir, d.waiting])).toEqual([
      ['/b', 1],
      ['/a', 1],
    ]);
  });

  it('gives each group a stable key unique across devices', () => {
    const groups = groupTasks(
      [task('', 'a', '/w', '08:00'), task('nA', 'b', '/w', '08:00')],
      ['nA'],
      name,
    );
    const keys = groups.flatMap((g) => [g.key, ...g.dirs.map((d) => d.key)]);
    expect(new Set(keys).size).toBe(4);
  });

  it('returns nothing for no tasks', () => {
    expect(groupTasks([], ['nA'], name)).toEqual([]);
  });
});

describe('dirName', () => {
  it.each([
    ['/Users/me/rift', 'rift'],
    ['/Users/me/rift/', 'rift'],
    ['C:\\code\\web', 'web'],
    ['/', '/'],
    ['', '未知目录'],
  ])('%s -> %s', (path, want) => {
    expect(dirName(path)).toBe(want);
  });
});

describe('groupTasks with project names', () => {
  it('titles directories by their project and falls back to the directory name', () => {
    const projects: Record<string, string> = {
      '/me/rift': '桌面端',
      'nB|/srv/rift': '服务器',
    };
    const groups = groupTasks(
      [
        task('', 'a', '/me/rift', '09:00'),
        task('', 'b', '/me/old', '08:00'),
        task('nB', 'c', '/srv/rift', '07:00'),
      ],
      ['nB'],
      name,
      (device, dir) => projects[device ? `${device}|${dir}` : dir],
    );
    expect(
      groups.flatMap((g) => g.dirs.map((d) => [d.name, d.project, d.workdir])),
    ).toEqual([
      ['桌面端', true, '/me/rift'],
      ['old', false, '/me/old'],
      ['服务器', true, '/srv/rift'],
    ]);
  });
});
