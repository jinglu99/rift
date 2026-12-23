import {
  ActivityIndicator,
  Pressable,
  type StyleProp,
  StyleSheet,
  Text,
  type ViewStyle,
} from 'react-native';

import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export function Button(props: {
  label: string;
  primary?: boolean;
  // It takes something away for good.
  danger?: boolean;
  disabled?: boolean;
  busy?: boolean;
  onPress(): void;
  style?: StyleProp<ViewStyle>;
}) {
  const c = usePalette();
  const off = !!props.disabled || !!props.busy;
  const color = props.primary ? c.ctaText : props.danger ? c.textError : c.text;
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={props.label}
      accessibilityState={{ busy: !!props.busy, disabled: off }}
      disabled={off}
      onPress={props.onPress}
      style={({ pressed }) => [
        styles.btn,
        {
          backgroundColor: props.primary ? c.cta : c.fill,
          opacity: off ? 0.5 : pressed ? 0.7 : 1,
        },
        props.style,
      ]}
    >
      {props.busy ? (
        <ActivityIndicator color={color} />
      ) : (
        <Text numberOfLines={1} style={[styles.label, { color }]}>
          {props.label}
        </Text>
      )}
    </Pressable>
  );
}

const styles = StyleSheet.create({
  btn: {
    minHeight: 48,
    borderRadius: radius.button,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: space.lg,
  },
  label: { fontSize: 16, lineHeight: 22, fontWeight: '600' },
});
