import { copySide, otherView, viewSwitch } from '@shared/diffblock';
import { hunkSide, type ReviewFile, reviewFiles } from '@shared/review';
import { taskKey } from '@shared/state';
import { useEffect, useMemo, useState } from 'react';
import { FlatList, Pressable, StyleSheet, Text, View } from 'react-native';

import { Icon } from '@/components/icon';
import { PanelPage } from '@/components/panel-page';
import { useOpenPanel } from '@/components/panels';
import { SideBySide } from '@/components/side-by-side';
import { TextButton } from '@/components/text-button';
import { copy } from '@/components/toast';
import { useDiffView } from '@/rift/diff-view';
import { useTaskStore } from '@/rift/tasks';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const names: Record<string, string> = {
  Write: '写入',
  NotebookEdit: '编辑笔记本',
};

// More lines than a phone draws at once are shown when asked for.
const LINES = 300;

// ReviewPanel is the files the task changed, each with its edits. file is one to begin with.
export function ReviewPanel(props: {
  device: string;
  id: string;
  file?: string;
  onClose(): void;
}) {
  const c = usePalette();
  const { device, id } = props;
  const {
    state,
    history,
    earlierHistory,
    openHistory,
    retryHistory,
    openEarlier,
    retryEarlierHistory,
  } = useTaskStore();
  const key = taskKey(device, id);
  const events = state.events[key];
  const workdir = state.tasks[key]?.workdir ?? '';
  const complete = !!state.complete[key];
  const earlier = earlierHistory(device, id);
  const loading = history(device, id);
  // The review needs the whole history: load what is left before showing the files.
  useEffect(() => {
    if (key === '') return;
    if (!state.loaded[key]) {
      openHistory(device, id);
      return;
    }
    if (complete || (events?.length ?? 0) === 0) return;
    openEarlier(device, id, events![0].seq);
  }, [
    key,
    complete,
    state.loaded,
    events,
    openHistory,
    openEarlier,
    device,
    id,
  ]);
  const files = useMemo(
    () => (complete ? reviewFiles(events ?? [], workdir) : []),
    [events, workdir, complete],
  );
  const [open, setOpen] = useState<ReadonlySet<string>>(
    () => new Set(props.file ? [props.file] : []),
  );
  const added = files.reduce((n, f) => n + f.added, 0);
  const removed = files.reduce((n, f) => n + f.removed, 0);
  const at = files.findIndex((f) => f.path === props.file);
  return (
    <PanelPage
      title="改动"
      sub={
        files.length
          ? `${files.length} 个文件，+${added} −${removed}`
          : undefined
      }
      onClose={props.onClose}
    >
      <FlatList
        // What it was opened for comes first in sight.
        key={at >= 0 ? 'at' : 'all'}
        data={at > 0 ? [files[at], ...files.filter((_, i) => i !== at)] : files}
        keyExtractor={(f) => f.path}
        contentContainerStyle={styles.body}
        ListEmptyComponent={
          loading.error !== '' ? (
            <View style={styles.failed}>
              <Text
                accessibilityRole="alert"
                style={[styles.p, styles.grow, { color: c.textError }]}
              >
                没能加载对话记录：{loading.error}
              </Text>
              <TextButton
                label="重试"
                onPress={() => retryHistory(device, id)}
              />
            </View>
          ) : earlier.error !== '' ? (
            <View style={styles.failed}>
              <Text
                accessibilityRole="alert"
                style={[styles.p, styles.grow, { color: c.textError }]}
              >
                没能加载全部改动：{earlier.error}
              </Text>
              <TextButton
                label="重试"
                onPress={() => retryEarlierHistory(device, id)}
              />
            </View>
          ) : (
            <Text style={[styles.p, { color: c.textTertiary }]}>
              {loading.loading || !complete
                ? '正在加载全部改动…'
                : '这个任务还没有改动文件。'}
            </Text>
          )
        }
        renderItem={({ item }) => (
          <Changed
            file={item}
            open={open.has(item.path)}
            onToggle={() =>
              setOpen((s) => {
                const next = new Set(s);
                if (!next.delete(item.path)) next.add(item.path);
                return next;
              })
            }
          />
        )}
      />
    </PanelPage>
  );
}

function Changed(props: { file: ReviewFile; open: boolean; onToggle(): void }) {
  const c = usePalette();
  const { view, setView } = useDiffView();
  const { file, open } = props;
  const show = useOpenPanel();
  const [all, setAll] = useState(false);
  const cut = file.path.lastIndexOf('/') + 1;
  let left = all ? Infinity : LINES;
  const lines = file.hunks.reduce((n, h) => n + h.lines.length, 0);
  return (
    <View>
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={`${file.path}，加 ${file.added} 行，减 ${file.removed} 行`}
        accessibilityState={{ expanded: open }}
        onPress={props.onToggle}
        style={({ pressed }) => [styles.head, { opacity: pressed ? 0.5 : 1 }]}
      >
        <Icon
          name={open ? 'chevron-down' : 'chevron'}
          size={16}
          color={c.textTertiary}
        />
        <View style={styles.words}>
          <Text numberOfLines={1} style={[styles.name, { color: c.text }]}>
            {file.path.slice(cut)}
          </Text>
          {cut > 0 && (
            <Text
              numberOfLines={1}
              ellipsizeMode="head"
              style={[styles.dir, { color: c.textTertiary }]}
            >
              {file.path.slice(0, cut - 1)}
            </Text>
          )}
        </View>
        <Text style={[styles.count, { color: c.textDone }]}>+{file.added}</Text>
        {file.removed > 0 && (
          <Text style={[styles.count, { color: c.textError }]}>
            −{file.removed}
          </Text>
        )}
      </Pressable>
      {open && (
        <View accessibilityLabel={`${file.path} 的差异`} style={styles.diff}>
          {file.hunks.map((h) => {
            const shown = h.lines.slice(0, left);
            left -= shown.length;
            if (h.lines.length > 0 && !shown.length) return null;
            return (
              <View
                key={h.key}
                style={[styles.hunk, { borderColor: c.separator }]}
              >
                <View style={styles.hunkHead}>
                  <Text style={[styles.what, { color: c.textTertiary }]}>
                    {names[h.tool] ?? '编辑'}
                  </Text>
                  {copySide.map(([side, label]) => {
                    const text = hunkSide(h, side);
                    return text.trim() ? (
                      <Pressable
                        key={side}
                        accessibilityRole="button"
                        hitSlop={{ top: 8, bottom: 8 }}
                        onPress={() => void copy(text)}
                        style={({ pressed }) => ({
                          opacity: pressed ? 0.5 : 1,
                        })}
                      >
                        <Text style={[styles.side, { color: c.textSecondary }]}>
                          {label}
                        </Text>
                      </Pressable>
                    ) : null;
                  })}
                </View>
                {h.lines.length === 0 && (
                  <Text style={[styles.mono, { color: c.textTertiary }]}>
                    （没有内容）
                  </Text>
                )}
                {view === 'two' ? (
                  <SideBySide
                    lines={shown.map((l) => ({ mark: l.sign, text: l.text }))}
                    font={[styles.half, { color: c.text }]}
                  />
                ) : (
                  shown.map((l, i) => (
                    <Text
                      key={i}
                      style={[
                        styles.mono,
                        { color: c.text },
                        l.sign === '+' && { backgroundColor: c.diffAdd },
                        l.sign === '-' && { backgroundColor: c.diffDel },
                      ]}
                    >
                      {l.sign === '-' ? '−' : l.sign} {l.text}
                    </Text>
                  ))
                )}
              </View>
            );
          })}
          <View style={styles.after}>
            {!all && lines > LINES && (
              <TextButton
                label={`再显示 ${lines - LINES} 行`}
                quiet
                onPress={() => setAll(true)}
              />
            )}
            <TextButton
              label={viewSwitch[view]}
              quiet
              onPress={() => setView(otherView(view))}
            />
            <TextButton
              label="打开这个文件"
              quiet
              onPress={() => show({ panel: 'files', file: file.path })}
            />
          </View>
        </View>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  body: { paddingHorizontal: 20, paddingBottom: space.xl },
  p: { fontSize: 15, lineHeight: 22, paddingVertical: space.sm },
  failed: { flexDirection: 'row', alignItems: 'center' },
  grow: { flex: 1 },
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 54,
    paddingVertical: space.xs,
  },
  words: { flex: 1, minWidth: 0 },
  name: { fontSize: 15, lineHeight: 21, fontWeight: '600' },
  dir: { fontSize: 12, lineHeight: 17 },
  count: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
  diff: { gap: space.sm, paddingBottom: space.sm },
  hunk: {
    overflow: 'hidden',
    paddingBottom: space.sm,
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.control,
  },
  hunkHead: { flexDirection: 'row', alignItems: 'center' },
  side: { fontSize: 12, lineHeight: 17, padding: 6, paddingRight: space.md },
  what: {
    flex: 1,
    fontSize: 12,
    lineHeight: 17,
    paddingHorizontal: space.md,
    paddingVertical: 6,
  },
  half: { fontFamily: 'monospace', fontSize: 12, lineHeight: 19 },
  mono: {
    fontFamily: 'monospace',
    fontSize: 12,
    lineHeight: 19,
    paddingHorizontal: space.md,
  },
  after: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    marginLeft: -space.md,
  },
});
