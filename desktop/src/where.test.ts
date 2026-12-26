import { describe, expect, it } from 'vitest';
import { memoryDeviceDot, memoryDeviceText } from '../../shared/memory';
import type { Category, Extension } from '../../shared/types';
import {
  belongs,
  byAddress,
  devicePlaces,
  extensionRows,
  projectNote,
  type Ruled,
  ruled,
  toggled,
  widened,
} from '../../shared/where';

const c = (over: Partial<Category> = {}): Ruled => ({
  id: 'work',
  name: '工作',
  projects: ['/app'],
  matched: ['/lib'],
  repos: [],
  devices: [],
  extensions: [],
  ways: {
    name: '小北',
    style: 'steady',
    talk: '',
    batch: '',
    worker: 'claude-code',
    worker_mode: 'auto',
    hands: 4,
    wishes: [],
  },
  ...over,
});
const own = c({
  id: 'personal',
  name: '个人',
  projects: ['/blog'],
  matched: [],
});
own.ways = { ...own.ways, name: '阿满' };

describe('where the work of a category belongs', () => {
  it('goes by what the user picked and by the address', () => {
    expect(
      ['/app', '/lib', '/blog'].map((p) => [
        belongs(c(), p),
        byAddress(c(), p),
      ]),
    ).toEqual([
      [true, false],
      [true, true],
      [false, false],
    ]);
    expect(projectNote([c(), own], c(), '/lib')).toContain('按仓库地址');
    expect(projectNote([c(), own], c(), '/blog')).toBe('现在归阿满管');
    expect(projectNote([c(), own], own, '/lib')).toBe('现在归小北管');
    expect(projectNote([c(), own], c(), '/app')).toBe('');
  });

  it('lives with a device that knows of no rules', () => {
    const old: Category = { ...c() };
    for (const k of ['matched', 'repos', 'devices', 'extensions'] as const)
      delete old[k];
    expect([ruled(old), ruled(c())]).toEqual([false, true]);
    expect([belongs(old, '/app'), belongs(old, '/lib')]).toEqual([true, false]);
    expect(widened(old, own, 'app')).toBe('');
  });

  it('asks before work may be done on more devices', () => {
    const kept = c({ devices: ['d1', 'd2'] });
    expect(widened(kept, own, 'app')).toContain('「个人」不限设备');
    expect(widened(kept, undefined, 'app')).toContain('没有归类的项目不限设备');
    expect(widened(kept, c({ devices: ['d1', 'd3'] }), 'app')).toContain(
      '能用的设备不一样',
    );
    expect(widened(kept, c({ devices: ['d1'] }), 'app')).toBe('');
    expect(widened(own, kept, 'app')).toBe('');
    expect(widened(undefined, own, 'app')).toBe('');
  });

  it('shows what a rule names even when it is not here', () => {
    expect(
      devicePlaces(c({ devices: ['d1', 'gone'] }), [
        { id: 'd1', name: 'Work' },
        { id: 'd2', name: 'Air' },
      ]).map((d) => d.name),
    ).toEqual(['Work', 'Air', '一台已经不在的设备']);
    const rows = extensionRows(c({ extensions: ['mcp:docs', 'skill:a:b'] }), [
      { kind: 'mcp', name: 'docs' },
      { kind: 'skill', name: 'docs' },
    ] as Extension[]);
    expect(rows.map((r) => [r.name, r.kind, r.on])).toEqual([
      ['a:b', '技能', true],
      ['docs', 'MCP', true],
      ['docs', '技能', false],
    ]);
    expect(toggled(['a'], 'b', true)).toEqual(['a', 'b']);
    expect(toggled(['a', 'b'], 'a', false)).toEqual(['b']);
  });

  it('says that a memory no longer goes to a device outside', () => {
    const d = { device_id: 'x', state: 'outside' } as const;
    expect(memoryDeviceText(d, true)).toContain('已停止传送');
    expect(memoryDeviceDot(d)).toBe('warn');
  });
});
