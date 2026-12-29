import {
  type ComponentRef,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import type {
  LayoutChangeEvent,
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
  // led is that the reader was taken to a place and has not moved since: even at the end, what comes in does not take
  // them along.
  const [state] = useState(() => ({
    follow: first === 'end',
    led: false,
    // Its size, and that of what is in it.
    width: 0,
    height: 0,
    tall: 0,
    // How far down it is.
    y: 0,
    // The page is out of sight: what comes in waits below until it is known where the reader goes on.
    hold: false,
  }));
  const props = useMemo(() => {
    // Under a finger nothing else moves it.
    let held = false;
    const toEnd = () => {
      if (state.follow && !held && !state.hold)
        ref.current?.scrollToEnd({ animated: false });
    };
    const atEnd = () => state.y + state.height >= state.tall - 48;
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
        state.led = false;
        state.hold = false;
        state.y = e.contentOffset.y;
      },
      onScrollEndDrag: () => {
        held = false;
      },
      onScroll: ({ nativeEvent: e }: Scroll) => {
        const { y } = e.contentOffset;
        const view = e.layoutMeasurement;
        const end = y + view.height >= e.contentSize.height - 48;
        // Folding the device out wraps the text elsewhere, which can move it up without the reader.
        const same =
          held || (view.width === state.width && view.height === state.height);
        const up = y < state.y - 1 && same;
        state.y = y;
        state.width = view.width;
        state.height = view.height;
        if (state.led) setAway(!end);
        else if (end) keep(true);
        else if (up) keep(false);
        else toEnd();
      },
      scrollEventThrottle: 100,
      onContentSizeChange: (_?: number, tall?: number) => {
        settle();
        if (!tall) return;
        state.tall = tall;
        if (state.led) setAway(!atEnd());
      },
      // The keyboard takes room from it, which iOS reports no scroll for; it slides in for a quarter of a second, and a
      // scroll asked for meanwhile can stop short.
      onLayout: (e?: LayoutChangeEvent) => {
        // At the end it stays there, also for a reader who was led to what is new.
        const ended = state.led && !!state.tall && atEnd();
        const again = () => {
          if (ended && state.led && !held)
            ref.current?.scrollToEnd({ animated: false });
          else toEnd();
        };
        if (e?.nativeEvent) state.height = e.nativeEvent.layout.height;
        settle();
        again();
        setTimeout(again, 300);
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
    if (away || state.led) setUnread(true);
  }, [news, away, head, state]);
  const latest = useCallback(
    (animated = true) => {
      state.follow = true;
      state.led = false;
      state.hold = false;
      setAway(false);
      setUnread(false);
      ref.current?.scrollToEnd({ animated });
    },
    [state],
  );
  // stay keeps it from being taken away from what it was led to, until the reader moves on their own.
  const stay = useCallback(() => {
    state.follow = false;
    state.led = true;
    state.hold = false;
    setAway(true);
  }, [state]);
  // lead takes them to y, where they stay until they move on their own.
  const lead = useCallback(
    (y: number) => {
      state.follow = false;
      state.led = true;
      state.hold = false;
      state.y = state.tall
        ? Math.max(0, Math.min(y, state.tall - state.height))
        : y;
      setAway(!state.tall || y + state.height < state.tall - 48);
      setUnread(true);
      ref.current?.scrollTo({ y, animated: false });
    },
    [state],
  );
  // led is whether they still are there.
  const led = useCallback(() => state.led, [state]);
  // hold keeps what comes in from moving it while the page is out of sight, and lets go again.
  const hold = useCallback(
    (on: boolean) => {
      state.hold = on;
      if (!on && state.follow) ref.current?.scrollToEnd({ animated: false });
    },
    [state],
  );
  // view is what one can see of it, from top to bottom, how tall all of it is, and whether that is its end.
  const view = useCallback(() => {
    const bottom = state.y + state.height;
    return {
      top: state.y,
      bottom,
      tall: state.tall,
      end: state.follow || (!!state.tall && bottom >= state.tall - 48),
    };
  }, [state]);
  return {
    props: { ref, ...props },
    ref,
    away,
    unread,
    latest,
    stay,
    lead,
    led,
    hold,
    view,
  };
}
