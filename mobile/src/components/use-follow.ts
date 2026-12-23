import { type ComponentRef, useMemo, useRef } from 'react';
import type {
  NativeScrollEvent,
  NativeSyntheticEvent,
  ScrollView,
} from 'react-native';

// useFollow keeps a conversation at its newest output until the reader drags up, and again once they are back at the
// bottom. Only a drag counts as leaving: when a long history arrives at once, Android reports the old offset with the
// new height, and a scroll asked for before the new height is laid out goes nowhere, so it is asked for again.
export function useFollow() {
  const ref = useRef<ComponentRef<typeof ScrollView>>(null);
  const props = useMemo(() => {
    let follow = true;
    let dragged = false;
    const toEnd = () => {
      if (follow) ref.current?.scrollToEnd({ animated: false });
    };
    return {
      onScrollBeginDrag: () => {
        dragged = true;
      },
      onScroll: ({
        nativeEvent: e,
      }: NativeSyntheticEvent<NativeScrollEvent>) => {
        const bottom =
          e.contentOffset.y + e.layoutMeasurement.height >=
          e.contentSize.height - 48;
        if (bottom) {
          follow = true;
          dragged = false;
        } else if (dragged) follow = false;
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
