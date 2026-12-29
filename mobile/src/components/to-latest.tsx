import { Pressable, StyleSheet, Text, View } from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { Icon } from '@/components/icon';
import { Spinner } from '@/components/spinner';
import { colors, radius, shadow } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// ToLatest floats over the end of a conversation the reader has scrolled up in.
export function ToLatest(props: {
  away: boolean;
  unread: boolean;
  onPress(): void;
}) {
  const c = usePalette();
  if (!props.away) return null;
  return (
    <View pointerEvents="box-none" style={styles.place}>
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={props.unread ? '回到最新，有新输出' : '回到最新'}
        onPress={props.onPress}
        style={({ pressed }) => [
          styles.btn,
          {
            backgroundColor: c.surface,
            boxShadow: shadow.dock,
            opacity: pressed ? 0.7 : 1,
          },
        ]}
      >
        <Icon name="down" size={17} color={c.text} />
        <Text style={[styles.text, { color: c.text }]}>回到最新</Text>
        {props.unread && <View style={styles.dot} />}
      </Pressable>
    </View>
  );
}

// AsksBelow takes the place of ToLatest while something further down waits for the user's yes.
export function AsksBelow(props: { count: number; onPress(): void }) {
  const c = usePalette();
  return (
    <View pointerEvents="box-none" style={styles.place}>
      <Pressable
        accessibilityRole="button"
        onPress={props.onPress}
        style={({ pressed }) => [
          styles.btn,
          {
            backgroundColor: c.surface,
            boxShadow: shadow.dock,
            opacity: pressed ? 0.7 : 1,
          },
        ]}
      >
        <AwaitingDot />
        <Text style={[styles.text, { color: c.text }]}>
          有 {props.count} 件等你批准
        </Text>
        <Icon name="down" size={17} color={c.text} />
      </Pressable>
    </View>
  );
}

// WayBack leads back to where a quote was, and says so while what it leads to is still being looked for.
export function WayBack(props: {
  // Over the way to the latest.
  raised: boolean;
  looking: boolean;
  label: string;
  onPress(): void;
}) {
  const c = usePalette();
  if (!props.looking && !props.label) return null;
  return (
    <View
      pointerEvents="box-none"
      style={[styles.place, props.raised && styles.raised]}
    >
      {props.looking ? (
        <View
          accessibilityRole="summary"
          style={[
            styles.btn,
            { backgroundColor: c.surface, boxShadow: shadow.dock },
          ]}
        >
          <Spinner size={16} />
          <Text style={[styles.text, { color: c.text }]}>
            正在往前找那条消息…
          </Text>
        </View>
      ) : (
        <Pressable
          accessibilityRole="button"
          onPress={props.onPress}
          style={({ pressed }) => [
            styles.btn,
            {
              backgroundColor: c.cta,
              boxShadow: shadow.dock,
              opacity: pressed ? 0.7 : 1,
            },
          ]}
        >
          <Icon name="back" size={16} color={c.ctaText} />
          <Text style={[styles.text, { color: c.ctaText }]}>{props.label}</Text>
        </Pressable>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  raised: { bottom: 58 },
  place: {
    position: 'absolute',
    left: 0,
    right: 0,
    bottom: 10,
    alignItems: 'center',
  },
  btn: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
    height: 40,
    paddingHorizontal: 14,
    borderRadius: radius.pill,
  },
  text: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
  dot: {
    width: 8,
    height: 8,
    borderRadius: radius.pill,
    backgroundColor: colors.status.auto,
  },
});
