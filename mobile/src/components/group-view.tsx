import { CHAT } from '@shared/chat';
import { taskDir } from '@shared/sameproject';
import { givenFold, isFolded } from '@shared/foldall';
import { allRows, type Row, type Section } from '@shared/sessionlist';
import { aboutRows, givenLine, givenNote, givenText } from '@shared/sidepages';
import { doingNow } from '@shared/board';
import { useState } from 'react';
import { FlatList, Pressable, StyleSheet, Text, View } from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { useBossesOn } from '@/components/bosses';
import { Icon } from '@/components/icon';
import { IconButton } from '@/components/icon-button';
import { Line } from '@/components/list-parts';
import { GroupIcon, SeenAll } from '@/components/overview';
import { UnseenDot } from '@/components/unseen-dot';
import { ProjectMenu } from '@/components/project-menu';
import { devicesText } from '@/components/task-list';
import { TaskRow } from '@/components/task-row';
import type { TaskListing } from '@/components/use-task-list';
import { usePanes, useTight } from '@/layout/panes';
import { open as openPage } from '@/layout/go';
import { searchHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// The key of all that is at the top of the first page, which is shown as a project is.
export const RECENT = 'recent';

// startIn is where a new task of the group starts: where its newest one is that can take another.
export function startIn(s: Section): [device?: string, dir?: string] {
  const row = allRows(s).find((r) => !r.offline);
  if (!row) return [];
  const { task } = row;
  return s.kind === 'device'
    ? [task.device]
    : [task.device, task.chat ? CHAT : taskDir(task)];
}

// countsOf says how much in a project the user began and how much bosses gave away.
const countsOf = (s: Section): string =>
  [s.total && `你开的 ${s.total} 个`, s.given && givenText(s.given)]
    .filter(Boolean)
    .join('，');

// What a row of the page is: a task, the line for what bosses gave away, or a task behind that.
type Item = { key: string; row?: Row; below?: boolean };

// GroupView is all the tasks of one project.
export function GroupView(props: {
  section: Section;
  listing: TaskListing;
  onBack(): void;
}) {
  const c = usePalette();
  const { section: s, listing } = props;
  const [menu, setMenu] = useState(false);
  const { split, task, hideList } = usePanes();
  const tight = useTight();
  const { boards, deviceName, deviceOnline, folded, me, toggleFolded } =
    useTaskStore();
  const where =
    s.kind === 'device' ? '' : devicesText(s, deviceName, deviceOnline);
  const bosses = useBossesOn(listing.only);
  const about = aboutRows(bosses);
  const fold = givenFold(s.key);
  const open = !isFolded(new Set(folded), fold);
  const { given } = s;
  const items: Item[] = [
    ...s.rows.map((row) => ({ key: row.task.key, row })),
    ...(given ? [{ key: fold[0] }] : []),
    ...(given && open
      ? given.rows.map((row) => ({ key: row.task.key, row, below: true }))
      : []),
  ];
  const line = given && givenLine(given, { about, me, online: deviceOnline });
  return (
    <>
      <View style={[styles.head, tight && styles.headTight]}>
        {split && (
          <IconButton
            icon="sidebar"
            yields
            label="收起任务列表"
            disabled={!task}
            onPress={hideList}
          />
        )}
        <IconButton
          icon="back"
          label="返回全部项目"
          yields={split}
          onPress={props.onBack}
        />
        {s.key !== RECENT && !tight && (
          <GroupIcon
            name={s.name.split(' · ')[0]}
            chat={s.kind === 'chats'}
            device={s.kind === 'device'}
            size={32}
          />
        )}
        <View
          style={[
            styles.words,
            split && styles.wanting,
            tight && styles.wordsTight,
          ]}
        >
          <Text
            numberOfLines={1}
            accessibilityRole="header"
            maxFontSizeMultiplier={tight ? 1.3 : undefined}
            style={[styles.name, tight && styles.nameTight, { color: c.text }]}
          >
            {s.name}
          </Text>
          <Text
            numberOfLines={1}
            style={[styles.about, { color: c.textTertiary }]}
          >
            {(bosses.length && s.key !== RECENT
              ? [where, countsOf(s)]
              : [`${s.total} 个任务`, where]
            )
              .filter(Boolean)
              .join('，')}
          </Text>
        </View>
        {s.key === RECENT ? (
          <SeenAll listing={listing} />
        ) : (
          s.kind === 'project' && (
            <>
              <IconButton
                icon="search"
                yields={split}
                label={`搜索 ${s.name}`}
                onPress={() =>
                  openPage(searchHref(allRows(s)[0].task.key), false)
                }
              />
              <IconButton
                icon="more"
                yields={split}
                label={`${s.name} 的更多操作`}
                onPress={() => setMenu(true)}
              />
            </>
          )
        )}
      </View>
      <FlatList
        keyboardShouldPersistTaps="handled"
        data={items}
        keyExtractor={(i) => i.key}
        initialNumToRender={20}
        style={styles.list}
        contentContainerStyle={styles.content}
        ItemSeparatorComponent={Line}
        renderItem={({ item: { row, below } }) => {
          if (!row)
            return (
              line &&
              given && (
                <GivenLine
                  {...line}
                  unseen={given.unseen && !open}
                  open={open}
                  onPress={() => toggleFolded(fold[0])}
                />
              )
            );
          const props = listing.rowProps(row);
          if (!below) return <TaskRow {...props} />;
          const { task } = row;
          const has = about.get(task.key);
          return (
            <View style={[styles.below, { borderLeftColor: c.separator }]}>
              <TaskRow
                {...props}
                ask={
                  props.ask ?? givenNote(task, has, doingNow(boards, task.id))
                }
                yours={!!has?.yours && task.status !== 'error'}
              />
            </View>
          );
        }}
      />
      {menu && <ProjectMenu section={s} onClose={() => setMenu(false)} />}
    </>
  );
}

// GivenLine is the one line for what bosses gave away in the project, which opens in place (decision 0293).
function GivenLine(props: {
  text: string;
  failed: string;
  yours: boolean;
  unseen: boolean;
  open: boolean;
  onPress(): void;
}) {
  const c = usePalette();
  const { text, failed, yours, unseen, open } = props;
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={[
        text,
        failed,
        yours && '有等你的',
        unseen && '有没看过的',
      ]
        .filter(Boolean)
        .join('，')}
      accessibilityState={{ expanded: open }}
      onPress={props.onPress}
      style={({ pressed }) => [styles.given, { opacity: pressed ? 0.5 : 1 }]}
    >
      <Icon name="bot" size={18} color={c.textSecondary} />
      <Text style={[styles.givenText, { color: c.textSecondary }]}>
        {text}
        {failed !== '' && (
          <>
            {' · '}
            <Text style={{ color: c.textError }}>{failed}</Text>
          </>
        )}
      </Text>
      {yours ? <AwaitingDot /> : unseen && <UnseenDot />}
      <View style={open && styles.over}>
        <Icon name="chevron-down" size={18} color={c.textTertiary} />
      </View>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  given: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 52,
  },
  givenText: { flex: 1, fontSize: 14, lineHeight: 20, fontWeight: '500' },
  over: { transform: [{ rotate: '180deg' }] },
  below: {
    marginLeft: 9,
    paddingLeft: 18,
    borderLeftWidth: StyleSheet.hairlineWidth,
  },
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    minHeight: 60,
    paddingLeft: space.sm,
    paddingRight: 20,
  },
  words: { flex: 1, minWidth: 0, marginLeft: space.md },
  // Asks for as much as its text is long, for which the buttons give way.
  wanting: { flexBasis: 'auto' },
  headTight: { paddingRight: space.sm },
  wordsTight: { marginLeft: space.xs },
  name: { fontSize: 20, lineHeight: 27, fontWeight: '700' },
  nameTight: { fontSize: 17, lineHeight: 24 },
  about: { fontSize: 13, lineHeight: 18 },
  list: { flex: 1 },
  // Clear of the entry for a new task that floats over its end.
  content: { paddingHorizontal: 20, paddingTop: space.sm, paddingBottom: 96 },
});
