import { describe, expect, it } from 'vitest';
import {
  type Mention,
  named,
  nextMention,
  overWith,
  parted,
  settled,
  sought,
} from '../../shared/mention';

// typed goes through what an input held after each change, and gives what is looked for at the end.
const typed = (...texts: string[]): string | null => {
  let at: Mention | null = null;
  for (let i = 1; i < texts.length; i++)
    at = nextMention(at, texts[i - 1], texts[i]);
  return at && sought(texts[texts.length - 1], at);
};

describe('an "@" in a message', () => {
  it.each([
    ['at the start', '', '@'],
    ['after a space', '先上 ', '先上 @'],
    ['after a full stop of Chinese', '好。', '好。@'],
    ['right after a Chinese word', '先上', '先上@'],
    ['at the start of a line', 'ok\n', 'ok\n@'],
    ['in the middle', '先上，明天再说', '先上@，明天再说'],
    ['as a wide one', '先上', '先上＠'],
    ['in place of what was selected', '先上那件吧', '先上@吧'],
  ])('opens %s', (_, before, after) => {
    expect(typed(before, after)).toBe('');
  });

  it.each([
    ['in an address', 'wang', 'wang@'],
    ['after a digit', 'v1.2', 'v1.2@'],
    ['when it is pasted with more', '看', '看@note.txt'],
    ['when a whole text is pasted', '', '发给 @小北 看看'],
    ['when what came after it goes', '@甲', '@'],
    ['when the draft comes back', '', '先上 @付款'],
  ])('does not open %s', (_, before, after) => {
    expect(typed(before, after)).toBeNull();
  });

  it('goes on with what is typed behind it, also before the rest of the sentence', () => {
    expect(typed('先上', '先上@', '先上@付', '先上@付款')).toBe('付款');
    expect(typed('先上，好', '先上@，好', '先上@付款，好')).toBe('付款');
    expect(typed('', '@', '@付款', '@付')).toBe('付');
    expect(typed('', '@', '@登录 页')).toBe('登录 页');
  });

  it('is over once the user goes on elsewhere', () => {
    expect(typed('', '@', '')).toBeNull();
    expect(typed('', '@', '@ ')).toBeNull();
    expect(typed('', '@', '@付\n')).toBeNull();
    expect(typed('a，b', 'a，@b', 'x，@b')).toBeNull();
    expect(typed('', '@', `@${'长'.repeat(41)}`)).toBeNull();
    expect(overWith('发票，')).toBe(true);
    expect(overWith('发票 ')).toBe(true);
    expect(overWith('发票')).toBe(false);
  });

  it('can be typed again', () => {
    expect(typed('', '@', '@ ', '@ 好', '@ 好@')).toBe('');
  });

  it('waits on a phone for the word that is chosen for the letters', () => {
    expect(settled('fukuan')).toBe('');
    expect(settled('付kuan')).toBe('付');
    expect(settled('付款')).toBe('付款');
  });
});

it('puts the name in its place as plain words, with no "@" left', () => {
  const at = nextMention(null, '先上，好', '先上@，好')!;
  const now = nextMention(at, '先上@，好', '先上@付款，好')!;
  expect(named('先上@付款，好', now, '付款页改版')).toEqual({
    text: '先上「付款页改版」，好',
    at: 9,
  });
});

it('shows what of a name was found', () => {
  expect(parted('修 Login 页', 'login')).toEqual(['修 ', 'Login', ' 页']);
  expect(parted('付款页', '')).toEqual(['', '', '付款页']);
  expect(parted('付款页', '会话标题')).toEqual(['', '', '付款页']);
});
