import { describe, expect, it } from 'vitest';
import { COLLAPSED_KEY, loadCollapsed, toggleCollapsed } from './collapse';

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

describe('collapsed groups', () => {
  it('starts with everything open', () => {
    expect(loadCollapsed(memory()).size).toBe(0);
  });

  it('remembers what was folded across loads', () => {
    const s = memory();
    let c = toggleCollapsed(s, loadCollapsed(s), 'dev:nA');
    c = toggleCollapsed(s, c, 'dir::/w');
    expect([...loadCollapsed(s)].sort()).toEqual(['dev:nA', 'dir::/w']);
    c = toggleCollapsed(s, c, 'dev:nA');
    expect([...loadCollapsed(s)]).toEqual(['dir::/w']);
    expect(c.has('dev:nA')).toBe(false);
  });

  it('ignores a broken saved value', () => {
    for (const bad of ['not json', '{"a":1}', '[1,"x"]']) {
      expect([...loadCollapsed(memory({ [COLLAPSED_KEY]: bad }))]).toEqual(
        bad === '[1,"x"]' ? ['x'] : [],
      );
    }
  });

  it('keeps working when storage refuses to save', () => {
    const s = {
      getItem: () => null,
      setItem: () => {
        throw new Error('quota');
      },
    };
    expect(toggleCollapsed(s, new Set(), 'dev:').has('dev:')).toBe(true);
  });
});
