import { sortDevices } from '@shared/devices';
import { agentName, modeName } from '@shared/format';
import type { AgentKind, PermissionMode } from '@shared/types';
import { router } from 'expo-router';
import { useEffect, useState } from 'react';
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
import { useRiftClient } from '@/rift/context';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// Only has to tell retries of one request apart from other requests, so it need not be secret.
const msgId = () =>
  `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;

function Chip(props: {
  label: string;
  sub?: string;
  on: boolean;
  disabled?: boolean;
  onPress(): void;
}) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="radio"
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

export function NewTask() {
  const c = usePalette();
  const client = useRiftClient();
  const { devices } = useTaskStore();
  const list = sortDevices((devices ?? []).filter((d) => !d.local));
  const [picked, setPicked] = useState('');
  const chosen =
    list.find((d) => d.online && d.info.device_id === picked) ??
    list.find((d) => d.online);
  const device = chosen?.info.device_id ?? '';

  const [prompt, setPrompt] = useState('');
  const [agent] = useState<AgentKind>('claude-code');
  const [mode, setMode] = useState<PermissionMode>('auto');
  const [workdirs, setWorkdirs] = useState<string[] | null>(null);
  const [workdir, setWorkdir] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!client || !device) return;
    let live = true;
    setWorkdirs(null);
    client.workdirs(device).then(
      (dirs) => {
        if (!live) return;
        setWorkdirs(dirs);
        setWorkdir((w) => (dirs.includes(w) ? w : (dirs[0] ?? '')));
      },
      (e: unknown) => {
        if (!live) return;
        setWorkdirs([]);
        setError(e instanceof Error ? e.message : String(e));
      },
    );
    return () => {
      live = false;
    };
  }, [client, device]);

  const claude = chosen?.info.agents?.find((a) => a.kind === 'claude-code');
  const start = async () => {
    const p = prompt.trim();
    if (!client || !device || busy) return;
    if (!p) return setError('先写下要做的事');
    if (!workdir) return setError('先选一个工作目录');
    setBusy(true);
    setError('');
    try {
      const t = await client.createTask(device, {
        workdir,
        agent,
        permission_mode: mode,
        prompt: p,
        client_msg_id: msgId(),
      });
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
                onPress={() => setPicked(d.info.device_id)}
              />
            ))}
          </View>
        )}

        {label('Agent 额度 · Agent 在这里运行')}
        <View style={styles.chips}>
          <Chip label="同执行设备" on onPress={() => {}} />
        </View>
        <Text style={[styles.hint, { color: c.textTertiary }]}>
          Agent 使用执行设备上登录的账号。借用其他设备的额度会在之后的版本开放。
        </Text>

        {label('引擎')}
        <View style={styles.chips}>
          <Chip
            label={agentName['claude-code']}
            sub={claude && !claude.installed ? '未安装' : undefined}
            on={agent === 'claude-code'}
            onPress={() => {}}
          />
          <Chip
            label={agentName.agy}
            sub="暂不支持"
            on={false}
            disabled
            onPress={() => {}}
          />
        </View>

        {label('工作目录')}
        {chosen && workdirs === null ? (
          <Text style={[styles.hint, { color: c.textTertiary }]}>
            正在读取…
          </Text>
        ) : chosen && workdirs?.length === 0 ? (
          <Text style={[styles.hint, { color: c.textTertiary }]}>
            {chosen.info.name} 还没有允许 Agent 使用的目录。请在那台设备上运行
            riftd workdir add 目录。
          </Text>
        ) : (
          <View style={styles.chips}>
            {(workdirs ?? []).map((w) => (
              <Chip
                key={w}
                label={w}
                on={w === workdir}
                onPress={() => setWorkdir(w)}
              />
            ))}
          </View>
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
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.pill,
    paddingHorizontal: space.md,
    paddingVertical: 6,
  },
  chipText: { fontSize: 14, lineHeight: 20 },
  hint: { fontSize: 13, lineHeight: 18 },
  err: { fontSize: 14, lineHeight: 20, marginTop: space.md },
});
