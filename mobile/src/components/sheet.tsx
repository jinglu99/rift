import type { ReactNode } from 'react';
import {
  Modal,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// Sheet is a panel at the bottom of the page; a tap beside it closes it.
export function Sheet(props: {
  label: string;
  onClose(): void;
  children: ReactNode;
}) {
  const c = usePalette();
  // Above the system's own bar, which on Android lies over the app.
  const bottom = Math.max(useSafeAreaInsets().bottom, space.md);
  return (
    <Modal transparent animationType="fade" onRequestClose={props.onClose}>
      <Pressable
        accessibilityLabel="关闭"
        onPress={props.onClose}
        style={[styles.veil, { backgroundColor: c.veil }]}
      />
      <View
        pointerEvents="box-none"
        style={[styles.back, { paddingBottom: bottom }]}
      >
        <View
          accessibilityLabel={props.label}
          style={[
            styles.sheet,
            { backgroundColor: c.surface, borderColor: c.separator },
          ]}
        >
          <ScrollView bounces={false}>{props.children}</ScrollView>
        </View>
      </View>
    </Modal>
  );
}

// SheetItem is one thing to do; why says what keeps it from being done now.
export function SheetItem(props: {
  label: string;
  why?: string;
  disabled?: boolean;
  danger?: boolean;
  quiet?: boolean;
  onPress(): void;
}) {
  const c = usePalette();
  const label = props.why ? `${props.label}（${props.why}）` : props.label;
  const color = props.disabled
    ? c.textTertiary
    : props.danger
      ? colors.status.error
      : props.quiet
        ? c.textSecondary
        : c.text;
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityState={{ disabled: !!props.disabled }}
      disabled={props.disabled}
      onPress={props.onPress}
      style={[styles.item, { borderTopColor: c.separator }]}
    >
      <Text style={[styles.text, { color }]}>{label}</Text>
    </Pressable>
  );
}

// SheetError is why something the sheet was asked to do did not work.
export function SheetError({ children }: { children: string }) {
  if (!children) return null;
  return (
    <Text
      accessibilityRole="alert"
      style={[styles.error, { color: colors.status.error }]}
    >
      {children}
    </Text>
  );
}

const styles = StyleSheet.create({
  veil: { ...StyleSheet.absoluteFill, opacity: 0.32 },
  back: { flex: 1, justifyContent: 'flex-end', padding: space.md },
  sheet: {
    maxHeight: '90%',
    borderRadius: radius.container,
    borderWidth: StyleSheet.hairlineWidth,
    overflow: 'hidden',
  },
  item: {
    minHeight: 52,
    justifyContent: 'center',
    alignItems: 'center',
    paddingHorizontal: space.md,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  text: { fontSize: 16, lineHeight: 22, textAlign: 'center' },
  error: {
    fontSize: 15,
    lineHeight: 21,
    paddingHorizontal: space.lg,
    paddingBottom: space.md,
  },
});
