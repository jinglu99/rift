import { ALL, counted, placeOf, things, waitingIn } from '@shared/board';
import { noneThere, ownMachines } from '@shared/devices';
import { relativeTime } from '@shared/format';
import { handsIn, offBoard } from '@shared/line';
import { isMuted } from '@shared/projectmenu';
import { firstRows } from '@shared/recent';
import { isUnseen } from '@shared/seen';
import { activeAt, onlyBackground } from '@shared/state';
import { waitNow } from '@shared/waits';
import {
  allRows,
  isPinned,
  needsYou,
  type Row,
  rowNote,
  type Section,
} from '@shared/sessionlist';
import { memo, type ReactNode, useState } from 'react';
import {
  FlatList,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { useBossesOn } from '@/components/bosses';
import { CutOffCard } from '@/components/cut-off';
import { Icon } from '@/components/icon';
import { RightClick } from '@/components/input-view';
import {
  ArchiveLink,
  Heading,
  Line,
  NoTasks,
  Waiting,
  WaitingRows,
} from '@/components/list-parts';
import { ProjectIcon } from '@/components/project-icon';
import { ProjectMenu } from '@/components/project-menu';
import { Spinner } from '@/components/spinner';
import { useWaited, WaitMark } from '@/components/waits';
import { devicesText } from '@/components/task-list';
import { TaskRow } from '@/components/task-row';
import { TextButton } from '@/components/text-button';
import { UnseenDot } from '@/components/unseen-dot';
import type { TaskListing } from '@/components/use-task-list';
import { open } from '@/layout/go';
import { usePanes, useTight } from '@/layout/panes';
import { keep, peekKept } from '@/rift/kept';
import { useTaskStore } from '@/rift/tasks';
import { radius, shadow, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// Overview is the first page: what needs the user, what is going on, and then only the projects, each leading to its
// tasks (decision 0148). Grouped by device it is the same with devices.
export function Overview(props: {
  listing: TaskListing;
  // Shown above it all, and scrolls away with it.
  top?: ReactNode;
  onGroup(section: Section): void;
  // Leads to all that is at the top.
  onRecent(): void;
}) {
  const { listing } = props;
  const { list, only } = listing;
  const { split, task: shown } = usePanes();
  const { view, me, deviceName, deviceOnline, seen, muted } = useTaskStore();
  const [start] = useState(() => peekKept<number>('home.at') || 0);
  const groups = list.sections.filter((s) => allRows(s).length);
  // Conversations stand above the heading of the projects.
  const chats = groups.filter((s) => s.kind === 'chats');
  const bossed = useBossesOn(only).length > 0;
  const [menu, setMenu] = useState<Section | null>(null);
  // Beside a page they are rows: there is no room for cards, and a swipe there folds the list.
  const rows = (name: string, of: Row[], mark?: ReactNode, right?: ReactNode) =>
    of.length > 0 && (
      <View style={styles.part}>
        <Heading mark={mark} right={right}>
          {name}
        </Heading>
        {of.map((row, i) => (
          <View key={row.task.key}>
            {i > 0 && <Line />}
            <TaskRow {...listing.rowProps(row)} />
          </View>
        ))}
      </View>
    );
  const group = (s: Section) => (
    <GroupRow
      key={s.key}
      section={s}
      now={listing.now}
      me={me}
      split={split}
      selected={split && allRows(s).some((r) => r.task.key === shown)}
      unseen={!!s.unseen}
      bossed={bossed}
      deviceName={deviceName}
      deviceOnline={deviceOnline}
      muted={!!s.places && isMuted(s.places, muted)}
      onGroup={props.onGroup}
      onMenu={setMenu}
    />
  );
  const now = listing.recent;
  const first = firstRows(now, me);
  const more = now.length - first.length;
  const actions = (
    <>
      <SeenAll listing={listing} />
      {more > 0 && (
        <More
          count={more}
          unseen={now.some(
            (r) => !first.includes(r) && isUnseen(r.task, me, seen),
          )}
          onPress={props.onRecent}
        />
      )}
    </>
  );
  return (
    <>
      <FlatList
        keyboardShouldPersistTaps="handled"
        data={groups.filter((s) => s.kind !== 'chats')}
        keyExtractor={(s) => s.key}
        initialNumToRender={16}
        style={styles.list}
        contentContainerStyle={styles.content}
        contentOffset={{ x: 0, y: start }}
        scrollEventThrottle={100}
        onScroll={(e) => keep('home.at', e.nativeEvent.contentOffset.y)}
        ListHeaderComponent={
          <>
            {props.top}
            <BoardEntry />
            <Waiting listing={listing} />
            <WaitingRows listing={listing} />
            <CutOffCard listing={listing} />
            {split
              ? rows('最近', first, undefined, actions)
              : now.length > 0 && (
                  <View style={styles.part}>
                    <Heading right={actions}>最近</Heading>
                    <ScrollView
                      horizontal
                      showsHorizontalScrollIndicator={false}
                      style={styles.strip}
                      contentContainerStyle={styles.cards}
                    >
                      {first.map((row) => (
                        <NowCard
                          key={row.task.key}
                          row={row}
                          alone={now.length === 1}
                          listing={listing}
                        />
                      ))}
                    </ScrollView>
                  </View>
                )}
            {chats.length > 0 && (
              <View style={styles.part}>{chats.map(group)}</View>
            )}
            {groups.length > chats.length && (
              <View style={styles.part}>
                <Heading>{view.group === 'device' ? '设备' : '项目'}</Heading>
              </View>
            )}
          </>
        }
        ListEmptyComponent={groups.length ? undefined : <NoTasks only={only} />}
        ItemSeparatorComponent={Line}
        renderItem={({ item }) => group(item)}
        ListFooterComponent={<ArchiveLink listing={listing} />}
      />
      {menu && <ProjectMenu section={menu} onClose={() => setMenu(null)} />}
    </>
  );
}

// BoardEntry leads to the board, and says how much of it waits.
export function BoardEntry() {
  const c = usePalette();
  const { boards, categories, deviceName, deviceOnline, devices } =
    useTaskStore();
  const { split } = usePanes();
  const tight = useTight();
  const all = things(boards);
  const hands = handsIn({ boards, categories, online: deviceOnline, tab: ALL });
  const waiting = waitingIn(all);
  const sure = counted(all);
  // As many as the board itself lists.
  const going =
    sure.filter((t) => placeOf(t) === 'now').length +
    offBoard(hands, boards, deviceName).length;
  const finished = sure.filter((t) => placeOf(t) === 'finished').length;
  const says = [
    waiting && `${waiting} 件等你`,
    going && `${going} 件在做`,
    !waiting && !going && finished && `${finished} 件已完成，等检查`,
    noneThere(ownMachines(devices ?? [])) && '电脑都离线了',
  ].filter(Boolean);
  // Nothing has a board yet, or could.
  if (!Object.keys(boards).length) return null;
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={['任务板', ...says].join('，')}
      onPress={() => open('/board', split)}
      style={({ pressed }) => [
        styles.board,
        tight && styles.boardTight,
        { backgroundColor: c.surface, boxShadow: shadow.token },
        pressed && { opacity: 0.7 },
      ]}
    >
      <Icon name="board" size={20} color={c.text} />
      <View style={tight ? styles.words : styles.boardWords}>
        <Text
          numberOfLines={1}
          maxFontSizeMultiplier={tight ? 1.3 : undefined}
          style={[styles.boardText, { color: c.text }]}
        >
          任务板
        </Text>
        {(!tight || says.length > 0) && (
          <Text
            numberOfLines={tight ? 3 : 1}
            style={[
              tight ? styles.meta : styles.where,
              !tight && styles.right,
              { color: c.textTertiary },
            ]}
          >
            {says.join('，')}
          </Text>
        )}
      </View>
      {waiting > 0 && <AwaitingDot />}
      <Icon name="chevron" size={17} color={c.textTertiary} />
    </Pressable>
  );
}

// SeenAll puts aside what stays until it is looked at, also what the user followed on a computer.
export function SeenAll({ listing }: { listing: TaskListing }) {
  const { me, seen, dismiss } = useTaskStore();
  const unseen = listing.list.recent
    .map((r) => r.task)
    .filter((t) => isUnseen(t, me, seen));
  if (unseen.length < 2) return null;
  return (
    <View style={styles.flat}>
      <TextButton label="全部看过" quiet onPress={() => dismiss(unseen)} />
    </View>
  );
}

// More leads to all of what only the first few show of; it says when there is something new among the others.
function More(props: { count: number; unseen: boolean; onPress(): void }) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={`更多，还有 ${props.count} 个`}
      hitSlop={{ top: 6, bottom: 6 }}
      onPress={props.onPress}
      style={({ pressed }) => [styles.more, { opacity: pressed ? 0.5 : 1 }]}
    >
      {props.unseen && <UnseenDot />}
      <Text style={[styles.moreText, { color: c.textSecondary }]}>更多</Text>
      <Icon name="chevron" size={16} color={c.textTertiary} />
    </Pressable>
  );
}

// NowCard is a task that is worked on, came to an end a short while ago or was pinned.
function NowCard(props: {
  row: Row;
  // The only one, which takes the whole width.
  alone: boolean;
  listing: TaskListing;
}) {
  const c = usePalette();
  const { row, listing } = props;
  const { task } = row;
  const { deviceName, me, seen } = useTaskStore();
  const failed = task.status === 'error';
  const background = onlyBackground(task) && !row.offline;
  const wait = waitNow(task, () => !row.offline);
  const place = [
    useWaited(wait),
    row.project,
    row.device === undefined ? '' : deviceName(row.device),
    background && !wait ? rowNote(task, me, row.offline) : '',
  ]
    .filter(Boolean)
    .join('，');
  return (
    <RightClick
      onMenu={() => listing.openMenu(task)}
      style={props.alone ? styles.alone : styles.one}
    >
      <Pressable
        accessible={false}
        onPress={() => listing.openTask(task)}
        onLongPress={() => listing.openMenu(task)}
        style={({ pressed }) => [
          styles.card,
          {
            backgroundColor: c.surface,
            boxShadow: shadow.token,
            opacity: pressed ? 0.7 : 1,
          },
        ]}
      >
        <View style={styles.cardTop}>
          <GroupIcon name={row.project ?? ''} chat={!!task.chat} size={18} />
          <Text
            numberOfLines={1}
            style={[styles.cardPlace, { color: c.textSecondary }]}
          >
            {place}
          </Text>
          {wait && !wait.background ? (
            <WaitMark size={14} />
          ) : task.status === 'running' && !row.offline ? (
            <Spinner size={14} />
          ) : (
            <>
              {isUnseen(task, me, seen) && <UnseenDot />}
              {isPinned(task, me) && (
                <Icon name="pin" size={14} color={c.textTertiary} />
              )}
              {wait ? (
                <WaitMark size={14} />
              ) : background ? (
                <Spinner size={14} />
              ) : (
                <Text
                  style={[
                    styles.meta,
                    { color: failed ? c.textError : c.textTertiary },
                  ]}
                >
                  {failed ? '出错' : relativeTime(activeAt(task), listing.now)}
                </Text>
              )}
            </>
          )}
        </View>
        <Text
          numberOfLines={1}
          accessibilityRole="link"
          accessibilityHint={row.offline ? '设备离线' : '长按打开操作菜单'}
          onPress={() => listing.openTask(task)}
          onLongPress={() => listing.openMenu(task)}
          style={[
            styles.cardTitle,
            { color: row.offline ? c.textTertiary : c.text },
          ]}
        >
          {task.title || '未命名任务'}
        </Text>
      </Pressable>
    </RightClick>
  );
}

// GroupIcon is a project's letter, or what stands for chats.
export function GroupIcon(props: {
  name: string;
  chat?: boolean;
  device?: boolean;
  size: number;
}) {
  const c = usePalette();
  const { size } = props;
  if (!props.chat && !props.device)
    return <ProjectIcon name={props.name} size={size} />;
  return (
    <View
      style={[
        styles.icon,
        {
          width: size,
          height: size,
          borderRadius: Math.round(size * 0.3),
          backgroundColor: c.fill,
        },
      ]}
    >
      <Icon
        name={props.chat ? 'message' : 'laptop'}
        size={Math.round(size * 0.55)}
        color={c.textSecondary}
      />
    </View>
  );
}

// groupCounts says how much in a group the user began and how much bosses gave away.
export const groupCounts = (s: Section): string =>
  s.kind === 'chats' && !s.given
    ? `${s.total} 段`
    : [
        s.total && `你开的 ${s.total} 个`,
        s.given && `总管派的 ${s.given.tasks.length} 件`,
      ]
        .filter(Boolean)
        .join('，');

// GroupRow is a project with the newest of its tasks. The page is drawn again with every event of any task, most of which
// change none of its rows.
const GroupRow = memo(function GroupRow(props: {
  section: Section;
  now: Date;
  me: string;
  split: boolean;
  // The task beside the list is one of its own.
  selected: boolean;
  // One of them ended and was not looked at yet.
  unseen: boolean;
  // There are bosses: it says how much of it is theirs.
  bossed: boolean;
  deviceName(device: string): string;
  deviceOnline(device: string): boolean;
  // Its tasks send no notifications.
  muted: boolean;
  onGroup(section: Section): void;
  onMenu(section: Section): void;
}) {
  const c = usePalette();
  const { section: s, split, me, deviceName, deviceOnline } = props;
  const tight = useTight();
  const rows = allRows(s);
  const newest = rows.reduce((a, b) =>
    Date.parse(b.time) > Date.parse(a.time) ? b : a,
  );
  const offline = rows.every((r) => r.offline);
  const waits = rows.some((r) => needsYou(r.task, me, deviceOnline));
  const runs = rows.filter(
    (r) =>
      (r.task.status === 'running' || onlyBackground(r.task)) && !r.offline,
  );
  const works = runs.some((r) => !waitNow(r.task, deviceOnline));
  const failed = newest.task.status === 'error';
  const where =
    s.kind === 'device'
      ? offline
        ? '离线'
        : ''
      : devicesText(s, deviceName, deviceOnline);
  const color = offline ? c.textTertiary : c.text;
  const said = [
    s.name,
    where,
    props.bossed ? groupCounts(s) : `${s.total} 个任务`,
    waits ? '有任务等你处理' : runs.length ? '有任务在跑' : '',
    props.unseen ? '有没看过的' : '',
    props.muted ? '免打扰' : '',
  ];
  const menu = s.kind === 'project' ? () => props.onMenu(s) : undefined;
  return (
    <RightClick onMenu={menu}>
      <Pressable
        testID="group"
        accessibilityRole="button"
        accessibilityLabel={said.filter(Boolean).join('，')}
        accessibilityHint={
          s.kind === 'project' ? '长按打开操作菜单' : undefined
        }
        onPress={() => props.onGroup(s)}
        onLongPress={menu}
        style={({ pressed }) => [
          styles.group,
          (pressed || props.selected) && {
            backgroundColor: c.selected,
          },
        ]}
      >
        <GroupIcon
          name={s.name.split(' · ')[0]}
          chat={s.kind === 'chats'}
          device={s.kind === 'device'}
          size={split ? 36 : 44}
        />
        <View style={styles.words}>
          <View style={styles.row}>
            <Text numberOfLines={1} style={[styles.name, { color }]}>
              {s.name}
            </Text>
            <Text
              numberOfLines={1}
              style={[styles.where, { color: c.textTertiary }]}
            >
              {/* What little there is of it says nothing; the name needs the room. */}
              {tight || props.bossed ? '' : where}
            </Text>
            {props.muted && (
              <Icon name="bell-off" size={13} color={c.textTertiary} />
            )}
            <Text style={[styles.meta, { color: c.textTertiary }]}>
              {relativeTime(newest.time, props.now)}
            </Text>
          </View>
          <View style={styles.row}>
            <Text
              numberOfLines={props.bossed && tight ? 2 : 1}
              style={[styles.newest, { color: c.textTertiary }]}
            >
              {props.bossed
                ? [where, groupCounts(s)].filter(Boolean).join(' · ')
                : newest.task.title || '未命名任务'}
            </Text>
            {waits ? (
              <AwaitingDot />
            ) : works ? (
              <Spinner size={13} />
            ) : runs.length ? (
              <WaitMark size={13} />
            ) : failed ? (
              <Text style={[styles.meta, { color: c.textError }]}>出错</Text>
            ) : null}
            {props.unseen && <UnseenDot />}
            {!props.bossed && (
              <Text
                style={[styles.meta, styles.total, { color: c.textSecondary }]}
              >
                {s.total} 个
              </Text>
            )}
          </View>
        </View>
        {!split && <Icon name="chevron" size={17} color={c.textTertiary} />}
      </Pressable>
    </RightClick>
  );
});

const styles = StyleSheet.create({
  list: { flex: 1 },
  // Clear of the entry for a new task that floats over its end.
  content: { paddingHorizontal: 20, paddingBottom: 96 },
  board: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 52,
    marginTop: space.sm,
    paddingHorizontal: space.lg,
    borderRadius: 16,
  },
  // Its numbers are below its name.
  boardTight: { gap: 10, paddingHorizontal: 14, paddingVertical: space.sm },
  boardWords: {
    flex: 1,
    minWidth: 0,
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
  },
  boardText: { fontSize: 16, lineHeight: 23, fontWeight: '600' },
  right: { textAlign: 'right' },
  part: { marginTop: space.lg },
  // The line it is on stays as high as it is without it.
  flat: { marginVertical: -space.sm },
  more: { flexDirection: 'row', alignItems: 'center', gap: 4, minHeight: 32 },
  moreText: { fontSize: 15, lineHeight: 21, fontWeight: '600' },
  strip: { marginHorizontal: -20, flexGrow: 0 },
  // Room for the shadows, which the strip would cut off.
  cards: {
    minWidth: '100%',
    gap: 10,
    paddingHorizontal: 20,
    paddingTop: space.xs,
    paddingBottom: space.sm,
  },
  card: { gap: 6, padding: 14, borderRadius: 18 },
  one: { width: 232 },
  alone: { flex: 1 },
  cardTop: { flexDirection: 'row', alignItems: 'center', gap: 7 },
  cardPlace: { flex: 1, fontSize: 13, lineHeight: 18, fontWeight: '500' },
  cardTitle: { fontSize: 16, lineHeight: 22, fontWeight: '600' },
  icon: { alignItems: 'center', justifyContent: 'center' },
  group: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    minHeight: 74,
    marginHorizontal: -space.md,
    paddingHorizontal: space.md,
    borderRadius: radius.container,
  },
  words: { flex: 1, minWidth: 0, gap: 2 },
  row: { flexDirection: 'row', alignItems: 'center', gap: space.sm },
  name: { fontSize: 18, lineHeight: 25, fontWeight: '700', flexShrink: 1 },
  where: { flex: 1, minWidth: 0, fontSize: 13, lineHeight: 18 },
  meta: { fontSize: 13, lineHeight: 18 },
  newest: { flex: 1, minWidth: 0, fontSize: 14, lineHeight: 20 },
  total: { fontWeight: '500' },
});
