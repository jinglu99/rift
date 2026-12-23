import { StyleSheet, Text, View } from 'react-native';

import { Icon } from '@/components/icon';
import { banner } from '@/rift/account';
import { useAccount } from '@/rift/session';
import { useNow } from '@/rift/use-now';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export function OfflineBanner() {
  const c = usePalette();
  const b = banner(useAccount(), useNow());
  if (!b) return null;
  const color = b.level === 'warn' ? c.textAttention : c.textSecondary;
  return (
    <View
      accessibilityLabel={
        b.level === 'warn' ? '服务端连不上（警告）' : '服务端连不上'
      }
      style={[styles.box, { backgroundColor: c.fill }]}
    >
      <Icon name="wifi-off" size={19} color={color} />
      <Text style={[styles.text, { color }]}>{b.text}</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  box: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 48,
    marginBottom: space.md,
    paddingVertical: space.sm,
    paddingHorizontal: 14,
    borderRadius: radius.container,
  },
  text: { flex: 1, fontSize: 14, lineHeight: 20 },
});
