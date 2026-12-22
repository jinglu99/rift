import { archiveBlocker } from '@shared/archive';
import { chatGroup } from '@shared/chat';
import { sortDevices } from '@shared/devices';
import { projectNamer } from '@shared/projects';
import { type DeviceTask, groupTasks } from '@shared/state';
import { type ReactNode, useEffect, useState } from 'react';
import { Pressable, ScrollView, StyleSheet, Text, View } from 'react-native';

import { router } from 'expo-router';

import { ProjectIcon } from '@/components/project-icon';
import { ArchiveChat, RenameTask, TaskMenu } from '@/components/rename-task';
import { TaskRow } from '@/components/task-row';
import { useCollapsed } from '@/rift/collapsed';
import { taskHref } from '@/rift/routes';
import { useAccount } from '@/rift/session';
import { useTaskStore } from '@/rift/tasks';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// Tasks of every online device, grouped by device and working directory like the desktop sidebar.
export function TaskList() {
  const c = usePalette();
  const me = useAccount()?.account?.user_id ?? '';
  const {
    devices,
    devicesError: error,
    state,
    syncing,
    decide,
    projects,
  } = useTaskStore();
  const [now, setNow] = useState(() => new Date());
  const { folded, toggle } = useCollapsed();
  const [menu, setMenu] = useState<DeviceTask | null>(null);
  const [renaming, setRenaming] = useState<DeviceTask | null>(null);
  const [archiving, setArchiving] = useState<DeviceTask | null>(null);
  useEffect(() => {
    const t = setInterval(() => setNow(new Date()), 60_000);
    return () => clearInterval(t);
  }, []);

  const byId = new Map((devices ?? []).map((d) => [d.info.device_id, d]));
  const tasks = Object.values(state.tasks);
  const groups = groupTasks(
    tasks,
    sortDevices(devices ?? []).map((d) => d.info.device_id),
    (id) => byId.get(id)?.info.name ?? id,
    projectNamer(projects),
  );
  const chats = chatGroup(tasks, (id) => byId.get(id)?.info.name ?? id);
  const online = (devices ?? []).filter((d) => d.online).length;
  const row = (t: DeviceTask) => {
    const dev = byId.get(t.device);
    return (
      <TaskRow
        key={t.key}
        task={t}
        events={state.events[t.key] ?? []}
        deviceName={dev?.info.name ?? t.device}
        deviceOnline={dev?.online ?? false}
        now={now}
        onDecide={(rid, decision) => decide(t.device, t.id, rid, { decision })}
        onOpen={() => router.push(taskHref(t.device, t.id))}
        onLongPress={() => setMenu(t)}
      />
    );
  };
  const waiting = tasks.filter((t) => t.status === 'waiting').length;

  return (
    <>
      <Text style={[styles.sub, { color: c.textTertiary }]}>
        {devices === null
          ? '正在读取设备…'
          : `${online} 台设备在线${waiting ? ` · ${waiting} 个任务在等你` : ''}${syncing.length ? ' · 正在同步…' : ''}`}
      </Text>
      {error && (
        <Text
          accessibilityRole="alert"
          style={[styles.p, { color: colors.status.error }]}
        >
          {error}
        </Text>
      )}
      <ScrollView contentContainerStyle={styles.scroll}>
        {devices !== null && tasks.length === 0 && (
          <Text style={[styles.p, { color: c.textTertiary }]}>
            {online
              ? '还没有任务。在电脑上新建一个任务后，它会出现在这里。'
              : '没有在线的设备。电脑开机并运行 Rift 后，这里会列出它上面的任务。'}
          </Text>
        )}
        {chats && (
          <View style={styles.group}>
            <GroupHead
              label={chats.name}
              open={!folded.has(chats.key)}
              waiting={chats.waiting}
              onToggle={() => toggle(chats.key)}
            >
              <Text style={[styles.device, { color: c.text }]}>
                {chats.name}
              </Text>
            </GroupHead>
            {!folded.has(chats.key) && chats.tasks.map(row)}
          </View>
        )}
        {groups.map((g) => (
          <View key={g.key} style={styles.group}>
            <GroupHead
              label={g.name}
              open={!folded.has(g.key)}
              waiting={g.waiting}
              onToggle={() => toggle(g.key)}
            >
              <Text style={[styles.device, { color: c.text }]}>{g.name}</Text>
            </GroupHead>
            {!folded.has(g.key) &&
              g.dirs.map((d) => (
                <View key={d.key} style={styles.dir}>
                  <GroupHead
                    label={`${d.name}，${d.workdir}`}
                    open={!folded.has(d.key)}
                    waiting={d.waiting}
                    onToggle={() => toggle(d.key)}
                  >
                    <View style={styles.project}>
                      <ProjectIcon name={d.name} size={16} />
                      <Text
                        numberOfLines={1}
                        style={[styles.section, { color: c.textSecondary }]}
                      >
                        {d.name}
                      </Text>
                    </View>
                  </GroupHead>
                  {!folded.has(d.key) && d.tasks.map(row)}
                </View>
              ))}
          </View>
        ))}
      </ScrollView>
      {menu && (
        <TaskMenu
          title={menu.title || '未命名任务'}
          onRename={() => {
            setRenaming(menu);
            setMenu(null);
          }}
          {...(menu.chat && !menu.archived
            ? {
                onArchive: () => {
                  setArchiving(menu);
                  setMenu(null);
                },
                archiveBlocked: archiveBlocker(
                  menu,
                  me,
                  byId.get(menu.device)?.online ?? false,
                ),
              }
            : {})}
          onClose={() => setMenu(null)}
        />
      )}
      {archiving && (
        <ArchiveChat
          device={archiving.device}
          id={archiving.id}
          title={archiving.title || '未命名任务'}
          folder={archiving.workdir}
          onClose={() => setArchiving(null)}
        />
      )}
      {renaming && (
        <RenameTask
          device={renaming.device}
          id={renaming.id}
          title={renaming.title}
          onClose={() => setRenaming(null)}
        />
      )}
    </>
  );
}

// A folded group still says how many of its tasks wait for you, so approvals are not missed.
function GroupHead(props: {
  label: string;
  open: boolean;
  waiting: number;
  onToggle(): void;
  children: ReactNode;
}) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={props.label}
      accessibilityState={{ expanded: props.open }}
      onPress={props.onToggle}
      style={styles.head}
    >
      <Text style={[styles.chev, { color: c.textTertiary }]}>
        {props.open ? '▾' : '▸'}
      </Text>
      <View style={styles.headText}>{props.children}</View>
      {!props.open && props.waiting > 0 && (
        <Text
          style={[
            styles.badge,
            { color: c.ctaText, backgroundColor: colors.status.awaiting },
          ]}
        >
          等你处理 {props.waiting}
        </Text>
      )}
    </Pressable>
  );
}

const styles = StyleSheet.create({
  sub: { fontSize: 13, lineHeight: 18, marginTop: space.xs },
  p: { fontSize: 15, lineHeight: 21, marginTop: space.md },
  scroll: { paddingVertical: space.lg, gap: space.xl },
  group: { gap: space.sm },
  dir: { gap: space.sm },
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: 32,
  },
  headText: { flex: 1, minWidth: 0 },
  project: { flexDirection: 'row', alignItems: 'center', gap: space.sm },
  chev: { fontSize: 13, lineHeight: 18, width: 12 },
  device: { fontSize: 15, lineHeight: 20, fontWeight: '600' },
  section: { fontSize: 13, lineHeight: 18, fontWeight: '600' },
  badge: {
    fontSize: 12,
    lineHeight: 18,
    fontWeight: '600',
    paddingHorizontal: space.sm,
    borderRadius: radius.pill,
    overflow: 'hidden',
  },
});
