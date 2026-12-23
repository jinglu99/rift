import { type ComponentRef, useMemo, useRef } from 'react';
import type {
  NativeScrollEvent,
  NativeSyntheticEvent,
  ScrollView,
} from 'react-native';

// useFollow keeps a conversation at its newest output until the reader scrolls up, and again once they are back at the
// bottom. Only moving up counts as leaving: when a long history arrives at once, Android reports the old offset with the
// new height, and a scroll asked for before the new height is laid out goes nowhere, so it is asked for again.
export function useFollow() {
  const ref = useRef<ComponentRef<typeof ScrollView>>(null);
  const props = useMemo(() => {
    let follow = true;
    // Under a finger nothing else moves it.
    let held = false;
    let last = 0;
    const toEnd = () => {
      if (follow && !held) ref.current?.scrollToEnd({ animated: false });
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
          follow = true;
        else if (up) follow = false;
        else toEnd();
      },
      scrollEventThrottle: 100,
      onContentSizeChange: () => {
        toEnd();
        requestAnimationFrame(toEnd);
      },
    };
  }, []);
  return { ref, ...props };
}
