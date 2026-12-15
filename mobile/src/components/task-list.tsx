import { groupTasks } from '@shared/state';
import type { Decision } from '@shared/types';
import { useEffect, useState } from 'react';
import { ScrollView, StyleSheet, Text, View } from 'react-native';

import { TaskRow } from '@/components/task-row';
import { useRiftClient } from '@/rift/context';
import { useDevices } from '@/rift/use-devices';
import { useTasks } from '@/rift/use-tasks';
import { colors, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// Tasks of every online device, grouped the same way as the desktop sidebar.
export function TaskList() {
  const c = usePalette();
  const client = useRiftClient();
  const { devices, error } = useDevices(client);
  const state = useTasks(client, devices);
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const t = setInterval(() => setNow(new Date()), 60_000);
    return () => clearInterval(t);
  }, []);

  const byId = new Map((devices ?? []).map((d) => [d.info.device_id, d]));
  const tasks = Object.values(state.tasks);
  const groups = groupTasks(tasks, now);
  const online = (devices ?? []).filter((d) => d.online).length;
  const waiting = tasks.filter((t) => t.status === 'waiting').length;

  const decide = async (
    device: string,
    taskId: string,
    requestId: string,
    decision: Decision,
  ): Promise<string | null> => {
    if (!client) return '还没有连上 Rift';
    try {
      await client.respond(device, taskId, requestId, { decision });
      return null;
    } catch (e) {
      return e instanceof Error ? e.message : String(e);
    }
  };

  return (
    <>
      <Text style={[styles.sub, { color: c.textTertiary }]}>
        {devices === null
          ? '正在读取设备…'
          : `${online} 台设备在线${waiting ? ` · ${waiting} 个任务在等你` : ''}`}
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
        {groups.map((g) => (
          <View key={g.title} style={styles.group}>
            <Text style={[styles.section, { color: c.textSecondary }]}>
              {g.title} {g.tasks.length}
            </Text>
            {g.tasks.map((t) => {
              const d = byId.get(t.device);
              return (
                <TaskRow
                  key={t.key}
                  task={t}
                  events={state.events[t.key] ?? []}
                  deviceName={d?.info.name ?? t.device}
                  deviceOnline={d?.online ?? false}
                  now={now}
                  onDecide={(rid, dec) => decide(t.device, t.id, rid, dec)}
                />
              );
            })}
          </View>
        ))}
      </ScrollView>
    </>
  );
}

const styles = StyleSheet.create({
  sub: { fontSize: 13, lineHeight: 18, marginTop: space.xs },
  p: { fontSize: 15, lineHeight: 21, marginTop: space.md },
  scroll: { paddingVertical: space.lg, gap: space.xl },
  group: { gap: space.sm },
  section: { fontSize: 13, lineHeight: 18, fontWeight: '600' },
});
