import { agentHosts, engines, modelLabel, modelsOf } from '@shared/agentchoice';
import { CHAT, defaultPick } from '@shared/chat';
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
  KeyboardAvoidingView,
  Pressable,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { Button } from '@/components/button';
import { DockError } from '@/components/dock';
import { AttachButton, DraftStrip } from '@/components/draft-strip';
import { Icon, type IconName } from '@/components/icon';
import { IconButton } from '@/components/icon-button';
import { ProjectIcon } from '@/components/project-icon';
import { Choice, Sheet, SheetHeading } from '@/components/sheet';
import { goBack } from '@/layout/go';
import { useSplit } from '@/layout/size';
import type { RiftClient } from '@/rift/client';
import { useRiftClient } from '@/rift/context';
import { drop, useKept } from '@/rift/kept';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useAttachments } from '@/rift/use-attachments';
import { radius, shadow, space } from '@/theme/tokens';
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

const modeNote: Record<PermissionMode, string> = {
  ask: '每一步都先问你',
  auto: '读写项目里的文件直接做，运行命令先问你',
  all: '直接做，不再问你',
};

const deviceIcon = (kind?: string): IconName =>
  kind === 'server' ? 'server' : 'laptop';

// Token is one part of the sentence that can be changed.
function Token(props: {
  what: string;
  text: string;
  mark?: ReactNode;
  onPress(): void;
}) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={`${props.what}：${props.text}`}
      onPress={props.onPress}
      style={({ pressed }) => [
        styles.token,
        { backgroundColor: c.surface, opacity: pressed ? 0.6 : 1 },
      ]}
    >
      {props.mark}
      <Text numberOfLines={1} style={[styles.tokenText, { color: c.text }]}>
        {props.text}
      </Text>
      <Icon name="chevron-down" size={15} color={c.textTertiary} />
    </Pressable>
  );
}

type Form = {
  prompt: string;
  device: string;
  workdir: string;
  // Once the user picks, the choice is kept instead of following the default.
  touched: boolean;
  quota: string;
  host: string;
  agent: AgentKind;
  model: string;
  mode: PermissionMode;
};

export const blank: Form = {
  prompt: '',
  device: '',
  workdir: '',
  touched: false,
  quota: '',
  host: '',
  agent: 'claude-code',
  model: '',
  mode: 'auto',
};

const FORM = 'new.form';

// NewTask asks what to do and says where and how in one sentence. device is the one to start with, when it is online,
// and dir the folder on it.
export function NewTask(props: { device?: string; dir?: string }) {
  const c = usePalette();
  const split = useSplit();
  const inset = useSafeAreaInsets();
  const client = useRiftClient();
  const { devices, reloadProjects, state } = useTaskStore();
  const [form, change] = useKept<Form>(FORM, () => blank);
  const set = (part: Partial<Form>) => change((f) => ({ ...f, ...part }));
  // Asked for by where this was opened from, until the user picks another.
  const [given, setGiven] = useState(props.device);
  const picked = given || form.device;
  const [choosing, setChoosing] = useState<
    '' | 'device' | 'project' | 'model' | 'mode'
  >('');
  const [projects, setProjects] = useState<Project[] | null>(null);
  const [providers, setProviders] = useState<ProvidersView | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  const list = sortDevices(
    (devices ?? []).filter((d) => !d.local && d.kind !== 'phone'),
  );
  const chosen =
    list.find((d) => d.online && d.info.device_id === picked) ??
    list.find((d) => d.online);
  const device = chosen?.info.device_id ?? '';
  // riftd only opens chats for the device's owner, not for users it is shared with.
  const canChat = chosen?.mine !== false;
  const files = useAttachments({ key: FORM, device, taskId: '' });

  // Read when projects arrive, without refetching them on every task update.
  const latest = useRef({ canChat, tasks: state.tasks });
  latest.current = { canChat, tasks: state.tasks };
  const dir = useRef(props.dir);
  const changeLater = useRef(change);
  changeLater.current = change;
  useEffect(() => {
    if (!client || !device) return;
    let live = true;
    setProjects(null);
    readProjects(client, device).then(
      (list) => {
        if (!live) return;
        setProjects(list);
        const { canChat, tasks } = latest.current;
        const asked = dir.current;
        dir.current = undefined;
        if (asked === CHAT ? canChat : list.some((p) => p.path === asked))
          return changeLater.current((f) => ({
            ...f,
            workdir: asked!,
            touched: true,
          }));
        changeLater.current((f) => {
          const { workdir: w } = f;
          if (
            f.touched &&
            (w === CHAT ? canChat : list.some((p) => p.path === w))
          )
            return f;
          const d = defaultPick(Object.values(tasks), device, list);
          return {
            ...f,
            workdir: d === CHAT && !canChat ? (list[0]?.path ?? '') : d,
          };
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

  const { workdir } = form;
  const chat = workdir === CHAT;
  const names = projectLabels(projects ?? []);
  const project = projects?.find((p) => p.path === workdir);
  // The phone never runs tasks itself, so the execution device is always addressed by ID.
  const hosts = agentHosts(device, null, devices ?? []);
  const host = hosts.find((h) => h.id === form.host) ?? hosts[0];
  const engineList = engines(host);
  const engine = engineList.find((e) => e.kind === form.agent && e.enabled)
    ? form.agent
    : 'claude-code';
  const quotas = quotaChoices(providers);
  const quota = pickQuota(quotas, form.quota);
  const models = quota.id ? quota.models : modelsOf(host.info, engine);
  const model = models.some((m) => m.id === form.model)
    ? form.model
    : quota.id
      ? (models[0]?.id ?? '')
      : '';

  const start = async () => {
    const prompt = form.prompt.trim();
    if (!client || !device || busy) return;
    if (!prompt && !files.ready) return setError('先写下要做的事');
    if (files.uploading) return setError('附件还在上传，等它传完');
    if (!workdir) return setError('先选一个项目');
    const problem = quotaProblem(quota);
    if (problem) return setError(problem);
    setBusy(true);
    setError('');
    try {
      const ids = await files.ids();
      if (!ids) throw new Error('附件没有传上去，先重试或移除它');
      const t = await client.createTask(device, {
        workdir: chat ? '' : workdir,
        ...(chat ? { chat: true } : {}),
        permission_mode: form.mode,
        prompt,
        client_msg_id: msgId(),
        ...(ids.length ? { attachment_ids: ids } : {}),
        ...(quota.id
          ? providerTaskFields(quota, model)
          : {
              agent: engine,
              ...(host.id ? { agent_device_id: host.id } : {}),
              ...(model ? { model } : {}),
            }),
      });
      drop(FORM);
      files.sent(ids);
      reloadProjects(device);
      router.dismissTo(taskHref(device, t.id));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setBusy(false);
    }
  };

  const named = models.find((m) => m.id === model);
  const runs = named ? modelLabel(named) : agentName[engine];
  // Whose quota it takes, where that is not the device's own.
  const from = quota.id ? quota.name : host.id ? host.name : '';
  const say = (words: string) => (
    <Text style={[styles.say, { color: c.textTertiary }]}>{words}</Text>
  );
  const close = () => setChoosing('');
  const mark = (icon: IconName) => (
    <View style={[styles.mark, { backgroundColor: c.fill }]}>
      <Icon name={icon} size={18} color={c.text} />
    </View>
  );

  return (
    <View style={styles.root}>
      <Pressable
        accessible={false}
        onPress={goBack}
        style={[
          StyleSheet.absoluteFill,
          styles.veil,
          { backgroundColor: c.veil },
        ]}
      />
      {/* One tree for both shapes, so that unfolding the device keeps the keyboard and the cursor. */}
      <KeyboardAvoidingView
        behavior="padding"
        pointerEvents="box-none"
        style={[styles.root, split && styles.middle]}
      >
        <View
          accessibilityLabel="新建任务"
          accessibilityViewIsModal
          style={[
            styles.page,
            { backgroundColor: c.bg },
            split
              ? styles.card
              : {
                  paddingTop: inset.top,
                  paddingBottom: Math.max(inset.bottom, space.sm),
                  paddingLeft: inset.left,
                  paddingRight: inset.right,
                },
          ]}
        >
          <View style={styles.nav}>
            <IconButton icon="close" label="取消" onPress={goBack} />
          </View>
          <TextInput
            accessibilityLabel="要做的事"
            autoFocus
            multiline
            value={form.prompt}
            onChangeText={(prompt) => set({ prompt })}
            placeholder="要做什么"
            placeholderTextColor={c.textTertiary}
            style={[
              styles.prompt,
              form.prompt.length > 120 && styles.long,
              { color: c.text },
            ]}
          />
          {files.drafts.length > 0 && (
            <View style={styles.files}>
              <DraftStrip files={files} device={device} taskId="" />
            </View>
          )}
          {!chosen ? (
            <Text style={[styles.p, { color: c.textTertiary }]}>
              {devices === null
                ? '正在读取设备…'
                : list.length
                  ? '你的电脑都离线了，等其中一台上线后才能新建任务。'
                  : '还没有设备。在电脑上安装 Rift 并加入后，就能在它上面运行任务。'}
            </Text>
          ) : (
            <View style={styles.sentence}>
              {say('在')}
              <Token
                what="设备"
                text={chosen.info.name}
                mark={
                  <Icon
                    name={deviceIcon(chosen.kind)}
                    size={18}
                    color={c.text}
                  />
                }
                onPress={() => setChoosing('device')}
              />
              {say(chat ? '上' : '的')}
              <Token
                what="项目"
                text={
                  projects === null
                    ? '正在读取…'
                    : chat
                      ? '只是聊聊'
                      : project
                        ? (names.get(project.path) ?? project.name)
                        : '选项目'
                }
                mark={project && <ProjectIcon name={project.name} size={20} />}
                onPress={() => setChoosing('project')}
              />
              {say(chat ? '，' : '里，')}
              {/* A word does not stay behind when what it belongs to moves to the next line. */}
              <View style={styles.pair}>
                {say('用')}
                <Token
                  what="模型"
                  text={from ? `${from} 的 ${runs}` : runs}
                  onPress={() => setChoosing('model')}
                />
              </View>
              <View style={styles.pair}>
                {say('权限')}
                <Token
                  what="权限"
                  text={modeName[form.mode]}
                  onPress={() => setChoosing('mode')}
                />
              </View>
            </View>
          )}
          {error !== '' && (
            <Text
              accessibilityRole="alert"
              style={[styles.p, { color: c.textError }]}
            >
              {error}
            </Text>
          )}
          {files.error !== '' && (
            <View style={styles.files}>
              <DockError>{files.error}</DockError>
            </View>
          )}
          <View style={[styles.foot, { borderTopColor: c.separator }]}>
            <AttachButton files={files} disabled={!chosen} />
            <View style={styles.grow} />
            <Button
              label="开始"
              primary
              busy={busy}
              disabled={!chosen}
              onPress={() => void start()}
              style={styles.start}
            />
          </View>
        </View>
      </KeyboardAvoidingView>

      {choosing === 'device' && (
        <Sheet label="设备" title="在哪台电脑上做" onClose={close}>
          {list.map((d) => (
            <Choice
              key={d.info.device_id}
              label={d.info.name}
              sub={
                !d.online
                  ? '离线'
                  : d.mine === false
                    ? `${d.owner_name ?? '别人'}分享给你`
                    : undefined
              }
              mark={mark(deviceIcon(d.kind))}
              on={d.info.device_id === device}
              disabled={!d.online}
              onPress={() => {
                setGiven(undefined);
                set({
                  device: d.info.device_id,
                  host: '',
                  model: '',
                  quota: '',
                });
                setError('');
                close();
              }}
            />
          ))}
        </Sheet>
      )}
      {choosing === 'project' && (
        <Sheet label="项目" title="在哪个项目里做" onClose={close}>
          {projects === null ? (
            <Text style={[styles.p, { color: c.textTertiary }]}>正在读取…</Text>
          ) : (
            <>
              {canChat && (
                <Choice
                  label="只是聊聊"
                  sub="不用选项目"
                  mark={mark('message')}
                  on={chat}
                  onPress={() => {
                    set({ workdir: CHAT, touched: true });
                    close();
                  }}
                />
              )}
              {projects.map((p) => (
                <Choice
                  key={p.path}
                  label={names.get(p.path) ?? p.name}
                  sub={p.path}
                  mark={<ProjectIcon name={p.name} size={32} />}
                  on={p.path === workdir}
                  onPress={() => {
                    set({ workdir: p.path, touched: true });
                    close();
                  }}
                />
              ))}
              {projects.length === 0 && (
                <Text style={[styles.p, { color: c.textTertiary }]}>
                  {chosen?.info.name} 还没有项目。请在那台设备的 Rift
                  设置里添加项目。
                </Text>
              )}
            </>
          )}
        </Sheet>
      )}
      {choosing === 'model' && (
        <Sheet label="模型" title="用什么来做" onClose={close}>
          {(quotas.length > 1 || quota.id !== '') && (
            <>
              <SheetHeading>额度</SheetHeading>
              {!quotas.includes(quota) && (
                <Choice
                  label={quota.name}
                  sub={quota.note}
                  on
                  disabled
                  onPress={() => {}}
                />
              )}
              {quotas.map((q) => (
                <Choice
                  key={q.id}
                  label={q.name}
                  sub={q.note || undefined}
                  on={q.id === quota.id}
                  disabled={!q.enabled}
                  onPress={() => set({ quota: q.id, model: '' })}
                />
              ))}
            </>
          )}
          {quota.id === '' && (
            <>
              <SheetHeading>用哪台设备上登录的账号</SheetHeading>
              {hosts.map((h) => (
                <Choice
                  key={h.id}
                  label={h.name}
                  sub={h.id ? 'Agent 在它上面运行，文件和命令不变' : undefined}
                  on={h.id === host.id}
                  onPress={() => set({ host: h.id, model: '' })}
                />
              ))}
              <SheetHeading>Agent</SheetHeading>
              {engineList.map((e) => (
                <Choice
                  key={e.kind}
                  label={agentName[e.kind]}
                  sub={e.note || undefined}
                  on={e.kind === engine}
                  disabled={!e.enabled}
                  onPress={() => set({ agent: e.kind, model: '' })}
                />
              ))}
            </>
          )}
          {models.length > 0 && (
            <>
              <SheetHeading>模型</SheetHeading>
              {quota.id === '' && (
                <Choice
                  label="默认"
                  on={model === ''}
                  onPress={() => set({ model: '' })}
                />
              )}
              {models.map((m) => (
                <Choice
                  key={m.id}
                  label={modelLabel(m)}
                  on={m.id === model}
                  onPress={() => set({ model: m.id })}
                />
              ))}
            </>
          )}
          <Button label="好了" onPress={close} style={styles.done} />
        </Sheet>
      )}
      {choosing === 'mode' && (
        <Sheet label="权限" title="什么时候先问你" onClose={close}>
          {(Object.keys(modeName) as PermissionMode[]).map((m) => (
            <Choice
              key={m}
              label={modeName[m]}
              sub={modeNote[m]}
              on={m === form.mode}
              onPress={() => {
                set({ mode: m });
                close();
              }}
            />
          ))}
        </Sheet>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1 },
  veil: { opacity: 0.4 },
  middle: { alignItems: 'center', justifyContent: 'center', padding: space.xl },
  page: { flex: 1 },
  card: {
    width: '100%',
    maxWidth: 640,
    flexGrow: 0,
    flexShrink: 1,
    flexBasis: 560,
    borderRadius: radius.sheet,
    overflow: 'hidden',
    boxShadow: shadow.card,
  },
  nav: { flexDirection: 'row', padding: space.sm },
  prompt: {
    flex: 1,
    fontSize: 24,
    lineHeight: 35,
    fontWeight: '500',
    paddingHorizontal: 20,
    paddingVertical: space.sm,
    textAlignVertical: 'top',
  },
  long: { fontSize: 17, lineHeight: 26, fontWeight: '400' },
  p: {
    fontSize: 15,
    lineHeight: 22,
    paddingHorizontal: 20,
    paddingVertical: space.sm,
  },
  sentence: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    alignItems: 'center',
    columnGap: space.sm,
    rowGap: 10,
    paddingHorizontal: 20,
    paddingVertical: space.md,
  },
  say: { fontSize: 17, lineHeight: 24 },
  pair: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    maxWidth: '100%',
  },
  token: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
    height: 44,
    flexShrink: 1,
    paddingHorizontal: 14,
    borderRadius: 14,
    boxShadow: shadow.token,
  },
  tokenText: { fontSize: 17, lineHeight: 24, fontWeight: '600', flexShrink: 1 },
  mark: {
    width: 32,
    height: 32,
    borderRadius: 10,
    alignItems: 'center',
    justifyContent: 'center',
  },
  foot: {
    flexDirection: 'row',
    alignItems: 'center',
    borderTopWidth: StyleSheet.hairlineWidth,
    paddingHorizontal: space.lg,
    paddingVertical: space.md,
  },
  files: { paddingHorizontal: 20, paddingVertical: space.sm },
  grow: { flex: 1 },
  start: { minHeight: 52, paddingHorizontal: 30, borderRadius: radius.pill },
  done: { marginTop: space.md },
});
