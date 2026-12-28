import { describe, expect, it } from 'vitest';
import { spotIn } from '../../shared/spot';
import { backTo, spotOf } from './spot';

describe('spotIn', () => {
  const blocks = [
    { key: '1', top: 0, bottom: 100 },
    { key: '2', top: 110, bottom: 400 },
    { key: '3', top: 410, bottom: 500 },
  ];

  it('is in the middle of a long block', () => {
    expect(spotIn(blocks, 200)).toEqual({ key: '2', off: -90 });
  });

  it('is at the next one between two', () => {
    expect(spotIn(blocks, 105)).toEqual({ key: '2', off: 5 });
    expect(spotIn(blocks, 100)).toEqual({ key: '2', off: 10 });
  });

  it('is nowhere below all of them', () => {
    expect(spotIn(blocks, 500)).toBeUndefined();
    expect(spotIn([], 0)).toBeUndefined();
  });
});

describe('going back', () => {
  // A feed whose top is 50 down the window, with blocks 300 high.
  const feedOf = (keys: string[], scrollTop: number) => {
    const feed = {
      scrollTop,
      getBoundingClientRect: () => ({ top: 50 }),
      querySelectorAll: () => els,
      querySelector: (q: string) =>
        els.find((e) => q === `[data-key="${e.dataset.key}"]`) ?? null,
    };
    const els = keys.map((key, i) => ({
      dataset: { key },
      getBoundingClientRect: () => ({
        top: 50 + i * 300 - feed.scrollTop,
        bottom: 350 + i * 300 - feed.scrollTop,
      }),
    }));
    return feed as unknown as HTMLElement;
  };
  globalThis.CSS ??= { escape: (s: string) => s } as typeof CSS;

  it('is at the end for who has not left it', () => {
    expect(spotOf(feedOf(['5', '6'], 100), false)).toBe('end');
  });

  it('finds the same place after older messages were added above', () => {
    const spot = spotOf(feedOf(['5', '6', '7'], 340), true);
    expect(spot).toEqual({ key: '6', off: -40 });
    const later = feedOf(['3', '4', '5', '6', '7'], 0);
    expect(backTo(later, spot as { key: string; off: number })).toBe(true);
    expect(later.scrollTop).toBe(940);
  });

  it('says when it is gone', () => {
    const feed = feedOf(['5'], 10);
    expect(backTo(feed, { key: '9', off: 0 })).toBe(false);
    expect(feed.scrollTop).toBe(10);
  });
});
