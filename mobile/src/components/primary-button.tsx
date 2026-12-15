import { ActivityIndicator, Pressable, StyleSheet, Text } from 'react-native';

import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export function PrimaryButton({
  label,
  onPress,
  busy = false,
}: {
  label: string;
  onPress(): void;
  busy?: boolean;
}) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityState={{ busy, disabled: busy }}
      disabled={busy}
      onPress={onPress}
      style={({ pressed }) => [
        styles.btn,
        { backgroundColor: c.cta, opacity: pressed || busy ? 0.7 : 1 },
      ]}
    >
      {busy ? (
        <ActivityIndicator color={c.ctaText} />
      ) : (
        <Text style={[styles.label, { color: c.ctaText }]}>{label}</Text>
      )}
    </Pressable>
  );
}

const styles = StyleSheet.create({
  btn: {
    minHeight: 48,
    borderRadius: radius.control,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: space.lg,
  },
  label: { fontSize: 16, lineHeight: 22, fontWeight: '600' },
});
