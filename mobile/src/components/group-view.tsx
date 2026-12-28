import { CHAT } from '@shared/chat';
import { taskDir } from '@shared/sameproject';
import type { Section } from '@shared/sessionlist';
import { useState } from 'react';
import { FlatList, StyleSheet, Text, View } from 'react-native';

import { IconButton } from '@/components/icon-button';
import { Line } from '@/components/list-parts';
import { GroupIcon, SeenAll } from '@/components/overview';
import { ProjectMenu } from '@/components/project-menu';
import { devicesText } from '@/components/task-list';
import { TaskRow } from '@/components/task-row';
import type { TaskListing } from '@/components/use-task-list';
import { usePanes, useTight } from '@/layout/panes';
import { open } from '@/layout/go';
import { searchHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// The key of all that is at the top of the first page, which is shown as a project is.
export const RECENT = 'recent';

// startIn is where a new task of the group starts: where its newest one is that can take another.
export function startIn(s: Section): [device?: string, dir?: string] {
  const row = s.rows.find((r) => !r.offline);
  if (!row) return [];
  const { task } = row;
  return s.kind === 'device'
    ? [task.device]
    : [task.device, task.chat ? CHAT : taskDir(task)];
}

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
  const { deviceName, deviceOnline } = useTaskStore();
  const where =
    s.kind === 'device' ? '' : devicesText(s, deviceName, deviceOnline);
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
            {[`${s.total} 个任务`, where].filter(Boolean).join('，')}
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
                onPress={() => open(searchHref(s.rows[0].task.key), false)}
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
        data={s.rows}
        keyExtractor={(r) => r.task.key}
        initialNumToRender={20}
        style={styles.list}
        contentContainerStyle={styles.content}
        ItemSeparatorComponent={Line}
        renderItem={({ item }) => <TaskRow {...listing.rowProps(item)} />}
      />
      {menu && <ProjectMenu section={s} onClose={() => setMenu(false)} />}
    </>
  );
}

const styles = StyleSheet.create({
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
