import { type ComponentRef, useMemo, useRef, useState } from 'react';
import type {
  NativeScrollEvent,
  NativeSyntheticEvent,
  ScrollView,
} from 'react-native';

// useFollow keeps a conversation at its newest output until the reader scrolls up, and again once they are back at the
// bottom. Only moving up counts as leaving: when a long history arrives at once, Android reports the old offset with the
// new height, and a scroll asked for before the new height is laid out goes nowhere, so it is asked for again.
// from says where it starts: over and done with, it is read from its beginning.
export function useFollow(from: 'end' | 'start' = 'end') {
  const ref = useRef<ComponentRef<typeof ScrollView>>(null);
  const [first] = useState(from);
  const props = useMemo(() => {
    let follow = first === 'end';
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
  }, [first]);
  return { ref, ...props };
}
