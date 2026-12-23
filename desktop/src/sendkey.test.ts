import { describe, expect, it } from 'vitest';
import { enterDoes, loadSendKey, saveSendKey } from './sendkey';

const press = (
  mods = '',
  over: { key?: string; isComposing?: boolean } = {},
) => ({
  key: 'Enter',
  shiftKey: mods.includes('shift'),
  altKey: mods.includes('alt'),
  metaKey: mods.includes('cmd'),
  ctrlKey: mods.includes('ctrl'),
  isComposing: false,
  ...over,
});

describe('enterDoes', () => {
  it.each([
    ['', 'send', 'newline'],
    ['shift', 'newline', 'newline'],
    ['alt', 'newline', 'newline'],
    ['cmd', 'steer', 'send'],
    ['ctrl', 'steer', 'send'],
    ['cmd shift', 'steer', 'steer'],
  ])('%s Enter', (mods, enter, cmd) => {
    expect(enterDoes(press(mods), 'enter')).toBe(enter);
    expect(enterDoes(press(mods), 'cmd')).toBe(cmd);
  });

  it('leaves other keys and an input method still composing alone', () => {
    expect(enterDoes(press('', { key: 'a' }), 'enter')).toBeNull();
    expect(enterDoes(press('', { isComposing: true }), 'enter')).toBeNull();
    expect(enterDoes(press('cmd', { isComposing: true }), 'cmd')).toBeNull();
  });
});

describe('the send key', () => {
  it('is kept, and is Enter for anything it does not know', () => {
    const box = new Map<string, string>();
    const s = {
      getItem: (k: string) => box.get(k) ?? null,
      setItem: (k: string, v: string) => void box.set(k, v),
    };
    expect(loadSendKey(s)).toBe('enter');
    saveSendKey(s, 'cmd');
    expect(loadSendKey(s)).toBe('cmd');
    box.set([...box.keys()][0], 'yolo');
    expect(loadSendKey(s)).toBe('enter');
  });

  it('falls back when storage is not there', () => {
    const broken = {
      getItem: () => {
        throw new Error('no');
      },
      setItem: () => {
        throw new Error('no');
      },
    };
    expect(loadSendKey(broken)).toBe('enter');
    expect(() => saveSendKey(broken, 'cmd')).not.toThrow();
  });
});
