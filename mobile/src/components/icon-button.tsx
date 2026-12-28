import { Pressable, StyleSheet, View } from 'react-native';

import { Icon, type IconName } from '@/components/icon';
import { colors, radius } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export function IconButton(props: {
  icon: IconName;
  label: string;
  onPress(): void;
  // Something behind it waits for the user.
  dot?: boolean;
  disabled?: boolean;
  // Gives up some of its width to a title that would not fit beside it.
  yields?: boolean;
}) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={props.label}
      disabled={props.disabled}
      onPress={props.onPress}
      style={({ pressed }) => [
        styles.btn,
        props.yields && styles.yields,
        { opacity: pressed || props.disabled ? 0.5 : 1 },
      ]}
    >
      <Icon name={props.icon} color={c.text} />
      {props.dot && (
        <View
          style={[
            styles.dot,
            { backgroundColor: colors.status.awaiting, borderColor: c.bg },
          ]}
        />
      )}
    </Pressable>
  );
}

const styles = StyleSheet.create({
  btn: {
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
  },
  yields: { flexShrink: 10, minWidth: 34 },
  dot: {
    position: 'absolute',
    top: 5,
    right: 4,
    width: 13,
    height: 13,
    borderWidth: 2,
    borderRadius: radius.pill,
  },
});
