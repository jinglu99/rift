import { useCallback, useState } from 'react';
import type { NativeScrollEvent, NativeSyntheticEvent } from 'react-native';

const STEP = 60;
// How near the top the reader gets before there is more above.
const NEAR = 900;

const end = (count: number) => Math.max(0, count - STEP);

// useTail draws only the end of a long conversation at first, and more of it as the reader comes near the top: drawing
// thousands of blocks takes seconds. at is the block the reader is led to, or -1; away is that they are not at the end,
// where nothing may be taken from above them.
export function useTail(
  count: number,
  away: boolean,
  at = -1,
  onNeedMore?: () => void,
) {
  const [first, setFirst] = useState(() => end(count));
  let start = first;
  if (start > count) start = end(count);
  if (at < 0 && !away && count - start > 3 * STEP) start = end(count);
  if (at >= 0 && at < start) start = Math.max(0, at - STEP / 2);
  if (start !== first) setFirst(start);
  const more = useCallback(() => setFirst((n) => Math.max(0, n - STEP)), []);
  const onScroll = ({
    nativeEvent: e,
  }: NativeSyntheticEvent<NativeScrollEvent>) => {
    if (e.contentOffset.y >= NEAR) return;
    if (start > 0) more();
    else onNeedMore?.();
  };
  return { start, more, onScroll };
}
