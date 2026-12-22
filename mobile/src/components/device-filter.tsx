import { type ComponentRef, type ReactNode, useRef } from 'react';
import {
  type LayoutChangeEvent,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
} from 'react-native';

import { DeviceDot } from '@/components/device-tag';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export type FilterDevice = {
  id: string;
  name: string;
  online: boolean;
  // Tasks on it that need the user.
  waiting: number;
};

// A row of devices above the list: picking one shows only its tasks (decision 0130).
export function DeviceFilter(props: {
  devices: FilterDevice[];
  only: string | undefined;
  onOnly(device: string | undefined): void;
}) {
  const { only, onOnly } = props;
  const bar = useRef<ComponentRef<typeof ScrollView>>(null);
  // The archive opens with the device the list had, which may be out of sight; from then on the row is the user's.
  const show = useRef(only);
  return (
    <ScrollView
      ref={bar}
      horizontal
      showsHorizontalScrollIndicator={false}
      accessibilityLabel="只看一台设备"
      style={styles.bar}
      contentContainerStyle={styles.chips}
    >
      <Chip
        label="全部"
        on={only === undefined}
        onPress={() => onOnly(undefined)}
      />
      {props.devices.map((d) => {
        // With all of them in the list, what waits is at its top already.
        const waiting = only === undefined || only === d.id ? 0 : d.waiting;
        return (
          <Chip
            key={d.id}
            label={[
              d.name,
              d.online ? '' : '离线',
              waiting ? `${waiting} 个等你处理` : '',
            ]
              .filter(Boolean)
              .join('，')}
            name={d.name}
            on={only === d.id}
            mark={<DeviceDot online={d.online} />}
            count={waiting}
            onLayout={(e) => {
              if (show.current !== d.id) return;
              show.current = undefined;
              const x = e.nativeEvent.layout.x - space.lg;
              bar.current?.scrollTo({ x, animated: false });
            }}
            onPress={() => onOnly(only === d.id ? undefined : d.id)}
          />
        );
      })}
    </ScrollView>
  );
}

function Chip(props: {
  label: string;
  name?: string;
  on: boolean;
  mark?: ReactNode;
  count?: number;
  onLayout?(e: LayoutChangeEvent): void;
  onPress(): void;
}) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={props.label}
      accessibilityState={{ selected: props.on }}
      hitSlop={{ top: 6, bottom: 6 }}
      onLayout={props.onLayout}
      onPress={props.onPress}
      style={[
        styles.chip,
        {
          backgroundColor: props.on ? c.cta : 'transparent',
          borderColor: props.on ? c.cta : c.separator,
        },
      ]}
    >
      {props.mark}
      <Text
        numberOfLines={1}
        style={[
          styles.name,
          {
            color: props.on ? c.ctaText : c.textSecondary,
            fontWeight: props.on ? '600' : '400',
          },
        ]}
      >
        {props.name ?? props.label}
      </Text>
      {!!props.count && (
        <Text
          style={[
            styles.count,
            { color: c.onTone, backgroundColor: colors.status.awaiting },
          ]}
        >
          {props.count}
        </Text>
      )}
    </Pressable>
  );
}

const styles = StyleSheet.create({
  // Reaches the edge of the screen, so a chip that is cut off shows there is more.
  bar: { flexGrow: 0, marginHorizontal: -space.lg, marginTop: 6 },
  chips: { gap: space.sm, paddingHorizontal: space.lg },
  chip: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
    height: 34,
    maxWidth: 200,
    paddingHorizontal: space.md,
    borderRadius: radius.pill,
    borderWidth: StyleSheet.hairlineWidth,
  },
  name: { fontSize: 14, lineHeight: 18, flexShrink: 1 },
  count: {
    minWidth: 18,
    paddingHorizontal: 5,
    borderRadius: radius.pill,
    overflow: 'hidden',
    fontSize: 12,
    lineHeight: 18,
    fontWeight: '600',
    textAlign: 'center',
  },
});
