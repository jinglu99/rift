import { describe, expect, it } from 'vitest';
import { keptText, nothingKept, readLocalUse, saveLocalUse } from './localuse';

const memory = () => {
  const m = new Map<string, string>();
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
    removeItem: (k: string) => void m.delete(k),
  };
};

describe('local use', () => {
  it('is remembered until it is taken back', () => {
    const s = memory();
    expect(readLocalUse(s)).toBe('');
    for (const v of ['on', 'login', ''] as const) {
      expect(saveLocalUse(s, v)).toBe(v);
      expect(readLocalUse(s)).toBe(v);
    }
  });

  it('takes anything else in storage for no choice', () => {
    const s = memory();
    s.setItem('rift.localUse', 'yes');
    expect(readLocalUse(s)).toBe('');
  });

  it('works for this run when storage is unavailable', () => {
    const no = () => {
      throw new Error('denied');
    };
    const s = { getItem: no, setItem: no, removeItem: no };
    expect(readLocalUse(s)).toBe('');
    expect(saveLocalUse(s, 'on')).toBe('on');
    expect(saveLocalUse(s, '')).toBe('');
  });
});

describe('what is kept', () => {
  it.each([
    [{ providers: [], agents: [] }, ''],
    [{ providers: ['智谱'], agents: [] }, '模型供应商「智谱」'],
    [{ providers: [], agents: ['claude-code'] }, 'Claude Code 的模型设置'],
    [
      { providers: ['智谱', 'Ollama'], agents: ['claude-code'] },
      '模型供应商「智谱」「Ollama」和 Claude Code 的模型设置',
    ],
  ] as const)('%j', (kept, want) => {
    const k = { providers: [...kept.providers], agents: [...kept.agents] };
    expect(keptText(k)).toBe(want);
    expect(nothingKept(k)).toBe(want === '');
  });
});
