import { describe, expect, it } from 'vitest';
import {
  keysOf,
  markKeys,
  marksOf,
  mutedPlaces,
  newestMarks,
  withMuted,
  withNames,
} from '../../shared/projectmarks';
import type { ListedProject } from '../../shared/projects';
import type { Place } from '../../shared/sameproject';
import { EventCursor } from '../../shared/sse';
import { initialState, reduce, type State } from '../../shared/state';

const project = (path: string, more: Partial<ListedProject> = {}) =>
  ({
    path,
    name: path.split('/').pop()!,
    default_name: true,
    group: { mode: 'auto' },
    ...more,
  }) as ListedProject;
const at = (
  device: string,
  path: string,
  more?: Partial<ListedProject>,
): Place => ({
  device,
  path,
  project: project(path, more),
});
const web = { repo: 'github.com/me/web' };

describe('what a project goes by on all devices', () => {
  it('is its repository, and never just its name', () => {
    const keys = markKeys(
      [
        at('', '/code/web', web),
        at('box', '/srv/site', web),
        at('box', '/srv/api', { ...web, repo_dir: 'api' }),
        at('', '/notes'),
        at('box', '/notes'),
        { device: 'box', path: '/tmp/x' },
      ],
      'desk',
    );
    expect(Object.fromEntries(keys)).toEqual({
      'dir::/code/web': 'repo:github.com/me/web#',
      'dir:box:/srv/site': 'repo:github.com/me/web#',
      'dir:box:/srv/api': 'repo:github.com/me/web#api',
      'dir::/notes': 'dir:desk:/notes',
      'dir:box:/notes': 'dir:box:/notes',
      'dir:box:/tmp/x': 'dir:box:/tmp/x',
    });
  });

  it('follows whom the user put it with, and is its own when put apart', () => {
    const keys = markKeys(
      [
        at('', '/code/web', web),
        at('box', '/copy', {
          group: { mode: 'with', device_id: 'desk', path: '/code/web' },
        }),
        at('rack', '/web', { ...web, group: { mode: 'alone' } }),
        at('rack', '/old', {
          group: { mode: 'with', device_id: 'gone', path: '/x' },
        }),
      ],
      'desk',
    );
    expect(keys.get('dir:box:/copy')).toBe('repo:github.com/me/web#');
    expect(keys.get('dir:rack:/web')).toBe('dir:rack:/web');
    expect(keys.get('dir:rack:/old')).toBe('dir:rack:/old');
  });
});

describe('what the user wants to hear nothing of', () => {
  const keys = markKeys(
    [at('', '/web', web), at('box', '/site', web), at('box', '/notes')],
    'desk',
  );

  it('is as this client had it until they say something', () => {
    const own = new Set(['dir:box:/site', 'dir:box:/notes', 'dir:off:/x']);
    expect(mutedPlaces(keys, marksOf([]), own)).toEqual(own);
  });

  it('is what they said last on any device, whatever this client had', () => {
    const own = new Set(['dir:box:/notes']);
    const marks = marksOf([
      { project: 'repo:github.com/me/web#', muted: true, rev: 5 },
      { project: 'dir:box:/notes', muted: false, rev: 5 },
      { project: 'repo:elsewhere#', muted: true, rev: 5 },
    ]);
    expect([...mutedPlaces(keys, marks, own)].sort()).toEqual([
      'dir::/web',
      'dir:box:/site',
    ]);
    const off = withMuted(marks, ['repo:github.com/me/web#'], false);
    expect(mutedPlaces(keys, off, own).size).toBe(0);
  });

  it('is told once for a project on several devices', () => {
    expect(
      keysOf(
        [
          { device: '', path: '/web' },
          { device: 'box', path: '/site' },
          { device: 'box', path: '/unknown' },
        ],
        keys,
      ),
    ).toEqual(['repo:github.com/me/web#']);
  });
});

it('takes the word of whichever device knows more', () => {
  const p = 'repo:a#';
  expect(
    newestMarks([
      [{ project: p, muted: true, rev: 9 }],
      [
        { project: p, muted: false, rev: 7 },
        { project: 'repo:b#', name: 'b', rev: 1 },
      ],
    ]),
  ).toEqual([
    { project: p, muted: true, rev: 9 },
    { project: 'repo:b#', name: 'b', rev: 1 },
  ]);
});

it('calls projects of devices that are off by the name they got meanwhile', () => {
  const projects = {
    '': [project('/web', { ...web, name: '新名字' })],
    off: [project('/site', { ...web, name: '旧名字' }), project('/notes')],
    box: [project('/w', { ...web, name: 'older riftd' })],
  };
  const online = (d: string) => d !== 'off';
  const named = (name: string) =>
    withNames(
      projects,
      marksOf([{ project: 'repo:github.com/me/web#', name, rev: 1 }]),
      'desk',
      online,
    );
  expect(named('新名字').off.map((p) => p.name)).toEqual(['新名字', 'notes']);
  expect(named('新名字').box[0].name).toBe('older riftd');
  expect(named('').off[0].name).toBe('site');
  expect(withNames(projects, marksOf([]), 'desk', online)).toBe(projects);
});

it('counts what may have changed, but not the first time a device is heard', () => {
  let s: State = initialState;
  const cursor = new EventCursor((n) => {
    s = reduce(s, { type: 'notice', notice: { ...n, device: 'box' } });
  });
  cursor.feed('event: synced\ndata: {}\n\n');
  expect(s.marked).toEqual({ box: 0 });
  cursor.feed('event: projects\ndata: {}\n\n');
  expect(s.marked).toEqual({ box: 1 });
  cursor.feed('event: synced\ndata: {}\n\n');
  expect(s.marked).toEqual({ box: 2 });
});
