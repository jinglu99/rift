import { agentLabel, agentStatus, deviceHead, meters } from '@shared/devices';
import { projectLabels } from '@shared/projects';
import { taskDir } from '@shared/sameproject';
import { activeAt, dirName, pendingRequests } from '@shared/state';
import { router } from 'expo-router';
import { ScrollView, StyleSheet, Text, View } from 'react-native';

import { useTaskMenu } from '@/components/task-menu';
import { TaskRow } from '@/components/task-row';
import { askText } from '@/components/waiting-card';
import { goBack } from '@/layout/go';
import { Page, PageHead } from '@/layout/page';
import { usePanes } from '@/layout/panes';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useNow } from '@/rift/use-now';
import { colors, shadow, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// DeviceDetail is how one device is doing: its load, its agents and what they are at.
export function DeviceDetail({ id }: { id: string }) {
  const c = usePalette();
  const { split } = usePanes();
  const { devices, state, projects, me, deviceName } = useTaskStore();
  const menu = useTaskMenu();
  const now = useNow();
  const d = devices?.find((x) => x.info.device_id === id);
  const labels = projectLabels(projects[id] ?? []);
  const at = Object.values(state.tasks)
    .filter(
      (t) =>
        t.device === id &&
        !t.archived &&
        (t.status === 'running' || t.status === 'waiting'),
    )
    .sort((a, b) => Date.parse(activeAt(b)) - Date.parse(activeAt(a)));
  const head = (words: string) => (
    <Text
      accessibilityRole="header"
      style={[styles.section, { color: c.textSecondary }]}
    >
      {words}
    </Text>
  );
  const agents = d?.info.agents ?? [];
  return (
    <Page>
      <PageHead
        title={d?.info.name || deviceName(id) || '设备'}
        back={split ? false : { go: goBack }}
      />
      <ScrollView contentContainerStyle={styles.body}>
        <Text style={[styles.about, { color: c.textTertiary }]}>
          {d
            ? deviceHead(d, now).split(' · ').join('，')
            : devices === null
              ? '正在读取设备…'
              : '找不到这台设备，它可能已被移除。'}
        </Text>
        {d?.online && (
          <>
            <View
              style={[
                styles.card,
                { backgroundColor: c.surface, boxShadow: shadow.card },
              ]}
            >
              {meters(d).map((m) => (
                <View
                  key={m.label}
                  accessible
                  accessibilityLabel={`${m.label} ${m.value}`}
                  style={styles.meter}
                >
                  <View style={styles.line}>
                    <Text style={[styles.meta, { color: c.textTertiary }]}>
                      {m.label}
                    </Text>
                    <Text
                      style={[styles.meta, styles.value, { color: c.text }]}
                    >
                      {m.value}
                    </Text>
                  </View>
                  <View style={[styles.bar, { backgroundColor: c.fill }]}>
                    <View
                      style={[
                        styles.bar,
                        {
                          width: `${m.percent}%`,
                          backgroundColor: m.hot
                            ? colors.status.attention
                            : c.text,
                        },
                      ]}
                    />
                  </View>
                </View>
              ))}
            </View>
            {agents.length > 0 && head('Agent')}
            {agents.map((a) => {
              const st = agentStatus(a);
              return (
                <View
                  key={a.kind}
                  style={[styles.agent, { borderTopColor: c.separator }]}
                >
                  <Text style={[styles.name, { color: c.text }]}>
                    {agentLabel(a)}
                  </Text>
                  <View style={styles.right}>
                    <Text
                      style={[
                        styles.state,
                        { color: st.warn ? c.textAttention : c.textSecondary },
                      ]}
                    >
                      {st.text}
                    </Text>
                    {!!a.version && (
                      <Text style={[styles.meta, { color: c.textTertiary }]}>
                        {a.version}
                      </Text>
                    )}
                  </View>
                </View>
              );
            })}
            {at.length > 0 && head('正在跑')}
            {at.map((t) => (
              <TaskRow
                key={t.key}
                row={{
                  task: t,
                  project: t.chat
                    ? '对话'
                    : (labels.get(taskDir(t)) ?? dirName(taskDir(t))),
                  offline: false,
                  time: activeAt(t),
                }}
                me={me}
                ask={
                  t.status === 'waiting'
                    ? askText(pendingRequests(state.events[t.key] ?? [])[0])
                    : undefined
                }
                problem=""
                selected={false}
                unseen={false}
                deviceName={deviceName}
                now={now}
                onOpen={(x) => router.push(taskHref(x.device, x.id))}
                onLongPress={menu}
              />
            ))}
          </>
        )}
      </ScrollView>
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
  about: { fontSize: 14, lineHeight: 20 },
  card: {
    flexDirection: 'row',
    gap: 18,
    padding: space.lg,
    marginTop: space.lg,
    borderRadius: 20,
  },
  meter: { flex: 1, gap: 7 },
  line: { flexDirection: 'row', justifyContent: 'space-between' },
  value: { fontWeight: '600' },
  bar: { height: 5, borderRadius: 3, overflow: 'hidden' },
  section: {
    fontSize: 14,
    lineHeight: 20,
    fontWeight: '600',
    paddingTop: space.xl,
    paddingBottom: space.sm,
  },
  agent: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 54,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  name: { flex: 1, fontSize: 16, lineHeight: 22 },
  right: { alignItems: 'flex-end' },
  state: { fontSize: 15, lineHeight: 21 },
  meta: { fontSize: 13, lineHeight: 18 },
});
