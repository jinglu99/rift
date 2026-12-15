import { Pressable, StyleSheet, Text } from 'react-native';

import { colors, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export function TextButton({
  label,
  onPress,
  danger = false,
  disabled = false,
}: {
  label: string;
  onPress(): void;
  danger?: boolean;
  disabled?: boolean;
}) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityState={{ disabled }}
      disabled={disabled}
      onPress={onPress}
      style={({ pressed }) => [
        styles.btn,
        { opacity: pressed || disabled ? 0.5 : 1 },
      ]}
    >
      <Text
        style={[styles.label, { color: danger ? colors.status.error : c.text }]}
      >
        {label}
      </Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  btn: {
    minHeight: 40,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: space.md,
  },
  label: { fontSize: 15, lineHeight: 21, fontWeight: '600' },
});
