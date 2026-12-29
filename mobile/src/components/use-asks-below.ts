import type { Thing } from '@shared/board';
import { useCallback, useLayoutEffect, useRef, useState } from 'react';

import type { useFollow } from '@/components/use-follow';
import { ABOVE } from '@/components/use-unseen';

// How much of a card has to be in sight for the reader to see what it is.
const HEAD = 48;

// useAsksBelow is how many things wait for the user's yes further down, 0 once the first of them is in sight.
export function useAsksBelow(
  asks: Thing[],
  follow: ReturnType<typeof useFollow>,
) {
  const { view, latest, stay, ref } = follow;
  const waiting = asks.filter((t) => t.wait === 'major');
  const first = waiting[0]?.key;
  // Where all of them start, and each one from there.
  const list = useRef(0);
  const cards = useRef(new Map<string, number>());
  const [below, setBelow] = useState(false);
  const top = useCallback(() => {
    const y = first === undefined ? undefined : cards.current.get(first);
    return y === undefined ? undefined : list.current + y;
  }, [first]);
  const check = useCallback(() => {
    const y = top();
    setBelow(y !== undefined && y + HEAD > view().bottom);
  }, [top, view]);
  // With each render: the reader may have been led elsewhere.
  useLayoutEffect(check);
  // place is told where they are: all of them without a key, or one.
  const place = useCallback(
    (y: number, key?: string) => {
      if (key === undefined) list.current = y;
      else cards.current.set(key, y);
      check();
    },
    [check],
  );
  // go takes the reader to the first of them; at the very end, what comes in takes them along from there.
  const go = () => {
    const y = top();
    const { top: from, bottom, tall } = view();
    if (y === undefined || y - ABOVE + bottom - from >= tall - 48)
      return latest();
    stay();
    ref.current?.scrollTo({ y: Math.max(0, y - ABOVE), animated: true });
  };
  return { count: below ? waiting.length : 0, check, place, go };
}
