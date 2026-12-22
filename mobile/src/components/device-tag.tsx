import { StyleSheet, Text, View } from 'react-native';

import { colors, radius } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// A filled dot for a device that is online, a ring for one that is not.
export function DeviceDot({ online }: { online: boolean }) {
  const c = usePalette();
  return (
    <View
      style={[
        styles.dot,
        online
          ? { backgroundColor: colors.status.done }
          : { borderWidth: 1, borderColor: c.textTertiary },
      ]}
    />
  );
}

export function DeviceTag(props: { name: string; online: boolean }) {
  const c = usePalette();
  return (
    <View style={styles.tag}>
      <DeviceDot online={props.online} />
      <Text
        numberOfLines={1}
        accessibilityLabel={props.online ? undefined : `${props.name}，离线`}
        style={[styles.name, { color: c.textTertiary }]}
      >
        {props.name}
      </Text>
    </View>
  );
}

const styles = StyleSheet.create({
  dot: { width: 7, height: 7, borderRadius: radius.pill },
  tag: { flexDirection: 'row', alignItems: 'center', gap: 5, flexShrink: 1 },
  name: { fontSize: 13, lineHeight: 18, flexShrink: 1 },
});
