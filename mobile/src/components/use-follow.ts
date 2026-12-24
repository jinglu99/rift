import {
  type ComponentRef,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import type {
  NativeScrollEvent,
  NativeSyntheticEvent,
  ScrollView,
} from 'react-native';

// useFollow keeps a conversation at its newest output until the reader scrolls up, and again once they are back at the
// bottom. Only moving up counts as leaving: when a long history arrives at once, Android reports the old offset with the
// new height, and a scroll asked for before the new height is laid out goes nowhere, so it is asked for again.
// from says where it starts: over and done with, it is read from its beginning. news changes with what comes in, so that
// a reader who is away can be told.
export function useFollow(
  from: 'end' | 'start' = 'end',
  news?: unknown,
  head?: unknown,
) {
  const ref = useRef<ComponentRef<typeof ScrollView>>(null);
  const [first] = useState(from);
  const [away, setAway] = useState(false);
  const [unread, setUnread] = useState(false);
  const [state] = useState(() => ({ follow: first === 'end' }));
  const props = useMemo(() => {
    // Under a finger nothing else moves it.
    let held = false;
    let last = 0;
    const toEnd = () => {
      if (state.follow && !held) ref.current?.scrollToEnd({ animated: false });
    };
    const settle = () => {
      toEnd();
      requestAnimationFrame(toEnd);
    };
    const keep = (on: boolean) => {
      state.follow = on;
      setAway(!on);
      if (on) setUnread(false);
    };
    type Scroll = NativeSyntheticEvent<NativeScrollEvent>;
    return {
      onScrollBeginDrag: ({ nativeEvent: e }: Scroll) => {
        held = true;
        last = e.contentOffset.y;
      },
      onScrollEndDrag: () => {
        held = false;
      },
      onScroll: ({ nativeEvent: e }: Scroll) => {
        const { y } = e.contentOffset;
        const up = y < last - 1;
        last = y;
        if (y + e.layoutMeasurement.height >= e.contentSize.height - 48)
          keep(true);
        else if (up) keep(false);
        else toEnd();
      },
      scrollEventThrottle: 100,
      onContentSizeChange: settle,
      // The keyboard takes room from it, which iOS reports no scroll for; it slides in for a quarter of a second, and a
      // scroll asked for meanwhile can stop short.
      onLayout: () => {
        settle();
        setTimeout(toEnd, 300);
      },
    };
  }, [state]);
  const seen = useRef(news);
  const seenHead = useRef(head);
  useEffect(() => {
    const prepended =
      head !== undefined &&
      seenHead.current !== undefined &&
      seenHead.current !== head;
    seenHead.current = head;
    if (seen.current === news) return;
    seen.current = news;
    if (prepended) return;
    if (away) setUnread(true);
  }, [news, away, head]);
  const latest = useCallback(() => {
    state.follow = true;
    setAway(false);
    setUnread(false);
    ref.current?.scrollToEnd({ animated: true });
  }, [state]);
  // stay keeps it from being taken away from what it was led to.
  const stay = useCallback(() => {
    state.follow = false;
    setAway(true);
  }, [state]);
  return { props: { ref, ...props }, ref, away, unread, latest, stay };
}
