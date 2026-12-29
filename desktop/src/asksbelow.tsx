import {
  type RefObject,
  useCallback,
  useEffect,
  useLayoutEffect,
  useState,
} from 'react';
import type { Thing } from '../../shared/board';
import { followSlack, type useFollow } from './follow';
import { Icon } from './Icon';
import { topOf } from './locate';

// How much of a card has to be in sight for the reader to see what it is.
const HEAD = 48;

const firstCard = (feed: HTMLElement | null) =>
  feed?.querySelector<HTMLElement>('.asks .ask') ?? null;

// useAsksBelow is how many things wait for the user's yes further down in feed, 0 once the first of them is in sight.
export function useAsksBelow(
  ref: RefObject<HTMLElement | null>,
  asks: Thing[],
) {
  const [below, setBelow] = useState(false);
  const check = useCallback(() => {
    const feed = ref.current;
    const card = firstCard(feed);
    setBelow(
      !!feed &&
        !!card &&
        card.getBoundingClientRect().top + HEAD >
          feed.getBoundingClientRect().bottom,
    );
  }, [ref]);
  // With each render: whatever is above the card can have moved it.
  useLayoutEffect(check);
  useEffect(() => {
    const feed = ref.current;
    if (!feed) return;
    const size = new ResizeObserver(check);
    size.observe(feed);
    feed.addEventListener('scroll', check, { passive: true });
    return () => {
      size.disconnect();
      feed.removeEventListener('scroll', check);
    };
  }, [ref, check]);
  // go takes the reader to the first of them; at the very end, what comes in takes them along from there.
  const go = ({ stay, toBottom }: ReturnType<typeof useFollow>) => {
    const feed = ref.current;
    const card = firstCard(feed);
    if (!feed || !card) return;
    const top = topOf(feed, card);
    if (top >= feed.scrollHeight - feed.clientHeight - followSlack)
      return toBottom(true);
    stay();
    feed.scrollTo({ top, behavior: 'smooth' });
  };
  return {
    count: below ? asks.filter((t) => t.wait === 'major').length : 0,
    go,
  };
}

// AsksBelow takes the place of the way to the latest while something further down waits for the user's yes.
export function AsksBelow(props: { count: number; onClick: () => void }) {
  return (
    <div className="tolatest">
      <button className="tolatest-btn" onClick={props.onClick}>
        <i className="aw" />有 {props.count} 件等你批准
        <Icon name="down" size={13} />
      </button>
    </div>
  );
}
