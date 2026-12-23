import { describe, expect, it } from 'vitest';
import { loadDefaultMode, saveDefaultMode } from '../../shared/defaultmode';

describe('the default permission mode', () => {
  it('is kept, and is 自动 for anything it does not know', () => {
    const box = new Map<string, string>();
    const s = {
      getItem: (k: string) => box.get(k) ?? null,
      setItem: (k: string, v: string) => void box.set(k, v),
    };
    expect(loadDefaultMode(s)).toBe('auto');
    saveDefaultMode(s, 'all');
    expect(loadDefaultMode(s)).toBe('all');
    box.set([...box.keys()][0], 'yolo');
    expect(loadDefaultMode(s)).toBe('auto');
  });

  it('falls back when storage is not there', () => {
    const no = () => {
      throw new Error('no');
    };
    expect(loadDefaultMode({ getItem: no })).toBe('auto');
    expect(() => saveDefaultMode({ setItem: no }, 'all')).not.toThrow();
  });
});
