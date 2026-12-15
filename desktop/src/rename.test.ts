import { describe, expect, it } from 'vitest';
import { checkTitle, editKey } from './rename';

describe('checkTitle', () => {
  it('trims and accepts up to 100 characters', () => {
    expect(checkTitle('  跑测试 \n')).toEqual({ title: '跑测试' });
    expect(checkTitle('名'.repeat(100))).toEqual({ title: '名'.repeat(100) });
    expect(checkTitle('😀'.repeat(100))).toEqual({ title: '😀'.repeat(100) });
  });

  it('refuses empty and too long titles', () => {
    expect(checkTitle(' \t')).toEqual({ error: '任务名称不能为空' });
    expect(checkTitle('名'.repeat(101))).toEqual({
      error: '任务名称最长 100 个字',
    });
  });
});

describe('editKey', () => {
  it('saves on Enter and cancels on Escape', () => {
    expect(editKey('Enter', false)).toBe('save');
    expect(editKey('Escape', false)).toBe('cancel');
    expect(editKey('a', false)).toBeNull();
  });

  it('leaves keys to the input method while composing', () => {
    expect(editKey('Enter', true)).toBeNull();
    expect(editKey('Escape', true)).toBeNull();
  });
});
