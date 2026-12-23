import { Pressable, StyleSheet, Text } from 'react-native';

import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export function TextButton({
  label,
  onPress,
  danger = false,
  quiet = false,
  disabled = false,
}: {
  label: string;
  onPress(): void;
  danger?: boolean;
  // For what is seldom wanted.
  quiet?: boolean;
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
        style={[
          styles.label,
          { color: danger ? c.textError : quiet ? c.textSecondary : c.text },
        ]}
      >
        {label}
      </Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  btn: {
    minHeight: 44,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: space.md,
  },
  label: { fontSize: 15, lineHeight: 21, fontWeight: '600' },
});
