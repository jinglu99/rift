import { type ReactNode, useEffect, useState } from 'react';
import {
  AppState,
  KeyboardAvoidingView,
  Modal,
  Platform,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  useWindowDimensions,
  View,
} from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { Icon, type IconName } from '@/components/icon';
import { useSplit } from '@/layout/size';
import { radius, shadow, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// afterSheet waits until the page below a sheet that was just closed has the keys again: before that Android moves the
// cursor there but shows no keyboard.
export function afterSheet(fn: () => void) {
  if (Platform.OS !== 'android') return void setTimeout(fn, 400);
  const go = () => {
    clearTimeout(late);
    focus.remove();
    fn();
  };
  const focus = AppState.addEventListener('focus', go);
  const late = setTimeout(go, 600);
}

// covers says how many things lie over the page, and useCovers that one does.
export const covers = { open: 0 };
export function useCovers() {
  useEffect(() => {
    covers.open++;
    return () => void covers.open--;
  }, []);
}

// What a sheet that scrolls by itself has: how high it may be, and how much of that the system's own bar lies over.
export type SheetRoom = { room: number; bottom: number };

// Sheet is a panel at the bottom of the page, or in its middle where there is room; a tap beside it closes it.
export function Sheet(props: {
  label: string;
  // Said at its top; label alone only names it for screen readers.
  title?: string;
  onClose(): void;
  // Stays in sight below what scrolls.
  foot?: ReactNode;
  // It scrolls as a whole, unless it is told what room there is and sees to that itself.
  children: ReactNode | ((has: SheetRoom) => ReactNode);
}) {
  const c = usePalette();
  const split = useSplit();
  const window = useWindowDimensions().height;
  // What there really is, which the window alone does not tell on every Android.
  const [high, setHigh] = useState(window);
  // Above the system's own bar, which on Android lies over the app.
  const bottom = Math.max(useSafeAreaInsets().bottom, space.lg);
  const { children } = props;
  useCovers();
  return (
    <Modal
      transparent
      animationType="fade"
      supportedOrientations={['portrait', 'landscape']}
      onRequestClose={props.onClose}
    >
      <Pressable
        accessibilityRole="button"
        accessibilityLabel="关闭弹窗"
        onPress={props.onClose}
        style={[styles.veil, { backgroundColor: c.veil }]}
      />
      <KeyboardAvoidingView
        behavior="padding"
        pointerEvents="box-none"
        onLayout={(e) => setHigh(e.nativeEvent.layout.height)}
        style={split ? styles.middle : styles.bottom}
      >
        <View
          accessibilityLabel={props.label}
          style={[
            styles.sheet,
            split ? styles.card : styles.low,
            { backgroundColor: c.bg },
          ]}
        >
          {typeof children === 'function' ? (
            <View style={[styles.in, styles.own]}>
              {children({
                room: Math.floor(split ? high * CARD : high - ABOVE) - space.lg,
                bottom: split ? space.lg : bottom,
              })}
            </View>
          ) : (
            <ScrollView
              bounces={false}
              keyboardShouldPersistTaps="handled"
              contentContainerStyle={[
                styles.in,
                { paddingBottom: split || props.foot ? space.lg : bottom },
              ]}
            >
              {!!props.title && (
                <Text
                  accessibilityRole="header"
                  style={[styles.title, { color: c.text }]}
                >
                  {props.title}
                </Text>
              )}
              {children}
            </ScrollView>
          )}
          {!!props.foot && (
            <ScrollView
              bounces={false}
              style={[styles.foot, { maxHeight: high * 0.6 }]}
              contentContainerStyle={{
                paddingHorizontal: 20,
                paddingBottom: split ? space.lg : bottom,
              }}
            >
              {props.foot}
            </ScrollView>
          )}
        </View>
      </KeyboardAvoidingView>
    </Modal>
  );
}

// SheetItem is one thing to do; why says what keeps it from being done now.
export function SheetItem(props: {
  label: string;
  icon?: IconName;
  // What comes of it.
  note?: string;
  why?: string;
  disabled?: boolean;
  danger?: boolean;
  quiet?: boolean;
  // It opens another sheet instead of doing something.
  leads?: boolean;
  onPress(): void;
}) {
  const c = usePalette();
  const color = props.disabled
    ? c.textTertiary
    : props.danger
      ? c.textError
      : props.quiet
        ? c.textSecondary
        : c.text;
  const under = props.why ?? props.note;
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={
        props.why ? `${props.label}（${props.why}）` : props.label
      }
      accessibilityState={{ disabled: !!props.disabled }}
      disabled={props.disabled}
      onPress={props.onPress}
      style={({ pressed }) => [styles.item, { opacity: pressed ? 0.5 : 1 }]}
    >
      {props.icon && <Icon name={props.icon} color={color} />}
      <View style={styles.words}>
        <Text style={[styles.text, { color }]}>{props.label}</Text>
        {!!under && (
          <Text style={[styles.under, { color: c.textTertiary }]}>{under}</Text>
        )}
      </View>
      {props.leads && <Icon name="chevron" size={17} color={c.textTertiary} />}
    </Pressable>
  );
}

// Choice is one of several of which one is picked.
export function Choice(props: {
  label: string;
  sub?: string;
  mark?: ReactNode;
  on: boolean;
  disabled?: boolean;
  onPress(): void;
}) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="radio"
      accessibilityLabel={[props.label, props.sub].filter(Boolean).join('，')}
      accessibilityState={{ checked: props.on, disabled: !!props.disabled }}
      disabled={props.disabled}
      onPress={props.onPress}
      style={({ pressed }) => [
        styles.item,
        { opacity: props.disabled ? 0.45 : pressed ? 0.5 : 1 },
      ]}
    >
      {props.mark}
      <View style={styles.words}>
        <Text
          numberOfLines={1}
          style={[styles.text, props.on && styles.on, { color: c.text }]}
        >
          {props.label}
        </Text>
        {!!props.sub && (
          <Text
            numberOfLines={2}
            style={[styles.under, { color: c.textTertiary }]}
          >
            {props.sub}
          </Text>
        )}
      </View>
      {props.on && <Icon name="check" size={20} weight={2.2} color={c.text} />}
    </Pressable>
  );
}

// SheetSwitch is something that is on or off.
export function SheetSwitch(props: {
  label: string;
  // spoken tells it from others of the same label.
  spoken?: string;
  icon?: IconName;
  note?: string;
  on: boolean;
  disabled?: boolean;
  onChange(on: boolean): void;
}) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="switch"
      accessibilityLabel={props.spoken ?? props.label}
      accessibilityState={{ checked: props.on, disabled: !!props.disabled }}
      disabled={props.disabled}
      onPress={() => props.onChange(!props.on)}
      style={({ pressed }) => [
        styles.item,
        { opacity: props.disabled ? 0.45 : pressed ? 0.6 : 1 },
      ]}
    >
      {props.icon && <Icon name={props.icon} color={c.text} />}
      <View style={styles.words}>
        <Text style={[styles.text, { color: c.text }]}>{props.label}</Text>
        {!!props.note && (
          <Text style={[styles.under, { color: c.textTertiary }]}>
            {props.note}
          </Text>
        )}
      </View>
      <View
        style={[
          styles.track,
          { backgroundColor: props.on ? c.cta : c.borderStrong },
        ]}
      >
        <View
          style={[
            styles.knob,
            props.on && styles.knobOn,
            { backgroundColor: props.on ? c.ctaText : c.onTone },
          ]}
        />
      </View>
    </Pressable>
  );
}

// Segments are a few short choices side by side.
export function Segments<T extends string>(props: {
  label: string;
  options: readonly (readonly [T, string])[];
  value: T;
  disabled?: boolean;
  onPick(value: T): void;
}) {
  const c = usePalette();
  return (
    <View
      accessibilityRole="radiogroup"
      accessibilityLabel={props.label}
      style={[styles.segments, { backgroundColor: c.fill }]}
    >
      {props.options.map(([value, label]) => {
        const on = value === props.value;
        return (
          <Pressable
            key={value}
            accessibilityRole="radio"
            accessibilityLabel={label}
            accessibilityState={{ checked: on, disabled: !!props.disabled }}
            disabled={props.disabled}
            onPress={() => props.onPick(value)}
            style={[
              styles.segment,
              on && { backgroundColor: c.surface, boxShadow: shadow.token },
            ]}
          >
            <Text
              numberOfLines={1}
              style={[
                styles.segmentText,
                { color: on ? c.text : c.textSecondary },
              ]}
            >
              {label}
            </Text>
          </Pressable>
        );
      })}
    </View>
  );
}

// SheetHeading names a group of choices.
export function SheetHeading({ children }: { children: string }) {
  const c = usePalette();
  return (
    <Text
      accessibilityRole="header"
      style={[styles.heading, { color: c.textTertiary }]}
    >
      {children}
    </Text>
  );
}

// SheetError is why something the sheet was asked to do did not work.
export function SheetError({ children }: { children: string }) {
  const c = usePalette();
  if (!children) return null;
  return (
    <Text
      accessibilityRole="alert"
      style={[styles.error, { color: c.textError }]}
    >
      {children}
    </Text>
  );
}

// How much of the page stays in sight above it, and how much of the page it may take in the middle.
const ABOVE = 64;
const CARD = 0.84;

const styles = StyleSheet.create({
  veil: { ...StyleSheet.absoluteFill, opacity: 0.4 },
  bottom: { flex: 1, justifyContent: 'flex-end', paddingTop: ABOVE },
  middle: { flex: 1, justifyContent: 'center', alignItems: 'center' },
  sheet: { flexShrink: 1, overflow: 'hidden' },
  low: {
    borderTopLeftRadius: radius.sheet,
    borderTopRightRadius: radius.sheet,
  },
  card: { width: 420, maxHeight: `${CARD * 100}%`, borderRadius: radius.sheet },
  in: { paddingHorizontal: 20, paddingTop: space.lg },
  foot: { flexGrow: 0, flexShrink: 0 },
  own: { flexShrink: 1 },
  title: {
    fontSize: 20,
    lineHeight: 28,
    fontWeight: '700',
    paddingVertical: space.xs,
  },
  item: {
    minHeight: 54,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    paddingVertical: 6,
  },
  words: { flex: 1, minWidth: 0 },
  text: { fontSize: 17, lineHeight: 24, fontWeight: '500' },
  on: { fontWeight: '700' },
  under: { fontSize: 13, lineHeight: 18 },
  track: { width: 46, height: 28, borderRadius: radius.pill, padding: 3 },
  knob: { width: 22, height: 22, borderRadius: radius.pill },
  knobOn: { alignSelf: 'flex-end' },
  segments: {
    flexDirection: 'row',
    padding: 3,
    marginVertical: space.xs,
    borderRadius: radius.control,
  },
  segment: {
    flex: 1,
    minHeight: 38,
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: space.xs,
    borderRadius: 10,
  },
  segmentText: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
  heading: {
    fontSize: 13,
    lineHeight: 18,
    fontWeight: '600',
    paddingTop: 14,
    paddingBottom: 2,
  },
  error: { fontSize: 15, lineHeight: 21, paddingVertical: space.sm },
});
