import { type Spot, spotIn } from '../../shared/spot';
import { blockEl } from './locate';

function* blocksIn(feed: HTMLElement) {
  for (const el of feed.querySelectorAll<HTMLElement>('[data-key]')) {
    const { top, bottom } = el.getBoundingClientRect();
    yield { key: el.dataset.key!, top, bottom };
  }
}

// spotOf is where the reader of feed is, who is away from its end or not.
export const spotOf = (
  feed: HTMLElement | null,
  away: boolean,
): Spot | undefined =>
  !away
    ? 'end'
    : feed
      ? spotIn(blocksIn(feed), feed.getBoundingClientRect().top)
      : undefined;

// backTo puts feed where the reader was, or says that this is no longer to be found.
export function backTo(
  feed: HTMLElement | null,
  spot: Exclude<Spot, 'end'>,
): boolean {
  const el = blockEl(feed, spot.key);
  if (!feed || !el) return false;
  feed.scrollTop +=
    el.getBoundingClientRect().top -
    feed.getBoundingClientRect().top -
    spot.off;
  return true;
}
