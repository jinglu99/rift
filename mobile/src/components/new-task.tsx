import { agentHosts } from '@shared/agentchoice';
import {
  initialPick,
  type ModelPick,
  pickAvailability,
  pickLabel,
  type PickPlace,
  pickTaskFields,
} from '@shared/agentpick';
import { beginThere, goesAlong } from '@shared/board';
import type { Boss } from '@shared/bosses';
import { CHAT, defaultPick } from '@shared/chat';
import { loadDefaultMode } from '@shared/defaultmode';
import { sortDevices } from '@shared/devices';
import { modeName } from '@shared/format';
import { groupLabel } from '@shared/groupworktree';
import { projectLabels, sortProjects } from '@shared/projects';
import { routes } from '@shared/routes';
import { type About, sameOn } from '@shared/sameproject';
import { dirName } from '@shared/state';
import type {
  CreateTaskRequest,
  PermissionMode,
  Project,
  Todo,
} from '@shared/types';
import { router } from 'expo-router';
import { type ReactNode, useEffect, useRef, useState } from 'react';
import {
  Keyboard,
  KeyboardAvoidingView,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  useWindowDimensions,
  View,
} from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { useBosses, Whom } from '@/components/bosses';
import { Button } from '@/components/button';
import { CommandList } from '@/components/command-list';
import { DockError } from '@/components/dock';
import { drafting, PastedStrip } from '@/components/pasted';
import { AttachButton, DraftStrip } from '@/components/draft-strip';
import { Icon, type IconName } from '@/components/icon';
import { IconButton } from '@/components/icon-button';
import { EnterSends } from '@/components/input-view';
import { ModelSheet } from '@/components/model-sheet';
import { ModeSheet } from '@/components/mode-sheet';
import { ProjectIcon } from '@/components/project-icon';
import { Choice, Sheet } from '@/components/sheet';
import { WorktreeSheet } from '@/components/worktree-sheet';
import { goBack } from '@/layout/go';
import { useKeyboardTop } from '@/layout/keyboard';
import { useSplit } from '@/layout/size';
import type { RiftClient } from '@/rift/client';
import { useRiftClient } from '@/rift/context';
import { drop, useKept } from '@/rift/kept';
import { readPick, rememberPick } from '@/rift/last-pick';
import { readWhom, rememberWhom, whomOf } from '@/rift/last-whom';
import { local } from '@/rift/local';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useAttachments } from '@/rift/use-attachments';
import { useCommands } from '@/rift/use-commands';
import { usePrefs } from '@/rift/use-prefs';
import { useProviders } from '@/rift/use-providers';
import { useWorktree, WORKTREE } from '@/rift/use-worktree';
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

// Chosen is what the sentence says in as little room as there is above the keyboard; a tap puts the keyboard away, which
// brings the sentence back.
function Chosen(props: {
  // Where it is done and what it may do; none of it is ever cut.
  first: string[];
  model: string;
  worktree: boolean;
  label: string;
}) {
  const c = usePalette();
  const { first } = props;
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={props.label}
      accessibilityHint="收起键盘，展开后可以改"
      accessibilityState={{ expanded: false }}
      onPress={() => Keyboard.dismiss()}
      style={({ pressed }) => [
        styles.chosen,
        { backgroundColor: c.surface, opacity: pressed ? 0.6 : 1 },
      ]}
    >
      <View style={styles.words}>
        <View style={styles.first}>
          {first.map((x, i) => (
            <Text key={i} style={[styles.firstText, { color: c.text }]}>
              {i < first.length - 1 ? `${x} ·` : x}
            </Text>
          ))}
        </View>
        <View style={styles.second}>
          <Text
            numberOfLines={1}
            style={[styles.secondText, styles.gives, { color: c.textTertiary }]}
          >
            {props.model}
          </Text>
          {props.worktree && (
            <Text
              numberOfLines={1}
              style={[
                styles.secondText,
                styles.stays,
                { color: c.textTertiary },
              ]}
            >
              {' · 新 worktree'}
            </Text>
          )}
        </View>
      </View>
      <View style={styles.up}>
        <Icon name="chevron-down" size={18} color={c.textTertiary} />
      </View>
    </Pressable>
  );
}

export type Form = {
  prompt: string;
  pastes: string[];
  device: string;
  workdir: string;
  // Once the user picks, the choice is kept instead of following the default.
  touched: boolean;
  // null follows the last pick, or the agent's default.
  pick: ModelPick | null;
  // null follows the default of the settings.
  mode: PermissionMode | null;
  plan: boolean;
  runInit: boolean;
  // Whom it is for, as whomOf says; '' is a new agent, null follows the last one.
  whom: string | null;
  // The thing on the board the task is to do, on the device it was opened with.
  todo?: { id: string; device: string; about?: About };
};

export const blank: Form = {
  prompt: '',
  pastes: [],
  device: '',
  workdir: '',
  touched: false,
  pick: null,
  mode: null,
  plan: false,
  runInit: true,
  whom: null,
};

export const FORM = 'new.form';

const LINE = 35;
// How high the page has to be to show all there is to choose, with three lines to write in: beside a keyboard hardly any
// phone has that, a tablet held upright does. As a card it is never higher than CARD.
const CARD = 560;
const ROOM = { page: 660, card: 510 };
// The way out, the bosses and the button, with a little of the rest.
const AROUND = 255;

// NewTask asks what to do and says where and how in one sentence. device is the one to start with, when it is online,
// and dir the folder on it.
export function NewTask(props: { device?: string; dir?: string }) {
  const c = usePalette();
  const split = useSplit();
  const inset = useSafeAreaInsets();
  const { height, fontScale } = useWindowDimensions();
  const keyboard = useKeyboardTop();
  const client = useRiftClient();
  const { devices, deviceOnline, reloadProjects, state } = useTaskStore();
  const [form, change] = useKept<Form>(FORM, () => blank);
  const set = (part: Partial<Form>) => change((f) => ({ ...f, ...part }));
  const draft = drafting(
    { text: form.prompt, pastes: form.pastes },
    ({ text, pastes }) => set({ prompt: text, pastes }),
  );
  const [lastWhom] = useState(readWhom);
  const bosses = useBosses().filter(
    (b) => b.category && deviceOnline(b.device),
  );
  // Where this was opened from asks for a place, or the form already says what is to do it.
  const whom =
    form.whom ??
    (props.dir || props.device || form.pick || form.touched ? '' : lastWhom);
  // It may have moved to another device since.
  const boss =
    bosses.find((b) => whomOf(b) === whom) ??
    bosses.find(
      (b) => b.task.category_id === whom.slice(whom.indexOf(' ') + 1),
    );
  // Asked for by where this was opened from, until the user picks another.
  const [given, setGiven] = useState(props.device);
  const picked = given || form.device;
  const [choosing, setChoosing] = useState<
    '' | 'device' | 'project' | 'model' | 'mode' | 'worktree'
  >('');
  const [projects, setProjects] = useState<Project[] | null>(null);
  const [last] = useState(readPick);
  const { prefs } = usePrefs();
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
  // What goes to a boss belongs to its conversation, which is there already.
  const to = boss
    ? { device: boss.device, taskId: boss.task.id }
    : { device, taskId: '' };
  const files = useAttachments({ key: FORM, ...to });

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
          const about = f.todo?.about;
          const d = about
            ? (sameOn(about, list) ?? '')
            : defaultPick(Object.values(tasks), device, list);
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

  const { workdir } = form;
  const chat = workdir === CHAT;
  const names = projectLabels(projects ?? []);
  const project = projects?.find((p) => p.path === workdir);
  // The phone never runs tasks itself, so the execution device is always addressed by ID.
  // The phone never runs tasks itself, so the execution device is always addressed by ID.
  const providers = useProviders(device);
  const place: PickPlace = {
    execName: chosen?.info.name ?? '',
    hosts: agentHosts(device, null, devices ?? []),
    providers: providers.view,
    web: false,
  };
  // Whether the last provider still works is only known once the device has told; until then nothing takes its place.
  const unsure = providers.loading && !!(form.pick ?? last)?.provider_id;
  const auto = form.pick || unsure ? null : initialPick(last, prefs, place);
  const pick = form.pick ?? (unsure ? last : (auto?.pick ?? null));
  const keeper = devices?.find((d) => d.info.device_id === form.todo?.device);
  const goes =
    form.todo &&
    goesAlong(
      {
        id: form.todo.device,
        name: keeper?.info.name ?? '那台设备',
        info: keeper?.info,
      },
      { id: device, name: chosen?.info.name ?? '', mine: chosen?.mine },
    );
  const notice = auto?.notice ?? '';
  const mode = form.mode ?? loadDefaultMode(local);
  const hasScript = !chat && !!project?.init_script?.trim();
  const worktree = useWorktree({
    device,
    workdir,
    project,
    offered: !chat && !!workdir && canChat,
  });
  const commands = useCommands({
    device,
    agent: pick?.agent ?? 'claude-code',
    workdir: chat ? '' : workdir,
    ready: !!device && !!workdir,
    text: form.prompt,
  });

  const start = async () => {
    const prompt = draft.message;
    if (boss) return startTalk(boss, prompt);
    if (!client || !device || busy) return;
    if (draft.problem) return setError(draft.problem);
    if (!prompt && !files.ready) return setError('先写下要做的事');
    if (files.uploading) return setError('附件还在上传，等它传完');
    if (!workdir) return setError('先选一个项目');
    if (unsure) return setError('正在读取模型供应商，请稍等');
    if (!pick) return setError(notice || '先选一个模型');
    if (worktree.problem) return setError(worktree.problem);
    const can = pickAvailability(pick, place);
    if (!can.ok)
      return setError(`「${pickLabel(pick, place)}」现在用不了：${can.note}`);
    setBusy(true);
    setError('');
    try {
      const ids = await files.ids();
      if (!ids) throw new Error('附件没有传上去，先重试或移除它');
      const request: CreateTaskRequest = {
        workdir: chat ? '' : workdir,
        ...(chat ? { chat: true } : {}),
        permission_mode: mode,
        ...pickTaskFields(pick),
        prompt,
        client_msg_id: msgId(),
        ...(ids.length ? { attachment_ids: ids } : {}),
        ...(hasScript && !form.runInit ? { skip_init_script: true } : {}),
        ...(form.plan ? { plan: true } : {}),
        ...(goes?.how === 'here' ? { todo_id: form.todo?.id } : {}),
        ...(worktree.request ? { worktree: worktree.request } : {}),
      };
      const thing = form.todo;
      const t =
        thing && goes?.how === 'along'
          ? await beginThere(
              { id: thing.id, from: thing.device, to: device },
              (req) =>
                client.run<Todo>(routes.handTodo(thing.device, thing.id, req)),
              (link) => client.createTask(device, { ...request, ...link }),
            )
          : await client.createTask(device, request);
      rememberPick(pick);
      if (bosses.length) rememberWhom('');
      worktree.started();
      drop(FORM);
      drop(WORKTREE);
      files.sent(ids);
      reloadProjects(device);
      router.dismissTo(taskHref(device, t.id));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setBusy(false);
    }
  };

  // startTalk says it to a boss in its own conversation (decision 0213).
  const startTalk = async (b: Boss, text: string) => {
    if (!client || busy) return;
    if (draft.problem) return setError(draft.problem);
    if (!text && !files.ready) return setError(`先写下要${b.name}做什么`);
    if (files.uploading) return setError('附件还在上传，等它传完');
    setBusy(true);
    setError('');
    try {
      const ids = await files.ids();
      if (!ids) throw new Error('附件没有传上去，先重试或移除它');
      // It may be at something: this comes next then.
      const queue = ['running', 'waiting'].includes(b.task.status);
      await client.send(b.device, b.task.id, {
        text,
        client_msg_id: msgId(),
        ...(queue ? { mode: 'queue' as const } : {}),
        ...(ids.length ? { attachment_ids: ids } : {}),
      });
      files.sent(ids);
      rememberWhom(whomOf(b));
      drop(FORM);
      router.dismissTo(taskHref(b.device, b.task.id));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setBusy(false);
    }
  };

  const pageHeight = (screen: number) =>
    split ? Math.min(CARD, screen - 2 * space.xl) : screen;
  // Behind a sheet it stays as it is: what is written is written there.
  const tight =
    keyboard !== null &&
    !choosing &&
    pageHeight(keyboard) < (split ? ROOM.card : ROOM.page) * fontScale;
  // Three lines are kept for what is written, but for a phone on its side, where the button below has to stay in sight.
  const line = LINE * fontScale + 2 * space.sm;
  const written = Math.max(
    line,
    Math.min(
      line + 2 * LINE * fontScale,
      pageHeight(keyboard ?? height) - AROUND,
    ),
  );
  const deviceText = chosen?.info.name ?? '';
  const projectText =
    projects === null
      ? '正在读取…'
      : chat
        ? '只是聊聊'
        : project
          ? (names.get(project.path) ?? project.name)
          : '选项目';
  const modelText = pick ? pickLabel(pick, place) : '选一个模型';
  const modeText = form.plan ? `${modeName[mode]}，先出计划` : modeName[mode];
  const treeText = worktree.on
    ? `新 worktree ${worktree.form.branch}`
    : '原目录';
  const scriptText = form.runInit ? '先跑初始化脚本' : '不跑初始化脚本';
  const commanding = !boss && commands.items.length > 0;
  const whomRow = bosses.length > 0 && (
    <Whom
      bosses={bosses}
      value={boss?.key ?? ''}
      small={tight}
      onPick={(key) => {
        const b = bosses.find((x) => x.key === key);
        set({ whom: b ? whomOf(b) : '' });
        setError('');
      }}
    />
  );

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
            {tight && whomRow}
          </View>
          {!tight && whomRow}
          <EnterSends
            onSend={(boss || chosen) && !busy ? () => void start() : undefined}
            style={[styles.fill, { minHeight: written }]}
          >
            <TextInput
              accessibilityLabel={boss ? `告诉${boss.name}的事` : '要做的事'}
              autoFocus
              multiline
              value={form.prompt}
              onChangeText={draft.type}
              placeholder={boss ? `要${boss.name}做什么？` : '要做什么'}
              placeholderTextColor={c.textTertiary}
              style={[
                styles.prompt,
                form.prompt.length > 120 && styles.long,
                { color: c.text },
              ]}
            />
          </EnterSends>
          {commanding && (
            <View style={[styles.files, styles.gives]}>
              <CommandList
                items={commands.items}
                onPick={(x) => set({ prompt: commands.complete(x) })}
              />
            </View>
          )}
          <ScrollView keyboardShouldPersistTaps="handled" style={styles.rest}>
            {form.pastes.length > 0 && (
              <View style={styles.files}>
                <PastedStrip
                  pastes={form.pastes}
                  onRemove={draft.remove}
                  onOpen={draft.open}
                />
              </View>
            )}
            {files.drafts.length > 0 && (
              <View style={styles.files}>
                <DraftStrip files={files} {...to} />
              </View>
            )}
            {tight && commanding ? null : boss ? (
              <Text style={[styles.p, { color: c.textTertiary }]}>
                {tight
                  ? `发到你和${boss.name}的主对话里`
                  : `发到你和${boss.name}的主对话里，它接着上次的说，说定了就派活。`}
              </Text>
            ) : !chosen ? (
              <Text style={[styles.p, { color: c.textTertiary }]}>
                {devices === null
                  ? '正在读取设备…'
                  : list.length
                    ? '你的电脑都离线了，等其中一台上线后才能新建任务。'
                    : '还没有设备。在电脑上安装 Rift 并加入后，就能在它上面运行任务。'}
              </Text>
            ) : tight ? (
              <Chosen
                first={[deviceText, projectText, modeText]}
                model={modelText}
                worktree={worktree.on}
                label={[
                  '选项',
                  `设备 ${deviceText}`,
                  chat ? projectText : `项目 ${projectText}`,
                  `模型 ${modelText}`,
                  `权限 ${modeText}`,
                  ...(worktree.offered ? [treeText] : []),
                  ...(hasScript ? [scriptText] : []),
                ].join('，')}
              />
            ) : (
              <View style={styles.sentence}>
                {say('在')}
                <Token
                  what="设备"
                  text={deviceText}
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
                  text={projectText}
                  mark={
                    project && <ProjectIcon name={project.name} size={20} />
                  }
                  onPress={() => setChoosing('project')}
                />
                {/* A word does not stay behind when what it belongs to moves to the next line. */}
                <View style={styles.pair}>
                  {say('用')}
                  <Token
                    what="模型"
                    text={modelText}
                    onPress={() => setChoosing('model')}
                  />
                </View>
                <View style={styles.pair}>
                  {say('权限')}
                  <Token
                    what="权限"
                    text={modeText}
                    onPress={() => setChoosing('mode')}
                  />
                </View>
                {worktree.offered && (
                  <View style={styles.pair}>
                    {say('改动放在')}
                    <Token
                      what="worktree"
                      text={treeText}
                      onPress={() => setChoosing('worktree')}
                    />
                  </View>
                )}
                {hasScript && (
                  <Token
                    what="初始化脚本"
                    text={scriptText}
                    onPress={() => set({ runInit: !form.runInit })}
                  />
                )}
              </View>
            )}
            {!boss && error === '' && notice !== '' && (
              <Text style={[styles.p, { color: c.textAttention }]}>
                {notice}
              </Text>
            )}
            {!boss && error === '' && !!goes?.note && (
              <Text style={[styles.p, { color: c.textSecondary }]}>
                {goes.note}
              </Text>
            )}
          </ScrollView>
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
            <AttachButton files={files} disabled={!boss && !chosen} />
            <View style={styles.grow} />
            <Button
              label={boss ? '发给它' : '开始'}
              primary
              busy={busy}
              disabled={!boss && !chosen}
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
                // Another device's login is told by its place beside this one, so it is chosen again there.
                set({
                  device: d.info.device_id,
                  pick: form.pick && { ...form.pick, host: '' },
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
                  sub={[groupLabel(p), p.path].filter(Boolean).join('，')}
                  mark={<ProjectIcon name={p.name} size={32} />}
                  on={p.path === workdir}
                  onPress={() => {
                    set({ workdir: p.path, touched: true, runInit: true });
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
        <ModelSheet
          place={place}
          prefs={prefs}
          current={pick}
          onPick={(to) => set({ pick: to })}
          onEffort={(effort) => pick && set({ pick: { ...pick, effort } })}
          onClose={close}
        />
      )}
      {choosing === 'mode' && (
        <ModeSheet
          mode={mode}
          plan={form.plan}
          onMode={(m) => set({ mode: m })}
          onPlan={(plan) => set({ plan })}
          onClose={close}
        />
      )}
      {choosing === 'worktree' && (
        <WorktreeSheet
          device={device}
          workdir={workdir}
          worktree={worktree}
          onClose={close}
        />
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  fill: { flex: 1 },
  root: { flex: 1 },
  veil: { opacity: 0.4 },
  middle: { alignItems: 'center', justifyContent: 'center', padding: space.xl },
  page: { flex: 1 },
  card: {
    width: '100%',
    maxWidth: 640,
    flexGrow: 0,
    flexShrink: 1,
    flexBasis: CARD,
    borderRadius: radius.sheet,
    overflow: 'hidden',
    boxShadow: shadow.card,
  },
  nav: { flexDirection: 'row', gap: space.xs, padding: space.sm },
  prompt: {
    flex: 1,
    fontSize: 24,
    lineHeight: LINE,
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
  // What is written keeps its three lines; the rest is moved to what there is left.
  rest: { flexGrow: 0, flexShrink: 1 },
  gives: { flexShrink: 1 },
  stays: { flexShrink: 0 },
  chosen: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 58,
    marginHorizontal: 20,
    marginTop: space.xs,
    marginBottom: space.md,
    paddingHorizontal: 14,
    paddingVertical: 7,
    borderRadius: 14,
    boxShadow: shadow.token,
  },
  words: { flex: 1, minWidth: 0 },
  first: { flexDirection: 'row', flexWrap: 'wrap', columnGap: 5 },
  firstText: {
    maxWidth: '100%',
    fontSize: 16,
    lineHeight: 23,
    fontWeight: '600',
  },
  second: { flexDirection: 'row' },
  secondText: { fontSize: 14, lineHeight: 20 },
  up: { transform: [{ rotate: '180deg' }] },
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
});
