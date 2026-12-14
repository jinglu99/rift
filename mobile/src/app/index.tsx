import { StyleSheet, Text, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export default function TasksScreen() {
  const c = usePalette();
  return (
    <SafeAreaView style={[styles.root, { backgroundColor: c.bg }]}>
      <Text style={[styles.title, { color: c.text }]}>任务</Text>
      <Text style={[styles.sub, { color: c.textTertiary }]}>
        还没有连接到任何设备
      </Text>
      <View
        style={[
          styles.empty,
          { backgroundColor: c.surface, borderColor: c.separator },
        ]}
      >
        <Text style={{ color: c.textSecondary }}>
          tailnet 接入（原型 C）完成后，这里会列出各设备上的任务。
        </Text>
      </View>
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
  empty: {
    marginTop: space.xl,
    padding: space.lg,
    borderRadius: 12,
    borderWidth: StyleSheet.hairlineWidth,
  },
});
