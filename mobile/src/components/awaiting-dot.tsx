import { StyleSheet, View } from 'react-native';

import { colors, radius } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// The mark of what waits for the user.
export function AwaitingDot() {
  const c = usePalette();
  return (
    <View style={[styles.ring, { backgroundColor: c.ring }]}>
      <View style={[styles.dot, { backgroundColor: colors.status.awaiting }]} />
    </View>
  );
}

const styles = StyleSheet.create({
  ring: {
    width: 16,
    height: 16,
    borderRadius: radius.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  dot: { width: 8, height: 8, borderRadius: radius.pill },
});
