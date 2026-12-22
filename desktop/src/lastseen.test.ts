import { describe, expect, it } from 'vitest';
import { pack, unpack } from '../../shared/lastseen';
import type { DeviceTask } from '../../shared/state';
import type { Device, Project } from '../../shared/types';
import { unlisted } from './lastseen';
import { aTask } from './testtask';

const on = (device: string, id: string): DeviceTask => ({
  ...aTask({ id }),
  device,
  key: device ? `${device}/${id}` : id,
});
const project = (path: string, over: Partial<Project> = {}): Project => ({
  path,
  name: 'rift',
  default_name: true,
  init_script: '',
  group: { mode: 'auto' },
  ...over,
});
const name = (id: string) => ({ d1: 'Astra', d2: 'Mac mini' })[id] ?? id;

describe('what is remembered of other devices', () => {
  it('comes back the way it was, without this device', () => {
    const p = project('/srv/rift', {
      repo: 'github.com/x/rift',
      repo_dir: 'apps',
      group: { mode: 'with', device_id: 'd2', path: '/rift' },
      last_used_at: '2026-12-20T00:00:00Z',
    });
    const raw = pack(
      'u1',
      [on('', 'mine'), on('d1', 't1'), on('d2', 't1')],
      { '': [project('/mine')], d1: [p] },
      name,
    );
    const seen = unpack(raw, 'u1');
    expect(seen?.tasks).toEqual([on('d1', 't1'), on('d2', 't1')]);
    expect(seen?.projects).toEqual({ d1: [p] });
    expect(seen?.names).toEqual({ d1: 'Astra', d2: 'Mac mini' });
    expect(raw).not.toContain('/mine');
  });

  it('keeps nothing of a project that could hold a key', () => {
    const p = project('/srv/rift', {
      init_script: 'export TOKEN=sk-secret',
      agent_startup_env: {
        'claude-code': { script: 'export ANTHROPIC_API_KEY=sk-secret' },
      },
    });
    const raw = pack('u1', [], { d1: [p] }, name);
    expect(raw).not.toContain('sk-secret');
    expect(unpack(raw, 'u1')?.projects.d1[0].path).toBe('/srv/rift');
  });

  it('is not shown to another account', () => {
    const raw = pack('u1', [on('d1', 't1')], {}, name);
    expect(unpack(raw, 'u2')).toBeNull();
  });

  it.each([
    ['nothing stored', null],
    ['not JSON', '{'],
    ['another shape', '[1]'],
    ['devices missing', '{"user":"u1"}'],
    ['a device that is no object', '{"user":"u1","devices":{"d1":null}}'],
    ['no task list', '{"user":"u1","devices":{"d1":{"name":"x"}}}'],
  ])('starts empty with %s', (_what, raw) => {
    const seen = unpack(raw, 'u1');
    expect(seen?.tasks ?? []).toEqual([]);
    expect(seen?.projects ?? {}).toEqual({});
  });
});

describe('unlisted', () => {
  it('names the devices something is kept of that the list does not have', () => {
    const tasks = Object.fromEntries(
      [on('', 'mine'), on('d1', 't1'), on('d2', 't1')].map((t) => [t.key, t]),
    );
    const listed = [{ info: { device_id: 'd1' } }] as Device[];
    expect(unlisted(tasks, { '': [], d1: [], d3: [] }, listed)).toEqual([
      'd2',
      'd3',
    ]);
    expect(unlisted(tasks, {}, [])).toEqual(['d1', 'd2']);
  });
});
