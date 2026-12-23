import { relativeTime } from '@shared/format';
import {
  bulkDelete,
  bulkPlan,
  type BulkPlan,
  type BulkVerb,
  choose,
  isFiltered,
  noFilter,
  projectChoices,
  projectOf,
  type SortKey,
  type TableFilter,
  tableRows,
  type TableSort,
  undoOf,
  whereOffline,
  withWorktree,
} from '@shared/sessiontable';
import { categoryDesc } from '@shared/settingsnav';
import { activeAt, type DeviceTask } from '@shared/state';
import { router } from 'expo-router';
import { useMemo, useState } from 'react';
import {
  FlatList,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';

import { Button } from '@/components/button';
import { Drop } from '@/components/device-filter';
import { Icon } from '@/components/icon';
import { IconButton } from '@/components/icon-button';
import { Line } from '@/components/list-parts';
import { Confirm } from '@/components/settings/confirm';
import { MenuSheet } from '@/components/settings/menu-sheet';
import { Segments, SheetSwitch } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { goBack } from '@/layout/go';
import { Page, PageHead } from '@/layout/page';
import { usePanes } from '@/layout/panes';
import { useBulk } from '@/rift/bulk';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useNow } from '@/rift/use-now';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const idleChoices: [number, string][] = [
  [0, '不限'],
  [7, '7 天以前'],
  [30, '30 天以前'],
  [90, '90 天以前'],
];
const states = [
  ['all', '全部'],
  ['open', '未归档'],
  ['archived', '已归档'],
] as const;
const sorts: Record<SortKey, string> = {
  activity: '最近活动',
  created: '创建时间',
  title: '标题',
};
const doing: Record<BulkVerb, string> = {
  delete: '正在删除',
  archive: '正在归档',
  unarchive: '正在取消归档',
};

const statusText = (t: DeviceTask, me: string) =>
  ({
    idle: '',
    running: '运行中',
    waiting:
      !t.created_by || t.created_by === me
        ? '等你处理'
        : `等${t.created_by_name || '对方'}处理`,
    error: '出错',
    interrupted: '已中断',
  })[t.status];

// SessionsPage is every task there is, to narrow down, pick and clean up.
export function SessionsPage() {
  const c = usePalette();
  const { split } = usePanes();
  const store = useTaskStore();
  const { state, me, order, same, deviceName, deviceOnline, devices } = store;
  const now = useNow();
  const bulk = useBulk();
  const [filter, setFilter] = useState<TableFilter>(noFilter);
  const [sort, setSort] = useState<TableSort>({ by: 'activity', up: false });
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set());
  const [open, setOpen] = useState<
    'device' | 'project' | 'idle' | 'sort' | null
  >(null);
  const [asking, setAsking] = useState(false);
  const [worktrees, setWorktrees] = useState(false);

  const tasks = useMemo(() => Object.values(state.tasks), [state.tasks]);
  const rows = useMemo(
    () => tableRows(tasks, filter, sort, same, now),
    [tasks, filter, sort, same, now],
  );
  const projects = useMemo(() => projectChoices(tasks, same), [tasks, same]);
  const owns = (id: string) =>
    devices?.find((d) => d.info.device_id === id)?.mine !== false;
  // Only what can be seen can be picked, so nothing out of sight is ever deleted.
  const narrow = (part: Partial<TableFilter>) => {
    const next = { ...filter, ...part };
    const shown = new Set(
      tableRows(tasks, next, sort, same, now).map((t) => t.key),
    );
    setFilter(next);
    setPicked(new Set([...picked].filter((k) => shown.has(k))));
  };
  const { open: usable, chosen, all } = choose(rows, picked, deviceOnline);
  const plan = (verb: BulkVerb) => bulkPlan(verb, chosen, me, deviceOnline);
  const deletion = plan('delete');
  const start = async (
    verb: BulkVerb,
    p: BulkPlan,
    worktree?: (t: DeviceTask) => boolean,
  ) => {
    const { done } = await bulk.start(verb, p, worktree);
    // What was not done stays picked, with the reason beside it.
    setPicked((k) => new Set([...k].filter((x) => !done.includes(x))));
  };
  const pick = (key: string) =>
    setPicked((p) => {
      const next = new Set(p);
      if (!next.delete(key)) next.add(key);
      return next;
    });
  const undo = bulk.last && undoOf(bulk.last, tasks);
  const many = order.length > 1;
  const ask = bulkDelete(deletion, tasks, me, owns);
  const quiet = { color: c.textTertiary };
  const offline = whereOffline(tasks, deviceOnline, deviceName);
  const archivable = plan('archive');
  const archived = plan('unarchive');

  const menus = {
    device: {
      title: '设备',
      items: [undefined, ...order].map((d) => ({
        label: d === undefined ? '全部' : deviceName(d),
        checked: filter.device === d,
        onPick: () => narrow({ device: d }),
      })),
    },
    project: {
      title: '项目',
      items: [undefined, ...projects].map((p) => ({
        label: p?.name ?? '全部',
        project: p && p.key !== 'chats' ? p.name : undefined,
        checked: filter.project === p?.key,
        onPick: () => narrow({ project: p?.key }),
      })),
    },
    idle: {
      title: '最近活动',
      items: idleChoices.map(([n, label]) => ({
        label,
        checked: filter.idleDays === n,
        onPick: () => narrow({ idleDays: n }),
      })),
    },
    sort: {
      title: '排序',
      items: (Object.keys(sorts) as SortKey[]).map((by) => ({
        label: sorts[by],
        checked: sort.by === by,
        onPick: () => setSort({ by, up: by === 'title' }),
      })),
    },
  };
  return (
    <Page>
      <PageHead
        title="任务和对话"
        back={split ? false : { go: goBack }}
        right={
          usable.length > 0 && (
            <TextButton
              label={all ? '全不选' : '全选'}
              onPress={() =>
                setPicked(new Set(all ? [] : usable.map((t) => t.key)))
              }
            />
          )
        }
      />
      <FlatList
        data={rows}
        extraData={[picked, bulk.last]}
        keyExtractor={(t) => t.key}
        initialNumToRender={16}
        keyboardShouldPersistTaps="handled"
        contentContainerStyle={styles.body}
        ItemSeparatorComponent={Line}
        ListHeaderComponent={
          <View style={styles.top}>
            <Text style={[styles.meta, quiet]}>
              {categoryDesc('sessions', 'phone')}
            </Text>
            <Text style={[styles.meta, { color: c.textSecondary }]}>
              {[
                `一共 ${tasks.length} 个`,
                `${tasks.filter((t) => t.archived).length} 个已归档`,
                offline,
                isFiltered(filter) && `筛选出 ${rows.length} 个`,
              ]
                .filter(Boolean)
                .join('，')}
            </Text>
            <TextInput
              accessibilityLabel="按标题筛选"
              placeholder="按标题筛选"
              placeholderTextColor={c.textTertiary}
              autoCapitalize="none"
              value={filter.title}
              onChangeText={(title) => narrow({ title })}
              style={[styles.find, { color: c.text, backgroundColor: c.fill }]}
            />
            <Segments
              label="归档"
              options={states}
              value={filter.state}
              onPick={(s) => narrow({ state: s })}
            />
            <ScrollView
              horizontal
              showsHorizontalScrollIndicator={false}
              contentContainerStyle={styles.drops}
            >
              {many && (
                <Drop
                  text={
                    filter.device === undefined
                      ? '全部设备'
                      : deviceName(filter.device)
                  }
                  label="筛选设备"
                  onPress={() => setOpen('device')}
                />
              )}
              <Drop
                text={
                  filter.project === undefined
                    ? '全部项目'
                    : (projects.find((p) => p.key === filter.project)?.name ??
                      '已经没有了')
                }
                label="筛选项目"
                onPress={() => setOpen('project')}
              />
              <Drop
                text={
                  filter.idleDays
                    ? `活动在 ${idleChoices.find(([n]) => n === filter.idleDays)![1]}`
                    : '活动时间不限'
                }
                label="筛选最近活动"
                onPress={() => setOpen('idle')}
              />
              <Drop
                text={`按${sorts[sort.by]}`}
                label="排序"
                onPress={() => setOpen('sort')}
              />
            </ScrollView>
            {bulk.last && (
              <View
                accessibilityLabel="结果"
                style={[styles.done, { backgroundColor: c.fill }]}
              >
                <View style={styles.words}>
                  <Text
                    accessibilityRole="alert"
                    style={[styles.said, { color: c.text }]}
                  >
                    {bulk.last.text}
                  </Text>
                  {bulk.last.left.map((l) => (
                    <Text key={l} style={[styles.meta, quiet]}>
                      {l}
                    </Text>
                  ))}
                </View>
                {undo && (
                  <TextButton
                    label="撤销"
                    onPress={() => void start(undo.verb, undo.plan)}
                  />
                )}
                <IconButton
                  icon="close"
                  label="知道了"
                  onPress={bulk.putAway}
                />
              </View>
            )}
          </View>
        }
        ListEmptyComponent={
          <View style={styles.none}>
            <Text style={[styles.said, quiet]}>
              {isFiltered(filter)
                ? '没有符合条件的任务和对话'
                : '还没有任务和对话'}
            </Text>
            {isFiltered(filter) && (
              <TextButton label="清除筛选" onPress={() => narrow(noFilter)} />
            )}
          </View>
        }
        renderItem={({ item: t }) => {
          const online = deviceOnline(t.device);
          const on = online && picked.has(t.key);
          const failed = bulk.last?.failed[t.key];
          return (
            <View style={styles.row}>
              <Pressable
                accessibilityRole="checkbox"
                accessibilityLabel={`选中 ${t.title}`}
                accessibilityState={{ checked: on, disabled: !online }}
                disabled={!online}
                onPress={() => pick(t.key)}
                style={styles.tick}
              >
                <View
                  style={[
                    styles.box,
                    {
                      borderColor: on ? c.cta : c.borderStrong,
                      backgroundColor: on ? c.cta : 'transparent',
                      opacity: online ? 1 : 0.35,
                    },
                  ]}
                >
                  {on && (
                    <Icon
                      name="check"
                      size={15}
                      weight={2.6}
                      color={c.ctaText}
                    />
                  )}
                </View>
              </Pressable>
              <Pressable
                accessibilityRole="link"
                accessibilityLabel={t.title}
                disabled={!online}
                onPress={() => router.push(taskHref(t.device, t.id))}
                style={({ pressed }) => [
                  styles.words,
                  styles.about,
                  { opacity: pressed ? 0.5 : 1 },
                ]}
              >
                <Text
                  numberOfLines={1}
                  style={[
                    styles.title,
                    { color: online ? c.text : c.textTertiary },
                  ]}
                >
                  {t.title || '未命名任务'}
                </Text>
                <Text
                  numberOfLines={1}
                  style={[
                    styles.meta,
                    { color: failed ? c.textError : c.textTertiary },
                  ]}
                >
                  {failed ??
                    [
                      projectOf(t, same).name,
                      many && deviceName(t.device),
                      online ? statusText(t, me) : '设备离线',
                      t.archived && '已归档',
                      relativeTime(activeAt(t), now),
                    ]
                      .filter(Boolean)
                      .join('，')}
                </Text>
              </Pressable>
            </View>
          );
        }}
      />
      {bulk.running ? (
        <View style={[styles.bar, { borderTopColor: c.separator }]}>
          <Text
            accessibilityRole="summary"
            style={[styles.said, { color: c.text }]}
          >
            {doing[bulk.running.verb]} {bulk.running.finished} /{' '}
            {bulk.running.total}
          </Text>
        </View>
      ) : (
        chosen.length > 0 && (
          <View
            accessibilityLabel="对选中的操作"
            style={[styles.bar, { borderTopColor: c.separator }]}
          >
            <Text style={[styles.said, { color: c.text }]}>
              已选 {chosen.length} 个
            </Text>
            <View style={styles.acts}>
              {archivable.take.length > 0 && (
                <Button
                  label={`归档 ${archivable.take.length} 个`}
                  onPress={() => void start('archive', archivable)}
                  style={styles.act}
                />
              )}
              {archived.take.length > 0 && (
                <Button
                  label={`取消归档 ${archived.take.length} 个`}
                  onPress={() => void start('unarchive', archived)}
                  style={styles.act}
                />
              )}
              <Button
                label={`删除 ${deletion.take.length} 个`}
                danger
                disabled={!deletion.take.length}
                onPress={() => {
                  setWorktrees(false);
                  setAsking(true);
                }}
                style={styles.act}
              />
            </View>
          </View>
        )
      )}
      {open && <MenuSheet {...menus[open]} onClose={() => setOpen(null)} />}
      {asking && deletion.take.length > 0 && (
        <Confirm
          title={ask.title}
          body={[
            '聊天记录和附件会从 Rift 里删掉，不能恢复。项目里的文件不受影响。',
            ...ask.list.map((l) => `· ${l}`),
            ask.claude && 'Claude Code 自己留的会话记录不会删。',
          ]
            .filter(Boolean)
            .join('\n')}
          action={ask.confirm}
          onYes={async () => {
            void start('delete', deletion, withWorktree(worktrees, owns));
            return null;
          }}
          onClose={() => setAsking(false)}
        >
          {ask.worktrees > 0 && (
            <SheetSwitch
              label={`同时删除它们的 ${ask.worktrees} 个 worktree 目录`}
              note="里面有没提交改动的会保留"
              on={worktrees}
              onChange={setWorktrees}
            />
          )}
        </Confirm>
      )}
    </Page>
  );
}

const styles = StyleSheet.create({
  body: {
    width: '100%',
    maxWidth: 720,
    paddingHorizontal: 20,
    paddingBottom: space.xl,
  },
  top: { gap: space.sm, paddingBottom: space.sm },
  meta: { fontSize: 13, lineHeight: 18 },
  find: {
    minHeight: 46,
    fontSize: 16,
    paddingHorizontal: 14,
    borderRadius: radius.control,
  },
  drops: { gap: 18, alignItems: 'center', minHeight: 40 },
  done: {
    flexDirection: 'row',
    alignItems: 'center',
    paddingLeft: 14,
    paddingVertical: space.xs,
    borderRadius: radius.container,
  },
  said: { fontSize: 15, lineHeight: 21 },
  none: { alignItems: 'center', paddingVertical: space.xl },
  row: { flexDirection: 'row', alignItems: 'center', minHeight: 62 },
  tick: {
    width: 44,
    minHeight: 48,
    marginLeft: -space.sm,
    alignItems: 'center',
    justifyContent: 'center',
  },
  box: {
    width: 22,
    height: 22,
    borderWidth: 1.5,
    borderRadius: 7,
    alignItems: 'center',
    justifyContent: 'center',
  },
  words: { flex: 1, minWidth: 0 },
  about: { paddingVertical: space.sm },
  title: { fontSize: 16, lineHeight: 23, fontWeight: '500' },
  bar: {
    width: '100%',
    maxWidth: 720,
    gap: space.sm,
    paddingHorizontal: 20,
    paddingVertical: space.md,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  acts: { flexDirection: 'row', gap: space.sm },
  act: { flex: 1, paddingHorizontal: space.sm },
});
