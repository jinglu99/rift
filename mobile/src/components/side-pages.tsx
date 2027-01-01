import {
  allTold,
  markText,
  type PageMark,
  pageMarks,
  type SidePage,
  sidePages,
  turnTo,
} from '@shared/sidepages';
import { taskKey } from '@shared/state';
import { worksOn } from '@shared/workview';
import { useRootNavigationState } from 'expo-router';
import { type ReactNode, useEffect, useRef, useState } from 'react';
import {
  Linking,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { BossRows, useBossesOn } from '@/components/bosses';
import { CutOffCard } from '@/components/cut-off';
import { ArchiveLink, Waiting, WaitingRows } from '@/components/list-parts';
import { BoardEntry } from '@/components/overview';
import { UnseenDot } from '@/components/unseen-dot';
import { WorkRows } from '@/components/works';
import { OPENED, type TaskListing } from '@/components/use-task-list';
import { drop, keep, peekKept } from '@/rift/kept';
import { hiddenProjects } from '@/rift/marks';
import { useTaskStore } from '@/rift/tasks';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// useSidePage is which page of the first screen shows: without a boss there is only that of the tasks (decision 0293).
export function useSidePage(): { page: SidePage; paged: boolean } {
  const { sidePage, works } = useTaskStore();
  const bosses = useBossesOn(undefined).length > 0;
  // The works of a boss that was given up are still there to be looked at.
  const paged = bosses || works.list.length > 0;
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
  const { state, me, seen, deviceOnline, turnPage, works } = useTaskStore();
  const hidden = hiddenProjects.useAll();
  const marks = pageMarks({
    tasks: Object.values(state.tasks),
    bosses: useBossesOn(props.only),
    works: worksOn(works.list, props.only),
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
            onPress={() => {
              drop(DUE);
              turnPage(page);
            }}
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

// The task the page is still to be turned to. Once the user turns it themselves it stays as they have it.
const DUE = 'home.due';

// useOpening is different each time a task is opened, also one that is open already: by its page, a new one of which is
// put over the others, and by a link such as that of a notification, which only names the page that is there.
function useOpening(task: string | undefined): string {
  const [links, setLinks] = useState(0);
  useEffect(() => {
    if (!task) return;
    const sub = Linking.addEventListener('url', ({ url }) => {
      const [area, device, id] = url.split(/[?#]/)[0].split('/').slice(-3);
      // Neither has anything in it that a link would write another way.
      if (area === 'task' && taskKey(device, id) === task)
        setLinks((n) => n + 1);
    });
    return () => sub.remove();
  }, [task]);
  return `${pageKey(useRootNavigationState())} ${links}`;
}

type Level = {
  index?: number;
  routes: { name: string; key?: string; state?: unknown }[];
};

// pageKey is the page that shows in the columns, whatever lies over all of them.
function pageKey(level: Level | undefined): string {
  for (const r of level?.routes ?? []) {
    const inside = r.state as Level | undefined;
    if (r.name === '(main)')
      return (
        inside?.routes[inside.index ?? inside.routes.length - 1]?.key ?? ''
      );
    const found = pageKey(inside);
    if (found) return found;
  }
  return '';
}

// TurnPage turns to the page of the task that was opened from anywhere but the list itself, so that it is found there.
// It stands where it is there on every page, as the list is not.
export function TurnPage({ task }: { task: string | undefined }) {
  const { state, devices, order, deviceOnline, turnPage, works } =
    useTaskStore();
  const { list, read } = works;
  const bosses = useBossesOn(undefined);
  const opening = useOpening(task);
  useEffect(() => {
    keep(DUE, peekKept<string>(OPENED) === task ? undefined : task);
    drop(OPENED);
  }, [task, opening]);
  const open = task ? state.tasks[task] : undefined;
  const told = devices !== null && allTold(order, deviceOnline, state.marked);
  const latest = useRef(turnPage);
  latest.current = turnPage;
  useEffect(() => {
    if (!open || peekKept<string>(DUE) !== open.key) return;
    const to = turnTo(open, bosses, told, { list, read });
    if (!to) return;
    drop(DUE);
    latest.current(to);
  }, [opening, open, bosses, told, list, read]);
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
      <WorkRows listing={listing} />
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
