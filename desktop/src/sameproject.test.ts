import { describe, expect, it } from 'vitest';
import {
  type Place,
  placeKey,
  placesOf,
  sameOn,
  sameProjects,
} from '../../shared/sameproject';
import type { DeviceTask } from '../../shared/state';
import type { Project, ProjectGroup } from '../../shared/types';
import { aTask } from './testtask';

type Over = {
  name?: string;
  repo?: string;
  dir?: string;
  group?: ProjectGroup;
};

// p is a project on a device; its name is the folder's unless given.
const p = (device: string, path: string, o: Over = {}): Place => ({
  device,
  path,
  project: {
    path,
    name: o.name ?? path.split('/').pop() ?? '',
    default_name: !o.name,
    ...(o.repo ? { repo: o.repo } : {}),
    ...(o.dir ? { repo_dir: o.dir } : {}),
    group: o.group ?? { mode: 'auto' },
  },
});
const folder = (device: string, path: string): Place => ({ device, path });
const alone: ProjectGroup = { mode: 'alone' };
const withIt = (device_id: string, path: string): ProjectGroup => ({
  mode: 'with',
  device_id,
  path,
});

// groups lists the groups by name, each with where its members are.
function groups(places: Place[], order = ['d1', 'd2', 'd3'], self = 'me') {
  const all = new Set(sameProjects(places, order, self).values());
  return Object.fromEntries(
    [...all].map((g) => [g.name, g.places.map((x) => `${x.device}:${x.path}`)]),
  );
}

describe('which projects are the same', () => {
  it.each<[string, Place[], Record<string, string[]>]>([
    [
      'the same repository, whatever the folder is called; the name is the one here',
      [
        p('d1', '/srv/rift-work', { repo: 'github.com/x/rift' }),
        p('', '/me/rift', { repo: 'github.com/x/rift' }),
      ],
      { rift: [':/me/rift', 'd1:/srv/rift-work'] },
    ],
    [
      'the name of the first device in the list when it is not here',
      [
        p('d2', '/two', { repo: 'github.com/x/rift' }),
        p('d1', '/one', { repo: 'github.com/x/rift' }),
      ],
      { one: ['d1:/one', 'd2:/two'] },
    ],
    [
      'not other folders of the same repository',
      [
        p('', '/mono/web', { repo: 'github.com/x/mono', dir: 'web' }),
        p('d1', '/mono/web', { repo: 'github.com/x/mono', dir: 'web' }),
        p('d1', '/mono/api', { repo: 'github.com/x/mono', dir: 'api' }),
      ],
      { web: [':/mono/web', 'd1:/mono/web'], api: ['d1:/mono/api'] },
    ],
    [
      'two clones on one device',
      [
        p('', '/a/rift', { repo: 'github.com/x/rift' }),
        p('', '/b/rift', { repo: 'github.com/x/rift' }),
      ],
      { rift: [':/a/rift', ':/b/rift'] },
    ],
    [
      'without a repository, the same name in any case',
      [p('', '/me/Dev'), p('d1', '/srv/dev'), folder('d2', '/home/DEV')],
      { Dev: [':/me/Dev', 'd1:/srv/dev', 'd2:/home/DEV'] },
    ],
    [
      'without a repository, the only repository of that name',
      [p('', '/me/rift', { repo: 'github.com/x/rift' }), p('d1', '/srv/rift')],
      { rift: [':/me/rift', 'd1:/srv/rift'] },
    ],
    [
      'a name any of the repository’s folders has',
      [
        p('', '/me/rift', { repo: 'github.com/x/rift' }),
        p('d1', '/srv/work', { repo: 'github.com/x/rift' }),
        folder('d2', '/home/work'),
      ],
      { rift: [':/me/rift', 'd1:/srv/work', 'd2:/home/work'] },
    ],
    [
      'not two repositories of one name, and what has none stays by itself',
      [
        p('', '/me/api', { repo: 'github.com/x/api' }),
        p('d1', '/srv/api', { repo: 'github.com/y/api' }),
        p('d2', '/home/api'),
        p('d3', '/root/api'),
      ],
      {
        'api · me/api': [':/me/api'],
        'api · srv/api': ['d1:/srv/api'],
        'api · home/api': ['d2:/home/api', 'd3:/root/api'],
      },
    ],
    [
      'not one that stands alone, by repository or by name',
      [
        p('', '/me/rift', { repo: 'github.com/x/rift', group: alone }),
        p('d1', '/srv/rift', { repo: 'github.com/x/rift' }),
        p('d2', '/me/note', { group: alone }),
        folder('d3', '/home/note'),
      ],
      {
        'rift · me/rift': [':/me/rift'],
        'rift · srv/rift': ['d1:/srv/rift'],
        'note · me/note': ['d2:/me/note'],
        'note · home/note': ['d3:/home/note'],
      },
    ],
    [
      'the one it was put with, and everything that one is the same as',
      [
        p('', '/me/site', { repo: 'github.com/x/site' }),
        p('d1', '/srv/site', { repo: 'github.com/x/site' }),
        p('d2', '/www', {
          repo: 'github.com/y/www',
          group: withIt('me', '/me/site'),
        }),
        p('d3', '/www', { repo: 'github.com/y/www' }),
      ],
      {
        site: [':/me/site', 'd1:/srv/site', 'd2:/www'],
        www: ['d3:/www'],
      },
    ],
    [
      'one that stands alone, when put with it',
      [
        p('', '/a', { group: alone }),
        p('d1', '/b', { group: withIt('me', '/a') }),
      ],
      { a: [':/a', 'd1:/b'] },
    ],
    [
      'along a chain, and around in a circle',
      [
        p('d1', '/a', { group: withIt('d2', '/b') }),
        p('d2', '/b', { group: withIt('d3', '/c') }),
        p('d3', '/c'),
        p('d1', '/x', { group: withIt('d2', '/y') }),
        p('d2', '/y', { group: withIt('d3', '/z') }),
        p('d3', '/z', { group: withIt('d1', '/x') }),
        p('', '/in', { group: withIt('d2', '/y') }),
      ],
      {
        a: ['d1:/a', 'd2:/b', 'd3:/c'],
        in: [':/in', 'd1:/x', 'd2:/y', 'd3:/z'],
      },
    ],
    [
      'those put with one another, and everything one of them is the same as',
      [
        p('', '/me/rift', {
          repo: 'github.com/x/rift',
          group: withIt('d1', '/srv/rift'),
        }),
        p('d1', '/srv/rift', {
          repo: 'github.com/x/rift',
          group: withIt('me', '/me/rift'),
        }),
        p('d2', '/www/rift', { repo: 'github.com/x/rift' }),
        folder('d3', '/home/rift'),
      ],
      {
        rift: [':/me/rift', 'd1:/srv/rift', 'd2:/www/rift', 'd3:/home/rift'],
      },
    ],
    [
      'the first of two that were put with one another, when they are different repositories',
      [
        p('d2', '/b', { repo: 'github.com/y/b', group: withIt('d1', '/a') }),
        p('d1', '/a', { repo: 'github.com/x/a', group: withIt('d2', '/b') }),
        p('d3', '/a', { repo: 'github.com/x/a' }),
        p('d3', '/b', { repo: 'github.com/y/b' }),
      ],
      { a: ['d1:/a', 'd2:/b', 'd3:/a'], b: ['d3:/b'] },
    ],
    [
      'a folder of the name of two that were put with one another',
      [
        p('d1', '/a/rift', {
          repo: 'github.com/x/rift',
          group: withIt('d2', '/b/rift'),
        }),
        p('d2', '/b/rift', {
          repo: 'github.com/x/rift',
          group: withIt('d1', '/a/rift'),
        }),
        folder('d3', '/home/rift'),
      ],
      { rift: ['d1:/a/rift', 'd2:/b/rift', 'd3:/home/rift'] },
    ],
    [
      'by itself, as if left to Rift, when what it was put with is gone or is itself',
      [
        p('', '/me/rift', {
          repo: 'github.com/x/rift',
          group: withIt('d9', '/gone'),
        }),
        p('d1', '/srv/rift', {
          repo: 'github.com/x/rift',
          group: withIt('d1', '/srv/rift'),
        }),
      ],
      { rift: [':/me/rift', 'd1:/srv/rift'] },
    ],
    [
      'not a repository that stands alone, for a folder of its name',
      [
        p('', '/me/rift', { repo: 'github.com/x/rift', group: alone }),
        p('d1', '/srv/rift', { repo: 'github.com/y/rift' }),
        folder('d2', '/home/rift'),
      ],
      {
        'rift · me/rift': [':/me/rift'],
        'rift · srv/rift': ['d1:/srv/rift', 'd2:/home/rift'],
      },
    ],
    [
      'the repository of its name that was not put elsewhere',
      [
        p('', '/me/site'),
        p('d1', '/a/www', {
          repo: 'github.com/a/www',
          group: withIt('me', '/me/site'),
        }),
        p('d2', '/b/www', { repo: 'github.com/b/www' }),
        folder('d3', '/c/www'),
      ],
      {
        site: [':/me/site', 'd1:/a/www'],
        www: ['d2:/b/www', 'd3:/c/www'],
      },
    ],
    [
      'the only repository of that name in any case',
      [p('', '/me/Rift', { repo: 'github.com/x/rift' }), p('d1', '/srv/rift')],
      { Rift: [':/me/Rift', 'd1:/srv/rift'] },
    ],
    [
      'the name of a project rather than of a folder that is none',
      [folder('', '/a/RIFT'), p('', '/b/rift')],
      { rift: [':/b/rift', ':/a/RIFT'] },
    ],
    [
      'the name on a listed device rather than on one that is not',
      [
        p('d0', '/zero', { repo: 'github.com/x/rift' }),
        p('d3', '/three', { repo: 'github.com/x/rift' }),
      ],
      { three: ['d3:/three', 'd0:/zero'] },
    ],
  ])('%s', (_what, places, want) => {
    expect(groups(places)).toEqual(want);
    // Whichever device answers first.
    expect(groups([...places].reverse())).toEqual(want);
  });

  it('keeps a group’s key when a device of it goes away', () => {
    const here = p('', '/me/rift', { repo: 'github.com/x/rift' });
    const there = p('d1', '/srv/rift', { repo: 'github.com/x/rift' });
    const key = (places: Place[]) =>
      sameProjects(places, [], 'me').get(placeKey('', '/me/rift'))?.key;
    expect(key([here])).toBe(key([there, here]));
    expect(key([here])).not.toBe(key([p('', '/me/rift', { group: alone })]));
  });

  it('knows whether a folder of the group is a project', () => {
    const of = (places: Place[]) =>
      [...new Set(sameProjects(places, [], 'me').values())].map(
        (g) => g.project,
      );
    expect(of([folder('d1', '/x')])).toEqual([false]);
    expect(of([folder('d1', '/x'), p('d2', '/x')])).toEqual([true]);
  });

  it('treats a project of an older riftd, which says nothing of groups, as left to Rift', () => {
    const { group: _, ...old } = p('d1', '/srv/rift').project as Project;
    expect(
      groups([
        { device: 'd1', path: '/srv/rift', project: old as Project },
        p('', '/me/rift', { repo: 'github.com/x/rift' }),
      ]),
    ).toEqual({ rift: [':/me/rift', 'd1:/srv/rift'] });
  });
});

describe('placesOf', () => {
  it('takes every project, and the folders only tasks know', () => {
    const t = (device: string, over: Partial<DeviceTask>): DeviceTask => ({
      ...aTask(over),
      device,
      key: `${device}/${over.id ?? 't'}`,
    });
    const rift = p('d1', '/srv/rift').project as Project;
    const got = placesOf(
      [
        t('d1', { workdir: '/srv/rift' }),
        t('d1', { workdir: '/trees/x', worktree_of: '/srv/rift' }),
        t('d1', { workdir: '/srv/old' }),
        t('d1', { workdir: '/srv/old', id: 't2' }),
        t('d1', { workdir: '/chats/1', chat: true }),
      ],
      { d1: [rift], d2: undefined },
    );
    expect(got).toEqual([
      { device: 'd1', path: '/srv/rift', project: rift },
      { device: 'd1', path: '/srv/old' },
    ]);
  });
});

describe('sameOn', () => {
  const of = (o: Over = {}, path = '/home/me/rift') => p('', path, o).project!;
  const there = (...list: [string, Over][]) =>
    list.map(([path, o]) => p('d1', path, o).project!);

  it('goes by the repository and the folder in it, whatever the name', () => {
    const list = there(
      ['/srv/rift', { repo: 'github.com/other/rift' }],
      ['/srv/web', { repo: 'github.com/me/mono', dir: 'web' }],
      ['/srv/api', { repo: 'github.com/me/mono', dir: 'api' }],
    );
    expect(sameOn(of({ repo: 'github.com/me/mono', dir: 'api' }), list)).toBe(
      '/srv/api',
    );
    expect(sameOn(of({ repo: 'github.com/me/mono' }), list)).toBeUndefined();
    expect(sameOn(of(), list)).toBeUndefined();
  });

  it('goes by the name when neither has a repository, unless several have it', () => {
    const list = there(['/srv/Rift', {}], ['/srv/web', {}]);
    expect(sameOn(of(), list)).toBe('/srv/Rift');
    expect(
      sameOn(of(), [...list, ...there(['/old/rift', {}])]),
    ).toBeUndefined();
  });

  it('leaves alone what the user set apart', () => {
    const repo = 'github.com/me/rift';
    expect(
      sameOn(of({ repo, group: alone }), there(['/srv/rift', { repo }])),
    ).toBeUndefined();
    expect(
      sameOn(of({ repo }), there(['/srv/rift', { repo, group: alone }])),
    ).toBeUndefined();
  });
});
