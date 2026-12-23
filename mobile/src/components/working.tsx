import type { ReactNode } from 'react';
import { Animated, type StyleProp, type TextStyle } from 'react-native';

import { useLoop } from '@/components/spinner';
import { colors } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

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
