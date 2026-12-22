import { Link, Redirect } from 'expo-router';
import { useState } from 'react';
import { ActivityIndicator, StyleSheet, Text, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { OfflineBanner } from '@/components/offline-banner';
import { PrimaryButton } from '@/components/primary-button';
import { TaskList } from '@/components/task-list';
import { useSession } from '@/rift/session';
import { colors, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export default function TasksScreen() {
  const c = usePalette();
  const session = useSession();
  // The one device the list shows; every start begins with all of them.
  const [only, setOnly] = useState<string>();
  if (session.status === 'needs-login') return <Redirect href="/login" />;

  return (
    <SafeAreaView style={[styles.root, { backgroundColor: c.bg }]}>
      <View style={styles.nav}>
        <Text style={[styles.title, { color: c.text }]}>任务</Text>
        <View style={styles.links}>
          <Link href="/devices" style={[styles.link, { color: c.text }]}>
            设备
          </Link>
          <Link href="/settings" style={[styles.link, { color: c.text }]}>
            设置
          </Link>
          {session.status === 'ready' && (
            <Link
              href={{ pathname: '/new', params: only ? { device: only } : {} }}
              style={[styles.link, { color: c.text }]}
            >
              新建
            </Link>
          )}
        </View>
      </View>
      <OfflineBanner />
      {session.status === 'error' ? (
        <View style={styles.body}>
          <Text
            accessibilityRole="alert"
            style={[styles.p, { color: colors.status.error }]}
          >
            {session.error}
          </Text>
          <PrimaryButton label="重试" onPress={session.retry} />
        </View>
      ) : session.status === 'ready' ? (
        <TaskList only={only} onOnly={setOnly} />
      ) : (
        <View style={styles.body}>
          <ActivityIndicator color={c.textTertiary} />
          <Text style={[styles.p, { color: c.textTertiary }]}>
            正在连接 Rift…
          </Text>
        </View>
      )}
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1, paddingHorizontal: space.lg },
  nav: {
    flexDirection: 'row',
    alignItems: 'baseline',
    justifyContent: 'space-between',
    marginTop: space.sm,
  },
  title: { fontSize: 30, lineHeight: 36, fontWeight: '700' },
  body: { marginTop: space.xl, gap: space.lg },
  p: { fontSize: 15, lineHeight: 21, marginTop: space.md },
  links: { flexDirection: 'row', gap: space.lg },
  link: { fontSize: 16, lineHeight: 22, fontWeight: '600' },
});
