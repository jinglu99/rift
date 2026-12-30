import { calledOn } from '../../shared/bosswork';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  departed,
  Keeper,
  LAST_SEEN_KEY,
  pack,
  type Store,
  unlisted,
  unpack,
} from '../../shared/lastseen';
import type { DeviceTask } from '../../shared/state';
import type { AccessibleDevice, Device, Project } from '../../shared/types';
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
    const { init_script: _, ...listed } = p;
    expect(seen?.projects).toEqual({ d1: [listed] });
    expect(seen?.names).toEqual({ d1: 'Astra', d2: 'Mac mini' });
    expect(raw).not.toContain('/mine');
  });

  it('has what the board called a task, until its device says so again', () => {
    const raw = pack('u1', [on('d1', 't1'), on('d1', 't2')], {}, name, (id) =>
      id === 't1' ? '文章列表按标签筛选' : undefined,
    );
    const seen = unpack(raw, 'u1')!;
    expect(seen.tasks.map((t) => t.called)).toEqual([
      '文章列表按标签筛选',
      undefined,
    ]);
    expect(seen.tasks.map((t) => calledOn(t))).toEqual([
      '文章列表按标签筛选',
      seen.tasks[1].title,
    ]);
    expect(calledOn(seen.tasks[0], { title: '改过的' })).toBe('改过的');
    // Stored again while the device is still away, it is not lost.
    expect(pack('u1', seen.tasks, {}, name)).toBe(raw);
  });

  it('has what was finished then, which is not over for being out of sight', () => {
    const tasks = [on('d1', 't1'), on('d1', 't2')];
    const raw = pack('u1', tasks, {}, name, undefined, (id) => id === 't1');
    const seen = unpack(raw, 'u1')!;
    expect(seen.tasks.map((t) => t.unchecked)).toEqual([true, undefined]);
    expect(pack('u1', seen.tasks, {}, name)).toBe(raw);
    // Its device came back, and it was ended there.
    const over = unpack(
      pack('u1', seen.tasks, {}, name, undefined, () => false),
      'u1',
    )!;
    expect(over.tasks[0].unchecked).toBeUndefined();
  });

  // A form filled from what is kept must not pass for the project itself: saving it would empty both on the device.
  it('keeps nothing of a project that could hold a key', () => {
    const p = project('/srv/rift', {
      init_script: 'export TOKEN=sk-secret',
      agent_startup_env: {
        'claude-code': { script: 'export ANTHROPIC_API_KEY=sk-secret' },
      },
    });
    const raw = pack('u1', [], { d1: [p] }, name);
    expect(raw).not.toContain('sk-secret');
    const [kept] = unpack(raw, 'u1')?.projects.d1 ?? [];
    expect(kept.path).toBe('/srv/rift');
    expect(kept).not.toHaveProperty('init_script');
    expect(kept).not.toHaveProperty('agent_startup_env');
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

describe('departed', () => {
  const listed = (...ids: string[]) =>
    ids.map((device_id) => ({ device_id }) as AccessibleDevice);

  it('is who the server does not list any more', () => {
    expect(departed(['d1', 'd2'], listed('d2', 'd3'))).toEqual(['d1']);
    expect(departed(['d1'], [])).toEqual(['d1']);
  });

  it('is nobody while the server has not answered', () => {
    expect(departed(['d1', 'd2'], null)).toEqual([]);
  });
});

describe('Keeper', () => {
  const kept = (...tasks: DeviceTask[]) => pack('u1', tasks, {}, name);
  function memory(raw?: string) {
    const data = new Map(raw ? [[LAST_SEEN_KEY, raw]] : []);
    return {
      raw: () => data.get(LAST_SEEN_KEY),
      getItem: vi.fn((k: string) => data.get(k) ?? null),
      setItem: vi.fn((k: string, v: string) => void data.set(k, v)),
      removeItem: vi.fn((k: string) => void data.delete(k)),
    } satisfies Store & { raw: () => string | undefined };
  }
  beforeEach(() => void vi.useFakeTimers());
  afterEach(() => void vi.useRealTimers());

  it('gives back what is kept, and stores the latest a moment after it changed', async () => {
    const s = memory(kept(on('d1', 't1')));
    const k = new Keeper(s);
    expect((await k.open('u1'))?.tasks).toEqual([on('d1', 't1')]);
    k.changed((user) => pack(user, [on('d1', 't2')], {}, name));
    k.changed((user) => pack(user, [on('d1', 't3')], {}, name));
    expect(s.setItem).not.toHaveBeenCalled();
    vi.advanceTimersByTime(2_000);
    expect(s.setItem).toHaveBeenCalledTimes(1);
    expect(s.raw()).toBe(kept(on('d1', 't3')));
    k.changed((user) => pack(user, [], {}, name));
    vi.advanceTimersByTime(2_000);
    expect(s.raw()).toBe(kept());
  });

  it('stores what waits at once when the window is about to go', async () => {
    const s = memory();
    const k = new Keeper(s);
    await k.open('u1');
    k.changed((user) => pack(user, [on('d1', 't1')], {}, name));
    k.flush();
    expect(s.raw()).toBe(kept(on('d1', 't1')));
    k.flush();
    vi.advanceTimersByTime(2_000);
    expect(s.setItem).toHaveBeenCalledTimes(1);
    k.changed((user) => pack(user, [], {}, name));
    vi.advanceTimersByTime(2_000);
    expect(s.raw()).toBe(kept());
  });

  it('does not store the same twice', async () => {
    const s = memory();
    const k = new Keeper(s);
    await k.open('u1');
    for (let i = 0; i < 2; i++) {
      k.changed((user) => pack(user, [on('d1', 't1')], {}, name));
      vi.advanceTimersByTime(2_000);
    }
    expect(s.setItem).toHaveBeenCalledTimes(1);
  });

  it('keeps nothing where there is no store', async () => {
    const k = new Keeper(null);
    expect(await k.open('u1')).toBeNull();
    k.changed(() => {
      throw new Error('asked for it');
    });
    vi.advanceTimersByTime(2_000);
  });

  it('forgets the list when nobody is logged in, also one about to be stored', async () => {
    const s = memory(kept(on('d1', 't1')));
    const k = new Keeper(s);
    await k.open('u1');
    k.changed(() => kept(on('d1', 't2')));
    expect(await k.open('')).toBeNull();
    k.changed(() => kept(on('d1', 't2')));
    vi.advanceTimersByTime(4_000);
    expect(s.raw()).toBeUndefined();
  });

  it('does not store before it has read, which would lose what it was to give back', async () => {
    let read: (raw: string | null) => void = () => {};
    const s = memory();
    s.getItem.mockReturnValue(
      new Promise((done) => (read = done)) as unknown as string,
    );
    const k = new Keeper(s);
    const got = k.open('u1');
    k.changed((user) => pack(user, [on('d2', 't9')], {}, name));
    vi.advanceTimersByTime(4_000);
    k.flush();
    expect(s.setItem).not.toHaveBeenCalled();
    read(kept(on('d1', 't1')));
    expect((await got)?.tasks).toEqual([on('d1', 't1')]);
    vi.advanceTimersByTime(2_000);
    expect(s.raw()).toBe(kept(on('d2', 't9')));
  });

  it('gives nothing to somebody who logged out while it was reading', async () => {
    const s = memory(kept(on('d1', 't1')));
    const k = new Keeper(s);
    const first = k.open('u1');
    const second = k.open('');
    expect(await first).toBeNull();
    expect(await second).toBeNull();
    k.changed(() => kept(on('d1', 't1')));
    vi.advanceTimersByTime(2_000);
    expect(s.raw()).toBeUndefined();
  });

  it('goes on without a store that fails', async () => {
    const no = () => {
      throw new Error('full');
    };
    const k = new Keeper({ getItem: no, setItem: no, removeItem: no });
    expect(await k.open('u1')).toBeNull();
    k.changed(() => kept());
    vi.advanceTimersByTime(2_000);
    expect(await k.open('')).toBeNull();
  });
});
