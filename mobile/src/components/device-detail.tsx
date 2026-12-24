import {
  deviceHead,
  deviceNameError,
  meters,
  pathDetail,
  pathName,
  rttText,
} from '@shared/devices';
import { projectLabels } from '@shared/projects';
import { routes } from '@shared/routes';
import { taskDir } from '@shared/sameproject';
import { activeAt, askText, dirName, pendingRequests } from '@shared/state';
import { stillUpdating, type Updating } from '@shared/update';
import { router } from 'expo-router';
import { useState } from 'react';
import { ScrollView, StyleSheet, Text, View } from 'react-native';

import { IconButton } from '@/components/icon-button';
import { Entry, Group, Note } from '@/components/setting-page';
import { AgentSetup } from '@/components/settings/agent-setup';
import { settingsHref } from '@/components/settings/at';
import { PagesForMe } from '@/components/settings/opened-pages';
import {
  DeviceAccount,
  DeviceSettingsPart,
} from '@/components/settings/device-settings';
import { useTaskMenu } from '@/components/task-menu';
import { TaskRow } from '@/components/task-row';
import { TextPrompt } from '@/components/text-prompt';
import { copy } from '@/components/toast';
import { goBack } from '@/layout/go';
import { Page, PageHead } from '@/layout/page';
import { usePanes } from '@/layout/panes';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useAsk } from '@/rift/use-ask';
import { useNow } from '@/rift/use-now';
import { colors, shadow, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// DeviceDetail is how one device is doing: its load, its agents and what they are at.
export function DeviceDetail(props: {
  id: string;
  // An agent the user came to install or sign in.
  setup?: string;
  need?: 'install' | 'login';
}) {
  const { id } = props;
  const c = usePalette();
  const { split } = usePanes();
  const { devices, state, projects, me, deviceName } = useTaskStore();
  const menu = useTaskMenu();
  const ask = useAsk();
  const [renaming, setRenaming] = useState(false);
  // Of the device it was started on: beside the list this page goes from one to the next.
  const [update, setUpdate] = useState<{ id: string; u: Updating | null }>();
  const updating = update?.id === id ? update.u : null;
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
  const mine = d?.mine !== false;
  return (
    <Page>
      <PageHead
        title={d?.info.name || deviceName(id) || '设备'}
        back={split ? false : { go: goBack }}
        right={
          d &&
          mine && (
            <IconButton
              icon="pen"
              label="改名"
              onPress={() => setRenaming(true)}
            />
          )
        }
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
            <Group title="状态">
              <Entry
                label="连接方式"
                value={[pathName(d.path), rttText(d.rtt_ms)]
                  .filter(Boolean)
                  .join('，')}
                note={[pathDetail(d.path), d.path === 'direct' && d.direct_addr]
                  .filter(Boolean)
                  .join('，')}
              />
              {(d.info.addresses ?? []).map((a) => (
                <Entry
                  key={`${a.kind} ${a.interface ?? ''} ${a.ip}`}
                  label={a.kind === 'tailnet' ? 'tailnet 地址' : 'IP 地址'}
                  value={a.ip}
                  note={a.kind === 'tailnet' ? undefined : a.interface}
                  end={null}
                  onPress={() => void copy(a.ip)}
                />
              ))}
            </Group>
            <Group title="Agent">
              {!agents.length && <Note>没有检查到 Agent</Note>}
              {agents.map((a) => (
                <AgentSetup
                  key={a.kind}
                  device={id}
                  a={a}
                  mine={mine}
                  start={props.setup === a.kind ? props.need : undefined}
                />
              ))}
              {mine && agents.length > 0 && (
                <Entry
                  label="模型、启动环境、技能和 MCP"
                  onPress={() =>
                    router.push(
                      settingsHref({
                        cat: 'agents',
                        agent: agents[0].kind,
                        host: id,
                      }),
                    )
                  }
                />
              )}
            </Group>
            {mine && (
              <DeviceSettingsPart
                key={id}
                d={d}
                updating={updating}
                onUpdating={(u) => setUpdate({ id, u })}
              />
            )}
            {!mine && d.online && (
              <PagesForMe key={`pages ${id}`} device={id} />
            )}
          </>
        )}
        {d && mine && !d.online && (
          <Note>
            {updating && stillUpdating(updating, undefined, now.getTime())
              ? `正在更新到 ${updating.to}，马上回来。`
              : '这台设备不在线，上线后才能修改它的项目、模型供应商和其他设置。'}
          </Note>
        )}
        {d && !mine && (
          <Note>
            项目、模型供应商、后台服务等设置只有设备主人能看到和修改。
          </Note>
        )}
        {d && mine && <DeviceAccount key={`account ${id}`} d={d} />}
      </ScrollView>
      {renaming && d && (
        <TextPrompt
          title="给设备改名"
          label="设备名"
          initial={d.info.name}
          onSave={async (text) => {
            const bad = deviceNameError(text);
            if (bad) return bad;
            const r = await ask(
              routes.server('PATCH', `devices/${id}`, { name: text.trim() })!,
            );
            return r.ok ? null : r.error;
          }}
          onClose={() => setRenaming(false)}
        />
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
