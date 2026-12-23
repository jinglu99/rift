import { StyleSheet, View } from 'react-native';

import { colors, radius } from '@/theme/tokens';

// The mark of what ended while the user was not looking.
export function UnseenDot() {
  return <View accessible accessibilityLabel="还没看过" style={styles.dot} />;
}

const styles = StyleSheet.create({
  dot: {
    width: 8,
    height: 8,
    borderRadius: radius.pill,
    backgroundColor: colors.status.auto,
  },
});
