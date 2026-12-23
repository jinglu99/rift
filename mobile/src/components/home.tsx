import { router } from 'expo-router';
import {
  ActivityIndicator,
  Pressable,
  StyleSheet,
  Text,
  View,
} from 'react-native';

import { Button } from '@/components/button';
import { Icon } from '@/components/icon';
import { IconButton } from '@/components/icon-button';
import { OfflineBanner } from '@/components/offline-banner';
import { TaskList } from '@/components/task-list';
import { openNew } from '@/layout/go';
import { Page } from '@/layout/page';
import { usePanes } from '@/layout/panes';
import { useKept } from '@/rift/kept';
import { useSession } from '@/rift/session';
import { radius, shadow, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// Home is the tasks of every device: a page of its own, or the list beside one.
export function Home() {
  const c = usePalette();
  const session = useSession();
  const { split, hideList, task } = usePanes();
  const [only, setOnly] = useKept<string | undefined>(
    'home.only',
    () => undefined,
  );
  return (
    <Page as="list">
      <View style={[styles.head, split && styles.beside]}>
        {split && (
          <IconButton
            icon="sidebar"
            label="收起任务列表"
            // Without a task there would be nothing left on screen.
            disabled={!task}
            onPress={hideList}
          />
        )}
        <Text
          accessibilityRole="header"
          style={[split ? styles.small : styles.title, { color: c.text }]}
        >
          任务
        </Text>
        <IconButton
          icon="monitor"
          label="设备"
          onPress={() => router.push('/devices')}
        />
        <IconButton
          icon="settings"
          label="设置"
          onPress={() => router.push('/settings')}
        />
      </View>
      {session.status === 'error' ? (
        <View style={styles.body}>
          <Text
            accessibilityRole="alert"
            style={[styles.p, { color: c.textError }]}
          >
            {session.error}
          </Text>
          <Button label="重试" primary onPress={session.retry} />
        </View>
      ) : session.status === 'ready' ? (
        // Inside the edges of the screen, which the page keeps clear of by its padding.
        <View style={styles.main}>
          <TaskList only={only} onOnly={setOnly} top={<OfflineBanner />} />
          <View pointerEvents="box-none" style={styles.foot}>
            <View
              pointerEvents="none"
              style={[styles.under, { backgroundColor: split ? c.side : c.bg }]}
            />
            <Pressable
              accessibilityRole="link"
              accessibilityLabel="新建"
              onPress={() => openNew(only)}
              style={({ pressed }) => [
                styles.entry,
                {
                  backgroundColor: c.surface,
                  boxShadow: shadow.card,
                  opacity: pressed ? 0.8 : 1,
                },
              ]}
            >
              <Text style={[styles.hint, { color: c.textTertiary }]}>
                让 Agent 做点什么
              </Text>
              <View style={[styles.plus, { backgroundColor: c.cta }]}>
                <Icon name="plus" color={c.ctaText} />
              </View>
            </Pressable>
          </View>
        </View>
      ) : (
        <View style={styles.body}>
          <ActivityIndicator color={c.textTertiary} />
          <Text style={[styles.p, { color: c.textTertiary }]}>
            正在连接 Rift…
          </Text>
        </View>
      )}
    </Page>
  );
}

const styles = StyleSheet.create({
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    minHeight: 56,
    paddingLeft: 20,
    paddingRight: space.sm,
  },
  beside: { paddingLeft: space.sm },
  title: { flex: 1, fontSize: 30, lineHeight: 38, fontWeight: '700' },
  small: { flex: 1, fontSize: 22, lineHeight: 30, fontWeight: '700' },
  main: { flex: 1 },
  body: { padding: 20, gap: space.lg },
  p: { fontSize: 15, lineHeight: 21 },
  foot: {
    position: 'absolute',
    left: 0,
    right: 0,
    bottom: 0,
    paddingHorizontal: space.lg,
    paddingBottom: space.md,
  },
  // The list ends behind the middle of the entry instead of showing below it.
  under: {
    position: 'absolute',
    left: 0,
    right: 0,
    bottom: 0,
    height: space.md + 28,
  },
  entry: {
    flexDirection: 'row',
    alignItems: 'center',
    height: 56,
    paddingLeft: 20,
    paddingRight: 6,
    borderRadius: radius.pill,
  },
  hint: { flex: 1, fontSize: 16, lineHeight: 22 },
  plus: {
    width: 44,
    height: 44,
    borderRadius: radius.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
});
