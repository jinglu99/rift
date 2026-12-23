import { useState } from 'react';
import { Pressable, StyleSheet, Text } from 'react-native';

import { Icon } from '@/components/icon';
import { Choice, Sheet } from '@/components/sheet';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// Drop is a choice made elsewhere, shown as what it is now.
export function Drop(props: { text: string; label: string; onPress(): void }) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={props.label}
      onPress={props.onPress}
      style={({ pressed }) => [styles.drop, { opacity: pressed ? 0.5 : 1 }]}
    >
      <Text numberOfLines={1} style={[styles.text, { color: c.textSecondary }]}>
        {props.text}
      </Text>
      <Icon name="chevron-down" size={15} color={c.textTertiary} />
    </Pressable>
  );
}

export type FilterDevice = {
  id: string;
  name: string;
  online: boolean;
  // Tasks on it that need the user.
  waiting: number;
};

const about = (d: FilterDevice) =>
  [d.online ? '' : '离线', d.waiting ? `${d.waiting} 个等你处理` : '']
    .filter(Boolean)
    .join('，');

// DeviceFilter shows the tasks of one device only (decision 0130).
export function DeviceFilter(props: {
  devices: FilterDevice[];
  only: string | undefined;
  onOnly(device: string | undefined): void;
}) {
  const { devices, only } = props;
  const [choosing, setChoosing] = useState(false);
  const at = devices.find((d) => d.id === only);
  const text = at ? at.name : '全部设备';
  // With all of them in the list, what waits is at its top already.
  const elsewhere = at
    ? devices.reduce((n, d) => n + (d.id === at.id ? 0 : d.waiting), 0)
    : 0;
  const pick = (id: string | undefined) => {
    props.onOnly(id);
    setChoosing(false);
  };
  return (
    <>
      <Drop
        text={elsewhere ? `${text}，别处有 ${elsewhere} 个等你` : text}
        label={`只看一台设备：${text}`}
        onPress={() => setChoosing(true)}
      />
      {choosing && (
        <Sheet
          label="只看一台设备"
          title="看哪台设备的任务"
          onClose={() => setChoosing(false)}
        >
          <Choice label="全部设备" on={!at} onPress={() => pick(undefined)} />
          {devices.map((d) => (
            <Choice
              key={d.id}
              label={d.name}
              sub={about(d)}
              on={d.id === only}
              onPress={() => pick(d.id)}
            />
          ))}
        </Sheet>
      )}
    </>
  );
}

const styles = StyleSheet.create({
  drop: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.xs,
    minHeight: 44,
    flexShrink: 1,
  },
  text: { fontSize: 14, lineHeight: 20, fontWeight: '500', flexShrink: 1 },
});
