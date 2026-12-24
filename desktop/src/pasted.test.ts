import { describe, expect, it } from 'vitest';
import {
  isLongPaste,
  joinMessage,
  messageLine,
  messageProblem,
  pasteSize,
  plainMessage,
  splitMessage,
  takePaste,
} from '../../shared/pasted';

const lines = (n: number) =>
  Array.from({ length: n }, (_, i) => `第 ${i + 1} 行`).join('\n');

describe('a message with pasted texts', () => {
  it.each([
    ['words and one text', { text: '看下这段', pastes: [lines(30)] }],
    ['texts alone', { text: '', pastes: ['a\n\nb', '  c\n'] }],
    ['words alone', { text: '你好\n再一行', pastes: [] }],
    ['an empty text', { text: 'x', pastes: [''] }],
    [
      'a text that holds tags of its own',
      {
        text: '为什么',
        pastes: [
          'a\n</pasted_text>\n\n<pasted_text>\nb\n</pasted_text_2>',
          '<pasted_text>\nc',
        ],
      },
    ],
  ])('comes back as it was: %s', (_, m) => {
    expect(splitMessage(joinMessage(m))).toEqual(m);
  });

  it('is only read at the very end of a message', () => {
    for (const s of [
      '<pasted_text>\na\n</pasted_text>\n\n然后呢',
      '用 <pasted_text>\na\n</pasted_text>',
      'x\n\n<pasted_text>\na\n</pasted_text_2>',
      'x\n\n<pasted_text>\na\n</pasted_text> b </pasted_text>',
    ])
      expect(splitMessage(s)).toEqual({ text: s, pastes: [] });
  });

  it('puts what was typed first, so that commands work and titles say something', () => {
    expect(joinMessage({ text: ' /review ', pastes: ['x'] })).toBe(
      '/review\n\n<pasted_text>\nx\n</pasted_text>',
    );
  });

  it('is copied without tags and listed on one line', () => {
    const msg = joinMessage({ text: '看下', pastes: [lines(30)] });
    expect(plainMessage(msg)).toBe(`看下\n\n${lines(30)}`);
    expect(messageLine(msg)).toBe('看下 [复制的文本，30 行]');
    expect(pasteSize('字'.repeat(2000))).toBe('2000 字');
  });

  it('says so when it is more than riftd takes', () => {
    expect(messageProblem('字'.repeat(300_000))).toBeNull();
    expect(messageProblem('字'.repeat(400_000))).toContain('太长');
    expect(messageProblem('\n'.repeat(600_000))).toContain('太长');
  });
});

describe('what is long', () => {
  it('counts lines and characters', () => {
    expect(isLongPaste(lines(20) + '\n')).toBe(false);
    expect(isLongPaste(lines(21))).toBe(true);
    expect(isLongPaste('a'.repeat(1500))).toBe(false);
    expect(isLongPaste('a'.repeat(1501))).toBe(true);
  });
});

describe('takePaste', () => {
  const long = lines(30);
  it.each([
    ['at the end', '看下', `看下${long}`, '看下'],
    ['in the middle', '前后', `前${long}后`, '前后'],
    ['over a selection', '前旧的后', `前${long}后`, '前后'],
    ['into nothing', '', long, ''],
  ])('takes a long text out %s', (_, before, after, text) => {
    expect(takePaste(before, after)).toEqual({ text, paste: long });
  });

  it('leaves typing alone, in a long text too', () => {
    expect(takePaste('你', '你好')).toBeNull();
    expect(takePaste(long, `${long}。`)).toBeNull();
    expect(takePaste(long, long.slice(0, -1))).toBeNull();
    expect(takePaste('', '短的一段')).toBeNull();
  });
});
