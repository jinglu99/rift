import { describe, expect, it } from 'vitest';
import { firstRows, recentRows } from '../../shared/recent';
import {
  asRecentHours,
  recentChoices,
  sessionList,
} from '../../shared/sessionlist';
import { freshSeen, see } from '../../shared/seen';
import { placeKey, placesOf, sameProjects } from '../../shared/sameproject';
import type { DeviceTask } from '../../shared/state';
import type { Task } from '../../shared/types';
import { aTask } from './testtask';

const now = new Date('2026-12-22T17:00:00Z');
const ago = (minutes: number) =>
  new Date(now.getTime() - minutes * 60_000).toISOString();
const day = 24 * 60;

type Over = Partial<Task> & { on?: string };
// t is a task named by its id that was last active so many minutes ago.
const t = (id: string, min: number, { on = '', ...over }: Over = {}) => ({
  ...aTask({
    id,
    title: id,
    workdir: '/rift',
    created_at: ago(30 * day),
    updated_at: ago(min),
    ...over,
  }),
  device: on,
  key: on ? `${on}/${id}` : id,
});

const lay = (
  tasks: DeviceTask[],
  hidden: ReadonlySet<string> = new Set(),
  sort: 'activity' | 'created' = 'activity',
) => {
  const list = sessionList({
    tasks,
    archived: false,
    view: { group: 'project', sort },
    me: 'u_me',
    online: (d) => d !== 'd2',
    same: sameProjects(placesOf(tasks, {}), ['', 'd2'], 'me'),
    hidden,
    order: ['', 'd2'],
    deviceName: (d) => d,
    expanded: new Set(),
    limit: 5,
    recentHours: 2,
    // Everything up to a week ago was looked at.
    seen: freshSeen('u_me', now.getTime() - 7 * day * 60_000),
    now,
  });
  return recentRows(list, hidden);
};
const ids = (rows: { task: DeviceTask }[]) => rows.map((r) => r.task.key);

describe('recentRows', () => {
  it('are what runs, what was not looked at and what is pinned, each once, by when they were last active', () => {
    const rows = lay([
      t('old pin', 20 * day, { pinned_at: ago(1) }),
      t('runs', 30, { status: 'running' }),
      t('unseen', 5 * day),
      t('pinned just now', 10, { pinned_at: ago(9 * day) }),
      t('old', 9 * day),
      t('waits', 1, { status: 'waiting' }),
      t('waits, pinned', 2, { status: 'waiting', pinned_at: ago(1) }),
    ]);
    expect(ids(rows)).toEqual(['pinned just now', 'runs', 'unseen', 'old pin']);
    expect(rows[0].project).toBe('rift');
  });

  it('leave out what runs on a device that is offline, but not what is pinned there', () => {
    expect(
      ids(
        lay([
          t('runs', 1, { on: 'd2', status: 'running' }),
          t('pin', 2, { on: 'd2', pinned_at: ago(1) }),
        ]),
      ),
    ).toEqual(['d2/pin']);
  });

  it('leave out a hidden project, but not what is pinned in it or a chat', () => {
    const tasks = [
      t('hidden', 1),
      t('pin', 2, { pinned_at: ago(1) }),
      t('other', 3, { workdir: '/dev' }),
      t('chat', 4, { chat: true, workdir: '/chats/a' }),
    ];
    const hidden = new Set([placeKey('', '/rift'), placeKey('', '/chats/a')]);
    expect(ids(lay(tasks, hidden))).toEqual(['pin', 'other', 'chat']);
  });

  it('go by activity and say so also when the list goes by creation', () => {
    const rows = lay(
      [t('b', 20), t('a', 10, { created_at: ago(40 * day) })],
      undefined,
      'created',
    );
    expect(ids(rows)).toEqual(['a', 'b']);
    expect(rows[0].time).toBe(ago(10));
  });
});

describe('how long a task stays after it was open', () => {
  const recent = (recentHours: number, opened: number) => {
    const a = t('a', 9 * day);
    const seen = freshSeen('u_me', now.getTime() - 7 * day * 60_000);
    return sessionList({
      tasks: [a],
      archived: false,
      view: { group: 'project', sort: 'activity' },
      me: 'u_me',
      online: () => true,
      same: new Map(),
      hidden: new Set(),
      order: [''],
      deviceName: (d) => d,
      expanded: new Set(),
      limit: 5,
      recentHours,
      seen: see(seen, [a], now.getTime() - opened * 60_000),
      now,
    }).recent.length;
  };

  it.each([
    [0.5, 29, 1],
    [0.5, 31, 0],
    [2, 119, 1],
    [2, 121, 0],
    [72, 3 * day - 1, 1],
    [72, 3 * day + 1, 0],
  ])('with %s hours, opened %s minutes ago: %s', (hours, opened, n) => {
    expect(recent(hours, opened)).toBe(n);
  });

  it('is two hours until one of the choices was made', () => {
    for (const bad of [null, undefined, '8', 5, -1, {}, NaN])
      expect(asRecentHours(bad)).toBe(2);
    for (const [hours] of recentChoices)
      expect(asRecentHours(hours)).toBe(hours);
  });
});

describe('firstRows', () => {
  it('are the first four and every pinned one, in the same order', () => {
    const rows = lay([
      ...[1, 2, 3, 4, 5, 6].map((n) => t(`t${n}`, n)),
      t('pin', 3 * day, { pinned_at: ago(1) }),
    ]);
    expect(ids(firstRows(rows, 'u_me'))).toEqual([
      't1',
      't2',
      't3',
      't4',
      'pin',
    ]);
    expect(firstRows(rows.slice(0, 4), 'u_me')).toHaveLength(4);
  });
});
