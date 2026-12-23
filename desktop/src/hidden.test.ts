import { describe, expect, it } from 'vitest';
import { placesOf, sameProjects } from '../../shared/sameproject';
import type { Project } from '../../shared/types';
import {
  HIDDEN_KEY,
  hiddenKey,
  loadHidden,
  setHidden,
  wholeProject,
} from '../../shared/hidden';
import { aTask } from './testtask';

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

describe('hidden projects', () => {
  it('starts with nothing hidden', () => {
    expect(loadHidden(memory()).size).toBe(0);
  });

  it('remembers hidden projects across loads and can unhide them', () => {
    const s = memory();
    const a = hiddenKey('', '/w/a');
    const b = hiddenKey('nB', '/w/b');
    let h = setHidden(s, loadHidden(s), a, true);
    h = setHidden(s, h, b, true);
    expect([...loadHidden(s)].sort()).toEqual([a, b].sort());
    h = setHidden(s, h, a, false);
    expect([...loadHidden(s)]).toEqual([b]);
    expect(h.has(a)).toBe(false);
  });

  it('keys a project by device and path, the same as its sidebar group', () => {
    expect(hiddenKey('', '/w')).toBe('dir::/w');
    expect(hiddenKey('nA', '/w')).not.toBe(hiddenKey('', '/w'));
  });

  it('falls back to nothing hidden when the saved value is broken', () => {
    for (const bad of ['not json', '{"a":1}', 'null', '"x"']) {
      expect(loadHidden(memory({ [HIDDEN_KEY]: bad })).size).toBe(0);
    }
    expect([...loadHidden(memory({ [HIDDEN_KEY]: '[1,"dir::/w"]' }))]).toEqual([
      'dir::/w',
    ]);
  });

  it('keeps working when storage refuses to save', () => {
    const s = {
      getItem: () => null,
      setItem: () => {
        throw new Error('quota');
      },
    };
    expect(setHidden(s, new Set(), 'dir::/w', true).has('dir::/w')).toBe(true);
  });

  it('comes back as a whole, with the folders settings does not list', () => {
    const at = (path: string) => ({ path, name: 'rift' }) as Project;
    const shared = { ...aTask({ workdir: '/home/rift' }), device: 'd2' };
    const same = sameProjects(
      placesOf([{ ...shared, key: 'd2/t1' }], {
        '': [at('/me/rift'), { ...at('/me/x'), name: 'x' }],
        d1: [at('/srv/rift')],
      }),
      ['', 'd1', 'd2'],
      'me',
    );
    const place = (p: { device: string; path: string }) =>
      hiddenKey(p.device, p.path);
    expect(
      wholeProject(same, { device: 'd1', path: '/srv/rift' }).map(place),
    ).toEqual(['dir::/me/rift', 'dir:d1:/srv/rift', 'dir:d2:/home/rift']);
    const gone = { device: 'd1', path: '/gone' };
    expect(wholeProject(same, gone)).toEqual([gone]);
  });
});
