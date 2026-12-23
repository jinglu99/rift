import type { rowState } from '@shared/state';
import { type ReactNode, useEffect, useState } from 'react';
import {
  AccessibilityInfo,
  Animated,
  Easing,
  type StyleProp,
  StyleSheet,
  type TextStyle,
  View,
} from 'react-native';

import { colors } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// useLoop runs from 0 to 1 over and over; it stays at 0 for people who asked their phone for less motion.
function useLoop(ms: number, native: boolean) {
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

// Working is a label whose colour keeps changing while the agent is at what it names.
export function Working(props: {
  style: StyleProp<TextStyle>;
  children: ReactNode;
}) {
  const c = usePalette();
  const at = useLoop(2000, false);
  const color = at.interpolate({
    inputRange: [0, 0.35, 0.65, 1],
    outputRange: [
      c.textSecondary,
      colors.status.auto,
      colors.status.awaiting,
      c.textSecondary,
    ],
  });
  return (
    <Animated.Text numberOfLines={1} style={[props.style, { color }]}>
      {props.children}
    </Animated.Text>
  );
}

// StepDot is the circle in front of a step in sight while the agent works: a turning ring until it is over, then solid.
export function StepDot({ state }: { state: ReturnType<typeof rowState> }) {
  const c = usePalette();
  if (state === 'live') return <Ring />;
  return (
    <View
      accessible={state === 'over'}
      accessibilityLabel={state === 'over' ? '已完成' : undefined}
      style={[
        styles.dot,
        {
          backgroundColor:
            state === 'error' ? colors.status.error : c.textTertiary,
        },
      ]}
    />
  );
}

function Ring() {
  const c = usePalette();
  const at = useLoop(900, true);
  const rotate = at.interpolate({
    inputRange: [0, 1],
    outputRange: ['0deg', '360deg'],
  });
  return (
    <Animated.View
      style={[
        styles.ring,
        {
          borderColor: c.separator,
          borderTopColor: colors.status.auto,
          transform: [{ rotate }],
        },
      ]}
    />
  );
}

const styles = StyleSheet.create({
  dot: {
    position: 'absolute',
    top: 8,
    left: 19,
    width: 8,
    height: 8,
    borderRadius: 4,
  },
  ring: {
    position: 'absolute',
    top: 5,
    left: 16,
    width: 14,
    height: 14,
    borderRadius: 7,
    borderWidth: 2,
  },
});
