import { useEffect, useState } from 'react';
import { ScrollView, StyleSheet, Text, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { sortDevices, summary } from '@shared/devices';
import { DeviceCard } from '@/components/device-card';
import { OfflineBanner } from '@/components/offline-banner';
import { useRiftClient } from '@/rift/context';
import { useDevices } from '@/rift/use-devices';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export default function DevicesScreen() {
  const c = usePalette();
  const { devices, error } = useDevices(useRiftClient());
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const t = setInterval(() => setNow(new Date()), 60_000);
    return () => clearInterval(t);
  }, []);
  const list = sortDevices(devices ?? []);

  return (
    <SafeAreaView style={[styles.root, { backgroundColor: c.bg }]}>
      <Text style={[styles.title, { color: c.text }]}>设备</Text>
      <Text style={[styles.sub, { color: c.textTertiary }]}>
        {devices === null
          ? error
            ? '没能读取设备'
            : '正在读取设备…'
          : summary(list)}
      </Text>
      <OfflineBanner />
      {error && (
        <View style={[styles.banner, { backgroundColor: c.code }]}>
          <Text
            accessibilityRole="alert"
            style={[styles.bannerText, { color: colors.status.error }]}
          >
            {error}
          </Text>
        </View>
      )}
      <ScrollView contentContainerStyle={styles.scroll}>
        {devices !== null && (
          <Text style={[styles.section, { color: c.textSecondary }]}>
            我的设备 {list.length}
          </Text>
        )}
        {devices !== null && list.length === 0 && (
          <Text style={[styles.empty, { color: c.textTertiary }]}>
            还没有设备。在电脑上装好 Rift 并加入后，它会出现在这里。
          </Text>
        )}
        {list.map((d) => (
          <DeviceCard key={d.info.device_id} d={d} now={now} />
        ))}
      </ScrollView>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1, paddingHorizontal: space.lg },
  title: {
    fontSize: 30,
    lineHeight: 36,
    fontWeight: '700',
    marginTop: space.sm,
  },
  sub: { fontSize: 13, lineHeight: 18, marginTop: space.xs },
  banner: {
    marginTop: space.md,
    padding: space.md,
    borderRadius: radius.control,
  },
  bannerText: { fontSize: 13, lineHeight: 18 },
  scroll: { paddingBottom: space.xxl },
  section: {
    fontSize: 13,
    lineHeight: 18,
    fontWeight: '600',
    marginTop: space.lg,
  },
  empty: { fontSize: 13, lineHeight: 18, marginTop: space.md },
});
