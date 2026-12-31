import {
  markText,
  type PageMark,
  pageMarks,
  pageOf,
  type SidePage,
  sidePages,
} from '@shared/sidepages';
import { type ReactNode, useEffect, useRef, useState } from 'react';
import { Pressable, ScrollView, StyleSheet, Text, View } from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { BossRows, useBossesOn } from '@/components/bosses';
import { CutOffCard } from '@/components/cut-off';
import { ArchiveLink, Waiting, WaitingRows } from '@/components/list-parts';
import { BoardEntry } from '@/components/overview';
import { UnseenDot } from '@/components/unseen-dot';
import { OPENED, type TaskListing } from '@/components/use-task-list';
import { drop, keep, peekKept } from '@/rift/kept';
import { hiddenProjects } from '@/rift/marks';
import { useTaskStore } from '@/rift/tasks';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// useSidePage is which page of the first screen shows: without a boss there is only that of the tasks (decision 0293).
export function useSidePage(): { page: SidePage; paged: boolean } {
  const { sidePage } = useTaskStore();
  const paged = useBossesOn(undefined).length > 0;
  return { page: paged ? sidePage : 'tasks', paged };
}

// PageTitles names both pages; the other one is a tap away and says what it has for the user.
export function PageTitles(props: {
  page: SidePage;
  only: string | undefined;
  // Beside a page there is no more room for them than that, however large the text is.
  split: boolean;
}) {
  const c = usePalette();
  const { state, me, seen, deviceOnline, turnPage } = useTaskStore();
  const hidden = hiddenProjects.useAll();
  const marks = pageMarks({
    tasks: Object.values(state.tasks),
    bosses: useBossesOn(props.only),
    device: props.only,
    me,
    online: deviceOnline,
    seen,
    hidden,
  });
  const { split } = props;
  return (
    <View
      accessibilityRole="tablist"
      style={[styles.titles, split && styles.close]}
    >
      {sidePages.map(([page, name]) => {
        const on = page === props.page;
        const mark: PageMark | undefined = on ? undefined : marks[page];
        return (
          <Pressable
            key={page}
            accessibilityRole="tab"
            accessibilityLabel={mark ? `${name}，${markText[mark]}` : name}
            accessibilityState={{ selected: on }}
            hitSlop={{ left: 8, right: 8 }}
            onPress={() => turnPage(page)}
            style={({ pressed }) => [
              styles.title,
              { opacity: pressed ? 0.5 : 1 },
            ]}
          >
            <Text
              numberOfLines={1}
              maxFontSizeMultiplier={split ? 1.2 : 1.5}
              style={[
                styles.text,
                split && styles.small,
                on ? styles.on : undefined,
                { color: on ? c.text : c.textTertiary },
              ]}
            >
              {name}
            </Text>
            {mark === 'you' && <AwaitingDot />}
            {mark === 'new' && <UnseenDot />}
          </Pressable>
        );
      })}
    </View>
  );
}

// TurnPage turns to the page of the task that was opened from anywhere but the list itself, so that it is found there.
// It stands where it is there on every page, as the list is not.
export function TurnPage({ task }: { task: string | undefined }) {
  const { state, turnPage } = useTaskStore();
  const bosses = useBossesOn(undefined);
  const latest = useRef({ state, bosses, turnPage });
  latest.current = { state, bosses, turnPage };
  // Its device may only now be telling of it.
  const there = !!task && !!state.tasks[task];
  useEffect(() => {
    if (!task || !there) return;
    const inList = peekKept<string>(OPENED) === task;
    drop(OPENED);
    const { state, bosses, turnPage } = latest.current;
    if (!inList) turnPage(pageOf(state.tasks[task], bosses));
  }, [task, there]);
  return null;
}

// BossPage is the second page: the bosses with what they gave away. What needs the user is above it as on the first.
export function BossPage(props: { listing: TaskListing; top?: ReactNode }) {
  const { listing } = props;
  const [start] = useState(() => peekKept<number>('home.at.bosses') || 0);
  return (
    <ScrollView
      keyboardShouldPersistTaps="handled"
      style={styles.list}
      contentContainerStyle={styles.content}
      contentOffset={{ x: 0, y: start }}
      scrollEventThrottle={100}
      onScroll={(e) => keep('home.at.bosses', e.nativeEvent.contentOffset.y)}
    >
      {props.top}
      <BoardEntry />
      <Waiting listing={listing} />
      <WaitingRows listing={listing} />
      <CutOffCard listing={listing} />
      <BossRows listing={listing} />
      <ArchiveLink listing={listing} />
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  titles: { flex: 1, flexDirection: 'row', alignItems: 'center', gap: 16 },
  close: { flexGrow: 1, flexShrink: 0, flexBasis: 'auto', gap: 12 },
  title: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 7,
    minHeight: 44,
  },
  text: { fontSize: 24, lineHeight: 32, fontWeight: '500' },
  small: { fontSize: 19, lineHeight: 26 },
  on: { fontWeight: '700' },
  list: { flex: 1 },
  // Clear of the entry for a new task that floats over its end.
  content: { paddingHorizontal: 20, paddingBottom: 96, paddingTop: space.xs },
});
