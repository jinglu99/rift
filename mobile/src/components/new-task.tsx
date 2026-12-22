import { CHAT, defaultPick } from '@shared/chat';
import { agentHosts, engines, modelLabel, modelsOf } from '@shared/agentchoice';
import { sortDevices } from '@shared/devices';
import { agentName, modeName } from '@shared/format';
import { projectLabels, sortProjects } from '@shared/projects';
import {
  pickQuota,
  providerTaskFields,
  quotaChoices,
  quotaProblem,
} from '@shared/providers';
import { dirName } from '@shared/state';
import type {
  AgentKind,
  PermissionMode,
  Project,
  ProvidersView,
} from '@shared/types';
import { router } from 'expo-router';
import { type ReactNode, useEffect, useRef, useState } from 'react';
import {
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { PrimaryButton } from '@/components/primary-button';
import { ProjectIcon } from '@/components/project-icon';
import { type RiftClient } from '@/rift/client';
import { useRiftClient } from '@/rift/context';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// Only has to tell retries of one request apart from other requests, so it need not be secret.
const msgId = () =>
  `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;

// Older riftd has no projects; its allowlisted directories then show by directory name.
async function readProjects(
  client: RiftClient,
  device: string,
): Promise<Project[]> {
  try {
    return sortProjects(await client.projects(device));
  } catch {
    const dirs = await client.workdirs(device);
    return dirs.map((path) => ({
      path,
      name: dirName(path),
      default_name: true,
      init_script: '',
    }));
  }
}

function Chip(props: {
  label: string;
  sub?: string;
  icon?: ReactNode;
  on: boolean;
  disabled?: boolean;
  onPress(): void;
}) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="radio"
      accessibilityLabel={props.icon ? props.label : undefined}
      accessibilityState={{ selected: props.on, disabled: !!props.disabled }}
      disabled={props.disabled}
      onPress={props.onPress}
      style={[
        styles.chip,
        {
          backgroundColor: props.on ? c.cta : c.surface,
          borderColor: props.on ? c.cta : c.separator,
          opacity: props.disabled ? 0.5 : 1,
        },
      ]}
    >
      {props.icon}
      <Text style={[styles.chipText, { color: props.on ? c.ctaText : c.text }]}>
        {props.label}
        {props.sub ? (
          <Text style={{ color: props.on ? c.ctaText : c.textTertiary }}>
            {' '}
            {props.sub}
          </Text>
        ) : null}
      </Text>
    </Pressable>
  );
}

// device is the one to start with, when it is online.
export function NewTask(props: { device?: string }) {
  const c = usePalette();
  const client = useRiftClient();
  const { devices, reloadProjects, state } = useTaskStore();
  const list = sortDevices((devices ?? []).filter((d) => !d.local));
  const [picked, setPicked] = useState(props.device ?? '');
  const chosen =
    list.find((d) => d.online && d.info.device_id === picked) ??
    list.find((d) => d.online);
  const device = chosen?.info.device_id ?? '';
  // riftd only opens chats for the device's owner, not for users it is shared with.
  const canChat = chosen?.mine !== false;

  const [prompt, setPrompt] = useState('');
  const [agent, setAgent] = useState<AgentKind>('claude-code');
  const [hostPick, setHostPick] = useState('');
  const [model, setModel] = useState('');
  const [mode, setMode] = useState<PermissionMode>('auto');
  const [projects, setProjects] = useState<Project[] | null>(null);
  const [workdir, setWorkdir] = useState('');
  // Once the user picks, the choice is kept instead of following the default.
  const [touched, setTouched] = useState(false);
  // Read when projects arrive, without refetching them on every task update.
  const latest = useRef({ touched, canChat, tasks: state.tasks });
  latest.current = { touched, canChat, tasks: state.tasks };
  const [quotaId, setQuotaId] = useState('');
  const [providers, setProviders] = useState<ProvidersView | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!client || !device) return;
    let live = true;
    setProjects(null);
    readProjects(client, device).then(
      (list) => {
        if (!live) return;
        setProjects(list);
        const { touched, canChat, tasks } = latest.current;
        setWorkdir((w) => {
          if (
            touched &&
            (w === CHAT ? canChat : list.some((p) => p.path === w))
          )
            return w;
          const d = defaultPick(Object.values(tasks), device, list);
          return d === CHAT && !canChat ? (list[0]?.path ?? '') : d;
        });
      },
      (e: unknown) => {
        if (!live) return;
        setProjects([]);
        setError(e instanceof Error ? e.message : String(e));
      },
    );
    return () => {
      live = false;
    };
  }, [client, device]);
  const chat = workdir === CHAT;

  // A device that cannot list providers (older riftd, not logged in, shared with me) offers only its own sign-in.
  useEffect(() => {
    if (!client || !device) return;
    let live = true;
    setProviders(null);
    client.providers(device).then(
      (v) => live && setProviders(v),
      () => live && setProviders(null),
    );
    return () => {
      live = false;
    };
  }, [client, device]);

  const names = projectLabels(projects ?? []);
  // The phone never runs tasks itself, so the execution device is always addressed by ID.
  const hosts = agentHosts(device, null, devices ?? []);
  const host = hosts.find((h) => h.id === hostPick) ?? hosts[0];
  const engineList = engines(host);
  const engine = engineList.find((e) => e.kind === agent && e.enabled)
    ? agent
    : 'claude-code';
  const quotas = quotaChoices(providers);
  const quota = pickQuota(quotas, quotaId);
  const models = quota.id ? quota.models : modelsOf(host.info, engine);
  const pickedModel = models.some((m) => m.id === model)
    ? model
    : quota.id
      ? (models[0]?.id ?? '')
      : '';
  const pickDevice = (id: string) => {
    setPicked(id);
    setHostPick('');
    setModel('');
    setQuotaId('');
  };
  const start = async () => {
    const p = prompt.trim();
    if (!client || !device || busy) return;
    if (!p) return setError('先写下要做的事');
    if (!workdir) return setError('先选一个项目');
    const problem = quotaProblem(quota);
    if (problem) return setError(problem);
    setBusy(true);
    setError('');
    try {
      const t = await client.createTask(device, {
        workdir: chat ? '' : workdir,
        ...(chat ? { chat: true } : {}),
        permission_mode: mode,
        prompt: p,
        client_msg_id: msgId(),
        ...(quota.id
          ? providerTaskFields(quota, pickedModel)
          : {
              agent: engine,
              ...(host.id ? { agent_device_id: host.id } : {}),
              ...(pickedModel ? { model: pickedModel } : {}),
            }),
      });
      reloadProjects(device);
      router.replace(taskHref(device, t.id));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setBusy(false);
    }
  };

  const label = (s: string) => (
    <Text style={[styles.label, { color: c.textTertiary }]}>{s}</Text>
  );
  return (
    <SafeAreaView style={[styles.root, { backgroundColor: c.bg }]}>
      <View style={styles.nav}>
        <Pressable
          accessibilityRole="button"
          onPress={() =>
            router.canGoBack() ? router.back() : router.replace('/')
          }
        >
          <Text style={[styles.navSide, { color: c.text }]}>取消</Text>
        </Pressable>
        <Text style={[styles.navTitle, { color: c.text }]}>新建任务</Text>
        <View style={styles.navSpacer} />
      </View>
      <ScrollView
        contentContainerStyle={styles.body}
        keyboardShouldPersistTaps="handled"
      >
        <TextInput
          accessibilityLabel="要做的事"
          multiline
          value={prompt}
          onChangeText={setPrompt}
          placeholder="描述要做的事"
          placeholderTextColor={c.textTertiary}
          style={[
            styles.prompt,
            {
              color: c.text,
              backgroundColor: c.surface,
              borderColor: c.separator,
            },
          ]}
        />

        {label('执行设备 · 文件和命令在这里')}
        {list.length === 0 ? (
          <Text style={[styles.hint, { color: c.textTertiary }]}>
            {devices === null
              ? '正在读取设备…'
              : '还没有设备。在电脑上安装 Rift 并加入后，就能在它上面运行任务。'}
          </Text>
        ) : (
          <View style={styles.chips}>
            {list.map((d) => (
              <Chip
                key={d.info.device_id}
                label={d.info.name}
                sub={d.online ? undefined : '离线'}
                on={d.info.device_id === device}
                disabled={!d.online}
                onPress={() => pickDevice(d.info.device_id)}
              />
            ))}
          </View>
        )}

        {(quotas.length > 1 || quota.id !== '') && (
          <>
            {label('额度')}
            <View style={styles.chips}>
              {!quotas.includes(quota) && (
                <Chip
                  label={quota.name}
                  sub={quota.note}
                  on
                  disabled
                  onPress={() => {}}
                />
              )}
              {quotas.map((q) => (
                <Chip
                  key={q.id}
                  label={q.name}
                  sub={q.note || undefined}
                  on={q.id === quota.id}
                  disabled={!q.enabled}
                  onPress={() => {
                    setQuotaId(q.id);
                    setModel('');
                  }}
                />
              ))}
            </View>
            {quota.id !== '' && (
              <Text style={[styles.hint, { color: c.textTertiary }]}>
                Agent 使用模型供应商「{quota.name}」，在这台设备上运行。
              </Text>
            )}
          </>
        )}

        {quota.id === '' && (
          <>
            {label('Agent 设备 · Agent 在这里运行')}
            <View style={styles.chips}>
              {hosts.map((h) => (
                <Chip
                  key={h.id}
                  label={h.name}
                  on={h.id === host.id}
                  onPress={() => {
                    setHostPick(h.id);
                    setModel('');
                  }}
                />
              ))}
            </View>
            <Text style={[styles.hint, { color: c.textTertiary }]}>
              {host.id
                ? `Agent 用 ${host.name} 上登录的账号，文件和命令仍在执行设备上。`
                : 'Agent 使用执行设备上登录的账号。'}
            </Text>

            {label('引擎')}
            <View style={styles.chips}>
              {engineList.map((e) => (
                <Chip
                  key={e.kind}
                  label={agentName[e.kind]}
                  sub={e.note || undefined}
                  on={e.kind === engine}
                  disabled={!e.enabled}
                  onPress={() => {
                    setAgent(e.kind);
                    setModel('');
                  }}
                />
              ))}
            </View>
          </>
        )}

        {models.length > 0 && (
          <>
            {label('模型')}
            <View style={styles.chips}>
              {quota.id === '' && (
                <Chip
                  label="默认"
                  on={pickedModel === ''}
                  onPress={() => setModel('')}
                />
              )}
              {models.map((m) => (
                <Chip
                  key={m.id}
                  label={modelLabel(m)}
                  on={m.id === pickedModel}
                  onPress={() => setModel(m.id)}
                />
              ))}
            </View>
          </>
        )}

        {label('项目')}
        {canChat && chosen && projects !== null && (
          <View style={styles.chips}>
            <Chip
              label="对话"
              sub="不用选项目"
              on={chat}
              onPress={() => {
                setWorkdir(CHAT);
                setTouched(true);
              }}
            />
          </View>
        )}
        {chosen && projects === null ? (
          <Text style={[styles.hint, { color: c.textTertiary }]}>
            正在读取…
          </Text>
        ) : chosen && projects?.length === 0 ? (
          <Text style={[styles.hint, { color: c.textTertiary }]}>
            {chosen.info.name} 还没有项目。请在那台设备的 Rift 设置里添加项目。
          </Text>
        ) : (
          <>
            <View style={styles.chips}>
              {(projects ?? []).map((p) => (
                <Chip
                  key={p.path}
                  label={names.get(p.path) ?? p.name}
                  icon={<ProjectIcon name={p.name} size={16} />}
                  on={p.path === workdir}
                  onPress={() => {
                    setWorkdir(p.path);
                    setTouched(true);
                  }}
                />
              ))}
            </View>
            {workdir !== '' && !chat && (
              <Text
                numberOfLines={1}
                ellipsizeMode="head"
                style={[styles.hint, { color: c.textTertiary }]}
              >
                {workdir}
              </Text>
            )}
          </>
        )}

        {label('权限')}
        <View style={styles.chips}>
          {(Object.keys(modeName) as PermissionMode[]).map((m) => (
            <Chip
              key={m}
              label={modeName[m]}
              on={m === mode}
              onPress={() => setMode(m)}
            />
          ))}
        </View>

        {error !== '' && (
          <Text
            accessibilityRole="alert"
            style={[styles.err, { color: colors.status.error }]}
          >
            {error}
          </Text>
        )}
        <PrimaryButton label="开始" onPress={start} busy={busy} />
      </ScrollView>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1 },
  nav: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    height: 56,
    paddingHorizontal: space.lg,
  },
  navSide: { fontSize: 16, lineHeight: 22, minWidth: 48 },
  navTitle: { fontSize: 16, lineHeight: 22, fontWeight: '600' },
  navSpacer: { minWidth: 48 },
  body: { padding: space.lg, gap: space.sm, paddingBottom: space.xxl },
  prompt: {
    minHeight: 120,
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.container,
    padding: space.md,
    fontSize: 16,
    lineHeight: 22,
    textAlignVertical: 'top',
  },
  label: { fontSize: 12, lineHeight: 16, marginTop: space.md },
  chips: { flexDirection: 'row', flexWrap: 'wrap', gap: space.sm },
  chip: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.xs,
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.pill,
    paddingHorizontal: space.md,
    paddingVertical: 6,
  },
  chipText: { fontSize: 14, lineHeight: 20 },
  hint: { fontSize: 13, lineHeight: 18 },
  err: { fontSize: 14, lineHeight: 20, marginTop: space.md },
});
