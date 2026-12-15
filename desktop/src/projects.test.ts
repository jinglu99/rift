import { describe, expect, it } from 'vitest';
import {
  TONES,
  letterIcon,
  projectLabels,
  projectNamer,
  sortProjects,
} from '../../shared/projects';
import type { Project } from '../../shared/types';

const project = (path: string, name?: string, used?: string): Project => ({
  path,
  name: name ?? path.split('/').pop()!,
  default_name: name === undefined,
  init_script: '',
  ...(used ? { last_used_at: used } : {}),
});

describe('letterIcon', () => {
  it('takes the first character, upper-casing Latin letters', () => {
    expect(letterIcon('rift').letter).toBe('R');
    expect(letterIcon('  网站').letter).toBe('网');
    expect(letterIcon('🚀 launch').letter).toBe('🚀');
    expect(letterIcon('').letter).toBe('?');
  });

  it('keeps the same color for the same name and spreads names over the palette', () => {
    expect(letterIcon('rift').tone).toBe(letterIcon('rift').tone);
    const tones = new Set(
      ['rift', 'site', 'api', 'docs', 'web', 'cli', '网站', 'b', 'c'].map(
        (n) => letterIcon(n).tone,
      ),
    );
    expect(tones.size).toBeGreaterThan(2);
    for (const t of tones) expect(t).toBeLessThan(TONES);
  });
});

describe('projectLabels', () => {
  it('adds the last two path segments only to names that repeat', () => {
    const labels = projectLabels([
      project('/a/work/app'),
      project('/a/home/app'),
      project('/a/x/site', '官网'),
      project('/a/y/other', '官网'),
      project('/a/z/rift'),
    ]);
    expect(labels.get('/a/work/app')).toBe('app · work/app');
    expect(labels.get('/a/home/app')).toBe('app · home/app');
    expect(labels.get('/a/x/site')).toBe('官网 · x/site');
    expect(labels.get('/a/y/other')).toBe('官网 · y/other');
    expect(labels.get('/a/z/rift')).toBe('rift');
  });
});

describe('sortProjects', () => {
  it('puts recently used first, then the rest by name', () => {
    const sorted = sortProjects([
      project('/p/zeta'),
      project('/p/old', undefined, '2026-12-01T00:00:00Z'),
      project('/p/alpha'),
      project('/p/new', undefined, '2026-12-14T00:00:00Z'),
    ]);
    expect(sorted.map((p) => p.path)).toEqual([
      '/p/new',
      '/p/old',
      '/p/alpha',
      '/p/zeta',
    ]);
  });
});

describe('projectNamer', () => {
  it('names a task directory after its project on that device, or nothing', () => {
    const name = projectNamer({
      '': [
        project('/me/rift', '桌面端'),
        project('/me/a/app'),
        project('/me/b/app'),
      ],
      nB: [project('/srv/rift', '服务器')],
    });
    expect(name('', '/me/rift')).toBe('桌面端');
    expect(name('nB', '/srv/rift')).toBe('服务器');
    expect(name('', '/me/a/app')).toBe('app · a/app');
    expect(name('nB', '/me/rift')).toBeUndefined();
    expect(name('', '/me/gone')).toBeUndefined();
    expect(name('nC', '/x')).toBeUndefined();
  });
});
