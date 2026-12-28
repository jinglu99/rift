import { type Spot, spotIn } from '@shared/spot';
import type { Block } from '@shared/state';
import { useCallback, useRef, useState } from 'react';

import type { useFollow } from '@/components/use-follow';

// useWayBack keeps where the reader was in the conversation when a quote led them elsewhere in it.
export function useWayBack(
  items: Block[],
  follow: ReturnType<typeof useFollow>,
) {
  // The message at seq has the quote.
  const [left, setLeft] = useState<{ seq: number; spot?: Spot } | null>(null);
  // Where each block of the conversation is, by its key.
  const places = useRef(new Map<string, { top: number; bottom: number }>());
  const note = useCallback(
    (key: string, y: number, height: number) =>
      void places.current.set(key, { top: y, bottom: y + height }),
    [],
  );
  const leave = (seq: number) => {
    const blocks = items.flatMap(({ key }) => {
      const at = places.current.get(key);
      return at ? [{ key, ...at }] : [];
    });
    setLeft({
      seq,
      spot: follow.away ? spotIn(blocks, follow.view().top) : 'end',
    });
  };
  const forget = () => setLeft(null);
  // back takes them there, or answers the message to go to when that place is no longer to be found.
  const back = (): number | undefined => {
    if (!left) return;
    forget();
    const { seq, spot } = left;
    if (spot === 'end') {
      follow.latest(false);
      return;
    }
    const at =
      spot &&
      items.some((b) => b.key === spot.key) &&
      places.current.get(spot.key);
    if (!at) return seq;
    follow.stay();
    const y = Math.max(0, at.top - spot.off);
    follow.ref.current?.scrollTo({ y, animated: false });
  };
  return { left: left !== null, note, leave, forget, back };
}
