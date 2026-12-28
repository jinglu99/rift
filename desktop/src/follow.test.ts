import { describe, expect, it } from 'vitest';
import { atBottom, resized } from './follow';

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

describe('resized', () => {
  const was = { top: 600, width: 500, height: 400, bottom: true };
  const box = (over: object) => ({
    scrollTop: 600,
    scrollHeight: 1000,
    clientHeight: 400,
    clientWidth: 500,
    ...over,
  });

  it('is nothing while the size is the same', () => {
    expect(resized(was, box({}))).toBeNull();
    expect(resized(was, box({ scrollHeight: 2000 }))).toBeNull();
  });

  it('knows that it was at the end before it got lower', () => {
    expect(resized(was, box({ clientHeight: 200 }))).toBe('end');
    expect(resized(was, box({ clientHeight: 200, scrollTop: 300 }))).toBe(
      'moved',
    );
  });

  it('goes by what is in it now, not by what was noted before', () => {
    // It came to be the end as what is in it got shorter.
    const above = { ...was, bottom: false };
    expect(resized(above, box({ clientHeight: 200 }))).toBe('end');
    // More came in: that is not to be shown yet.
    expect(resized(was, box({ clientHeight: 200, scrollHeight: 1500 }))).toBe(
      'moved',
    );
  });

  it('goes by what was noted when the text wraps elsewhere', () => {
    const narrow = box({ clientWidth: 300, scrollHeight: 1600 });
    expect(resized(was, narrow)).toBe('end');
    expect(resized({ ...was, bottom: false }, narrow)).toBe('moved');
  });
});
