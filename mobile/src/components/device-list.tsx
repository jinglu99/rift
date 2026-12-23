import { ago, deviceCounts, deviceStatus, sortDevices } from '@shared/devices';
import type { ConnectionPath, Device } from '@shared/types';
import { Pressable, ScrollView, StyleSheet, Text, View } from 'react-native';

import { Icon, type IconName } from '@/components/icon';
import { OfflineBanner } from '@/components/offline-banner';
import { OtherDevices } from '@/components/settings/other-devices';
import { goBack, open } from '@/layout/go';
import { Page, PageHead } from '@/layout/page';
import { usePanes } from '@/layout/panes';
import { deviceHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useNow } from '@/rift/use-now';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const icon = (d: Device): IconName =>
  d.kind === 'server' ? 'server' : d.kind === 'phone' ? 'smartphone' : 'laptop';

const way = (path?: ConnectionPath): string =>
  path === 'direct'
    ? '直连'
    : path === 'server_relay'
      ? '经服务端中转'
      : path === 'tailnet_relay'
        ? '经 Tailscale 中转'
        : '';

function about(d: Device, now: Date): string {
  const parts = d.online
    ? [way(d.path), deviceStatus(d).text]
    : ['离线', d.last_seen ? `${ago(d.last_seen, now)}在线` : (d.error ?? '')];
  if (d.mine === false && d.owner_name) parts.unshift(`${d.owner_name}的`);
  return parts.filter(Boolean).join('，');
}

// The devices to show, this phone not among them.
export const shownDevices = (devices: Device[] | null) =>
  sortDevices((devices ?? []).filter((d) => !d.local));

// DeviceList is every device of the account: a page of its own, or the list beside one.
export function DeviceList() {
  const c = usePalette();
  const { devices, devicesError: error } = useTaskStore();
  const { split, device } = usePanes();
  const now = useNow();
  const list = shownDevices(devices);
  const mine = list.filter((d) => d.mine !== false);
  const theirs = list.filter((d) => d.mine === false);
  // Beside the list there is always one open, the first when none was chosen.
  const at = split ? (device ?? list[0]?.info.device_id) : undefined;
  const { online, running } = deviceCounts(list);
  const row = (d: Device) => {
    const id = d.info.device_id;
    const color = d.online ? c.text : c.textTertiary;
    const warn = d.online && deviceStatus(d).tone === 'warn';
    return (
      <Pressable
        key={id}
        accessibilityRole="link"
        accessibilityLabel={`${d.info.name || id}，${about(d, now)}`}
        accessibilityState={{ selected: id === at }}
        onPress={() => {
          if (id !== device) open(deviceHref(id), split);
        }}
        style={({ pressed }) => [
          styles.row,
          (pressed || id === at) && { backgroundColor: c.selected },
        ]}
      >
        <View
          style={[
            styles.mark,
            { backgroundColor: id === at ? c.surface : c.fill },
          ]}
        >
          <Icon name={icon(d)} size={21} color={color} />
        </View>
        <View style={styles.words}>
          <Text numberOfLines={1} style={[styles.name, { color }]}>
            {d.info.name || id}
          </Text>
          <Text
            numberOfLines={1}
            style={[
              styles.meta,
              { color: warn ? c.textAttention : c.textTertiary },
            ]}
          >
            {about(d, now)}
          </Text>
        </View>
        {!split && <Icon name="chevron" size={17} color={c.textTertiary} />}
      </Pressable>
    );
  };
  return (
    <Page as="list">
      <PageHead title="设备" back={{ go: goBack }} />
      <ScrollView contentContainerStyle={styles.body}>
        <OfflineBanner />
        <Text style={[styles.meta, styles.sum, { color: c.textTertiary }]}>
          {devices === null
            ? error
              ? '没能读取设备'
              : '正在读取设备…'
            : list.length
              ? [`${online} 台在线`, running ? `${running} 个任务在跑` : '']
                  .filter(Boolean)
                  .join('，')
              : ''}
        </Text>
        {!!error && (
          <Text
            accessibilityRole="alert"
            style={[styles.p, { color: c.textError }]}
          >
            {error}
          </Text>
        )}
        {devices !== null && list.length === 0 && (
          <Text style={[styles.p, { color: c.textTertiary }]}>
            还没有设备。在电脑上装好 Rift 并加入后，它会出现在这里。
          </Text>
        )}
        {mine.map(row)}
        {theirs.length > 0 && (
          <Text
            accessibilityRole="header"
            style={[styles.section, { color: c.textSecondary }]}
          >
            别人分享给你
          </Text>
        )}
        {theirs.map(row)}
        {devices !== null && <OtherDevices devices={devices} />}
      </ScrollView>
    </Page>
  );
}

const styles = StyleSheet.create({
  body: {
    paddingHorizontal: 20,
    paddingTop: space.sm,
    paddingBottom: space.xl,
  },
  sum: { paddingBottom: space.sm },
  p: { fontSize: 15, lineHeight: 22, paddingVertical: space.sm },
  section: {
    fontSize: 14,
    lineHeight: 20,
    fontWeight: '600',
    paddingTop: space.lg,
    paddingBottom: space.xs,
  },
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    minHeight: 68,
    paddingVertical: space.sm,
    paddingHorizontal: space.md,
    marginHorizontal: -space.md,
    borderRadius: radius.container,
  },
  mark: {
    width: 42,
    height: 42,
    borderRadius: 14,
    alignItems: 'center',
    justifyContent: 'center',
  },
  words: { flex: 1, minWidth: 0 },
  name: { fontSize: 17, lineHeight: 24, fontWeight: '600' },
  meta: { fontSize: 13, lineHeight: 18 },
});
