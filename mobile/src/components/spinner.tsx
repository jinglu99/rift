import { useEffect, useState } from 'react';
import { AccessibilityInfo, Animated, Easing } from 'react-native';

import { usePalette } from '@/theme/use-palette';

// useLoop runs from 0 to 1 over and over; it stays at 0 for people who asked their phone for less motion.
export function useLoop(ms: number, native: boolean) {
  const [at] = useState(() => new Animated.Value(0));
  useEffect(() => {
    let live = true;
    const loop = Animated.loop(
      Animated.timing(at, {
        toValue: 1,
        duration: ms,
        easing: Easing.linear,
        useNativeDriver: native,
      }),
    );
    void AccessibilityInfo.isReduceMotionEnabled().then((less) => {
      if (live && !less) loop.start();
    });
    return () => {
      live = false;
      loop.stop();
    };
  }, [at, ms, native]);
  return at;
}

export function Spinner({ size = 16 }: { size?: number }) {
  const c = usePalette();
  const at = useLoop(900, true);
  const rotate = at.interpolate({
    inputRange: [0, 1],
    outputRange: ['0deg', '360deg'],
  });
  return (
    <Animated.View
      accessible
      accessibilityLabel="运行中"
      style={{
        width: size,
        height: size,
        borderRadius: size / 2,
        borderWidth: 2,
        borderColor: c.separator,
        borderTopColor: c.text,
        transform: [{ rotate }],
      }}
    />
  );
}
