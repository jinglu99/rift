import { allRows, type Section } from '@shared/sessionlist';
import { router, usePathname } from 'expo-router';
import { useCallback, useEffect } from 'react';
import {
  ActivityIndicator,
  BackHandler,
  Pressable,
  StyleSheet,
  Text,
  View,
} from 'react-native';

import { UpdateBanner } from '@/components/app-update';
import { FoldAll } from '@/components/bosses';
import { Button } from '@/components/button';
import { GroupView, RECENT, startIn } from '@/components/group-view';
import { Icon } from '@/components/icon';
import { IconButton } from '@/components/icon-button';
import { ListLine } from '@/components/list-parts';
import { OfflineBanner } from '@/components/offline-banner';
import { BoardEntry, Overview } from '@/components/overview';
import { BossPage, PageTitles, useSidePage } from '@/components/side-pages';
import { TaskList } from '@/components/task-list';
import { useTaskList } from '@/components/use-task-list';
import { open, openNew } from '@/layout/go';
import { Page } from '@/layout/page';
import { usePanes, useTight } from '@/layout/panes';
import { useKept } from '@/rift/kept';
import { searchHref } from '@/rift/routes';
import { useSession } from '@/rift/session';
import { useTaskStore } from '@/rift/tasks';
import { radius, shadow, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const none = () => undefined;

// The project that is open: by its key, or by one of its tasks once it goes by another, as when it was renamed or its
// repository became known.
type Opened = { key: string; task: string };

// Home is the tasks of every device: a page of its own, or the list beside one. The project that was opened is shown in
// its place instead of on a page of its own, so that it is the same in both and folding the device keeps it.
export function Home() {
  const session = useSession();
  const [only, setOnly] = useKept<string | undefined>('home.only', none);
  const [group, setGroup] = useKept<Opened | undefined>('home.group', none);
  const { view } = useTaskStore();
  const listing = useTaskList({ only, whole: true });
  const ready = session.status === 'ready';
  const groups = listing.list.sections.filter((s) => allRows(s).length);
  const { page } = useSidePage();
  // One that has lost its last task, or is not of the kind shown now, leads back to all of them.
  const recent: Section | undefined = listing.recent.length
    ? {
        key: RECENT,
        kind: 'day',
        name: '最近',
        devices: [],
        rows: listing.recent,
        more: 0,
        total: listing.recent.length,
      }
    : undefined;
  const section =
    group?.key === RECENT && ready && view.group !== 'none'
      ? recent
      : ready && view.group !== 'none'
        ? (groups.find((s) => s.key === group?.key) ??
          groups.find((s) =>
            allRows(s).some((r) => r.task.key === group?.task),
          ))
        : undefined;
  const enter = useCallback(
    (s: Section) => setGroup({ key: s.key, task: allRows(s)[0].task.key }),
    [setGroup],
  );
  const top = (
    <>
      <OfflineBanner />
      <UpdateBanner />
    </>
  );
  const path = usePathname();
  const inside = !!section && path === '/';
  useEffect(() => {
    if (!inside) return;
    const sub = BackHandler.addEventListener('hardwareBackPress', () => {
      setGroup(undefined);
      return true;
    });
    return () => sub.remove();
  }, [inside, setGroup]);
  return (
    <Page as="list">
      {!section && <HomeHead only={listing.only} />}
      {ready ? (
        // Inside the edges of the screen, which the page keeps clear of by its padding.
        <View style={styles.main}>
          {!section && (
            <ListLine
              listing={listing}
              onOnly={setOnly}
              fixed={page === 'bosses'}
              end={page === 'bosses' && <FoldAll listing={listing} />}
            />
          )}
          {section ? (
            <GroupView
              section={section}
              listing={listing}
              onBack={() => setGroup(undefined)}
            />
          ) : page === 'bosses' ? (
            <BossPage listing={listing} top={top} />
          ) : view.group === 'none' ? (
            <TaskList
              only={only}
              top={
                <>
                  {top}
                  <BoardEntry />
                </>
              }
            />
          ) : (
            <Overview
              listing={listing}
              top={top}
              onGroup={enter}
              onRecent={() => setGroup({ key: RECENT, task: '' })}
            />
          )}
          <Entry
            hint={
              !section || section === recent
                ? '让 Agent 做点什么'
                : section.kind === 'chats'
                  ? '聊点什么'
                  : `在 ${section.name} 里做点什么`
            }
            onPress={() =>
              section && section !== recent
                ? openNew(...startIn(section))
                : openNew(only)
            }
          />
        </View>
      ) : (
        <NotReady />
      )}
    </Page>
  );
}

function HomeHead({ only }: { only: string | undefined }) {
  const c = usePalette();
  const { page, paged } = useSidePage();
  const { split, hideList, task } = usePanes();
  // Two names and all of the buttons do not fit in the narrowest list.
  const below = useTight() && paged;
  const titles = <PageTitles page={page} only={only} split={split} />;
  return (
    <>
      <View style={[styles.head, split && styles.beside]}>
        {split && (
          <IconButton
            icon="sidebar"
            yields
            label="收起任务列表"
            // Without a task there would be nothing left on screen.
            disabled={!task}
            onPress={hideList}
          />
        )}
        {below ? (
          <View style={styles.main} />
        ) : paged ? (
          titles
        ) : (
          <Text
            accessibilityRole="header"
            numberOfLines={1}
            // Beside a page there is no more room for it than that, however large the text is.
            maxFontSizeMultiplier={split ? 1.5 : undefined}
            style={[split ? styles.small : styles.title, { color: c.text }]}
          >
            任务
          </Text>
        )}
        <IconButton
          icon="search"
          yields={split}
          label="搜索"
          onPress={() => open(searchHref(), split && !!task)}
        />
        <IconButton
          icon="monitor"
          yields={split}
          label="设备"
          onPress={() => router.push('/devices')}
        />
        <IconButton
          icon="settings"
          yields={split}
          label="设置"
          onPress={() => router.push('/settings')}
        />
      </View>
      {below && <View style={styles.own}>{titles}</View>}
    </>
  );
}

function NotReady() {
  const c = usePalette();
  const session = useSession();
  if (session.status === 'error')
    return (
      <View style={styles.body}>
        <Text
          accessibilityRole="alert"
          style={[styles.p, { color: c.textError }]}
        >
          {session.error}
        </Text>
        <Button label="重试" primary onPress={session.retry} />
      </View>
    );
  return (
    <View style={styles.body}>
      <ActivityIndicator color={c.textTertiary} />
      <Text style={[styles.p, { color: c.textTertiary }]}>正在连接 Rift…</Text>
    </View>
  );
}

// Entry leads to a new task.
function Entry(props: { hint: string; onPress(): void }) {
  const c = usePalette();
  const { split } = usePanes();
  return (
    <View pointerEvents="box-none" style={styles.foot}>
      <View
        pointerEvents="none"
        style={[styles.under, { backgroundColor: split ? c.side : c.bg }]}
      />
      <Pressable
        accessibilityRole="link"
        accessibilityLabel="新建"
        onPress={props.onPress}
        style={({ pressed }) => [
          styles.entry,
          {
            backgroundColor: c.surface,
            boxShadow: shadow.card,
            opacity: pressed ? 0.8 : 1,
          },
        ]}
      >
        <Text
          numberOfLines={1}
          style={[styles.hint, { color: c.textTertiary }]}
        >
          {props.hint}
        </Text>
        <View style={[styles.plus, { backgroundColor: c.cta }]}>
          <Icon name="plus" color={c.ctaText} />
        </View>
      </Pressable>
    </View>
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
  // Never narrower than its text: the buttons give way.
  small: {
    flexGrow: 1,
    flexShrink: 0,
    fontSize: 22,
    lineHeight: 30,
    fontWeight: '700',
  },
  main: { flex: 1 },
  // In a row, as what fills it would have no height in a column and the line below would lie over it.
  own: { flexDirection: 'row', paddingHorizontal: 20 },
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
