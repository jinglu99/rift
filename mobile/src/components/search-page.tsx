import { taskPlace } from '@shared/chat';
import { projectNamer } from '@shared/projects';
import { routes } from '@shared/routes';
import { placeKey, taskDir } from '@shared/sameproject';
import { asked, type DeviceResult, highlight, merge } from '@shared/search';
import type { TaskSearchHit } from '@shared/types';
import { useEffect, useMemo, useState } from 'react';
import { FlatList, Pressable, StyleSheet, Text, View } from 'react-native';

import { DockInput } from '@/components/dock';
import { Icon } from '@/components/icon';
import { Line } from '@/components/list-parts';
import { open } from '@/layout/go';
import { Page, PageHead } from '@/layout/page';
import { useRiftClient } from '@/rift/context';
import { useKept } from '@/rift/kept';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const WAIT = 250;

function Marked({ text, q }: { text: string; q: string }) {
  const c = usePalette();
  return highlight(text, q).map((s, i) =>
    s.mark ? (
      <Text key={i} style={[styles.mark, { backgroundColor: c.ring }]}>
        {s.text}
      </Text>
    ) : (
      s.text
    ),
  );
}

// SearchPage asks every device for tasks by title or conversation; each searches its own, so only what it finds leaves
// it (decision 0054). of is a task by its key whose project alone is searched.
export function SearchPage({ of }: { of?: string }) {
  const c = usePalette();
  const client = useRiftClient();
  const { state, order, deviceName, deviceOnline, same, projects } =
    useTaskStore();
  const [query, setQuery] = useKept('search', () => '');
  const [everywhere, setEverywhere] = useState(false);
  const task = of ? state.tasks[of] : undefined;
  const project =
    task && !everywhere
      ? same.get(placeKey(task.device, taskDir(task)))
      : undefined;
  const { ask, away } = asked(
    order.map((id) => ({ id, online: deviceOnline(id) })),
    project?.places ?? null,
  );
  const q = query.trim();
  // Asked again when the devices or the project are other ones, not on every change of a task.
  const what = JSON.stringify({
    q,
    ask,
    dirs: project?.places ?? null,
  });
  const [got, setGot] = useState<{
    of: string;
    by: Record<string, DeviceResult>;
  }>();
  useEffect(() => {
    const { q, ask, dirs } = JSON.parse(what) as {
      q: string;
      ask: string[];
      dirs: { device: string; path: string }[] | null;
    };
    if (!client || !q) return;
    let live = true;
    const timer = setTimeout(() => {
      const by: Record<string, DeviceResult> = {};
      for (const device of ask)
        client
          .run<TaskSearchHit[] | null>(
            routes.search(
              device,
              q,
              dirs?.filter((p) => p.device === device).map((p) => p.path),
            ),
          )
          .then(
            (hits) => ({ hits: hits ?? [] }),
            (e: unknown) => ({
              error: e instanceof Error ? e.message : String(e),
            }),
          )
          .then((r) => {
            if (!live) return;
            by[device] = r;
            // What one has found does not wait for the slowest.
            setGot({ of: what, by: { ...by } });
          });
    }, WAIT);
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [client, what]);
  const by = got?.of === what ? got.by : {};
  const { rows, failed } = merge(ask, by);
  const busy = !!q && ask.some((d) => !by[d]);
  const named = useMemo(() => projectNamer(projects), [projects]);
  const missing = [
    ...failed,
    ...away.map((device) => ({ device, error: '这台设备现在离线' })),
  ];
  const note = { color: c.textTertiary };
  return (
    <Page>
      <PageHead title="搜索" />
      <View style={styles.top}>
        <DockInput
          accessibilityLabel="搜索内容"
          autoFocus
          autoCapitalize="none"
          autoCorrect={false}
          returnKeyType="search"
          clearButtonMode="while-editing"
          value={query}
          onChangeText={setQuery}
          placeholder="按标题或对话内容搜索"
          style={{ backgroundColor: c.fill }}
        />
        {project && (
          <Pressable
            accessibilityRole="button"
            accessibilityLabel={`只搜 ${project.name}，点一下搜索全部任务`}
            onPress={() => setEverywhere(true)}
            style={[styles.scope, { backgroundColor: c.fill }]}
          >
            <Text style={[styles.scopeText, { color: c.text }]}>
              只搜 {project.name}
            </Text>
            <Icon name="close" size={14} color={c.textSecondary} />
          </Pressable>
        )}
      </View>
      <FlatList
        data={q ? rows : []}
        keyExtractor={(r) => `${r.device}/${r.hit.task.id}`}
        keyboardShouldPersistTaps="handled"
        contentContainerStyle={styles.list}
        ItemSeparatorComponent={Line}
        ListEmptyComponent={
          q && ask.length > 0 ? (
            <Text style={[styles.p, note]}>
              {busy
                ? '正在搜索…'
                : missing.length
                  ? '能搜到的设备上没有找到相关任务。'
                  : '没有找到相关任务。'}
            </Text>
          ) : undefined
        }
        ListFooterComponent={
          q ? (
            <View>
              {missing.map((f) => (
                <Text
                  key={f.device}
                  accessibilityRole="alert"
                  style={[styles.p, { color: c.textAttention }]}
                >
                  {deviceName(f.device)} 暂时搜不到：{f.error}
                </Text>
              ))}
            </View>
          ) : undefined
        }
        renderItem={({ item: { device, hit } }) => (
          <Pressable
            accessibilityRole="link"
            accessibilityLabel={hit.task.title}
            onPress={() => open(taskHref(device, hit.task.id, hit.seq), false)}
            style={({ pressed }) => [
              styles.row,
              { opacity: pressed ? 0.5 : 1 },
            ]}
          >
            <Text numberOfLines={1} style={[styles.title, { color: c.text }]}>
              <Marked text={hit.task.title || '未命名任务'} q={q} />
            </Text>
            {!!hit.snippet && (
              <Text
                numberOfLines={2}
                style={[styles.snippet, { color: c.textSecondary }]}
              >
                <Marked text={hit.snippet} q={q} />
              </Text>
            )}
            <Text numberOfLines={1} style={[styles.place, note]}>
              {taskPlace({ ...hit.task, device, key: '' }, deviceName, named)}
            </Text>
          </Pressable>
        )}
      />
    </Page>
  );
}

const styles = StyleSheet.create({
  top: { paddingHorizontal: 20, paddingBottom: space.sm, gap: space.sm },
  scope: {
    flexDirection: 'row',
    alignItems: 'center',
    alignSelf: 'flex-start',
    gap: 6,
    minHeight: 34,
    paddingHorizontal: space.md,
    borderRadius: 17,
  },
  scopeText: { fontSize: 14, lineHeight: 20, fontWeight: '500' },
  list: { paddingHorizontal: 20, paddingBottom: space.xl },
  p: { fontSize: 15, lineHeight: 22, paddingVertical: space.sm },
  row: { paddingVertical: space.md, gap: 3 },
  title: { fontSize: 16, lineHeight: 22, fontWeight: '600' },
  snippet: { fontSize: 14, lineHeight: 20 },
  place: { fontSize: 13, lineHeight: 18 },
  mark: { fontWeight: '700' },
});
