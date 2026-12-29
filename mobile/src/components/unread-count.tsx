import { unreadText } from '@shared/seen';
import { StyleSheet, Text, View } from 'react-native';

import { colors, radius } from '@/theme/tokens';

// UnreadCount is how many answers of a boss the user has not read (decision 0235); nothing for none. at is the color
// around it where it stands at the corner of a face.
export function UnreadCount(props: { n: number; at?: string }) {
  if (props.n <= 0) return null;
  return (
    <View
      accessible
      accessibilityLabel={`${props.n} 条没看过`}
      style={[
        styles.box,
        props.at !== undefined && [styles.corner, { borderColor: props.at }],
      ]}
    >
      <Text allowFontScaling={false} style={styles.text}>
        {unreadText(props.n)}
      </Text>
    </View>
  );
}

const styles = StyleSheet.create({
  box: {
    minWidth: 20,
    height: 20,
    paddingHorizontal: 5,
    borderRadius: radius.pill,
    alignItems: 'center',
    justifyContent: 'center',
    backgroundColor: colors.status.error,
  },
  corner: {
    position: 'absolute',
    top: -6,
    // It grows over the face, never over the name.
    right: -5,
    height: 23,
    minWidth: 23,
    borderWidth: 2,
  },
  text: {
    fontSize: 12,
    lineHeight: 16,
    fontWeight: '700',
    color: colors.light.ctaText,
  },
});
