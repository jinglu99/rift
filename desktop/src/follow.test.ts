import { describe, expect, it } from 'vitest';
import { atBottom } from './follow';

describe('atBottom', () => {
  const box = (scrollTop: number) => ({
    scrollTop,
    scrollHeight: 1000,
    clientHeight: 400,
  });

  it('follows when scrolled to the very bottom', () => {
    expect(atBottom(box(600))).toBe(true);
  });

  it('still follows when just short of the bottom', () => {
    expect(atBottom(box(552))).toBe(true);
    expect(atBottom(box(551))).toBe(false);
  });

  it('stops following once scrolled up', () => {
    expect(atBottom(box(200))).toBe(false);
  });

  it('follows when the content fits without scrolling', () => {
    expect(
      atBottom({ scrollTop: 0, scrollHeight: 300, clientHeight: 400 }),
    ).toBe(true);
  });
});
