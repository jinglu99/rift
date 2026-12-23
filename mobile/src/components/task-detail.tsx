import { askTool, planTool } from '@shared/ask';
import { chatReadOnly, chatReadOnlyNote } from '@shared/chat';
import { agentShort } from '@shared/format';
import { projectLabels } from '@shared/projects';
import { taskDir } from '@shared/sameproject';
import {
  awaitingReply,
  conversation,
  dirName,
  initPending,
  pendingRequests,
  queueOf,
  retryNotice,
  taskKey,
} from '@shared/state';
import { endedSteps, recentRows, turnTimes } from '@shared/turns';
import { visibleEvents } from '@shared/rewind';
import type { PermissionDecisionRequest } from '@shared/types';
import { router } from 'expo-router';
import { type ComponentRef, useEffect, useMemo, useRef, useState } from 'react';
import {
  KeyboardAvoidingView,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { ApprovalCard } from '@/components/approval-card';
import { AskCard, PlanCard } from '@/components/ask-card';
import { Composer } from '@/components/composer';
import { Blocks, Thinking } from '@/components/feed-row';
import { QueueList } from '@/components/queue-list';
import { RenameTask } from '@/components/rename-task';
import { agentHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useStepAction } from '@/rift/use-step-action';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const statusText = {
  running: '运行中',
  waiting: '等你审批',
  error: '出错',
  idle: '已完成',
  interrupted: '已中断',
} as const;

const back = () => (router.canGoBack() ? router.back() : router.replace('/'));

export function TaskDetail({ device, id }: { device: string; id: string }) {
  const c = usePalette();
  const {
    devices,
    state,
    syncing,
    send,
    interrupt,
    decide,
    queued,
    resumeQueue,
    projects,
    order,
    deviceName,
    deviceOnline,
    history,
    openHistory,
    retryHistory,
  } = useTaskStore();
  // Outlives the approval card, which closes as soon as the request is settled anywhere.
  const [notice, setNotice] = useState('');
  const [renaming, setRenaming] = useState(false);
  const key = taskKey(device, id);
  const task = state.tasks[key];
  const project = task?.chat
    ? '对话'
    : task
      ? (projectLabels(projects[device] ?? []).get(taskDir(task)) ??
        dirName(taskDir(task)))
      : '';
  const events = state.events[key];
  const name = deviceName(device);
  // Until the list of devices is there, nothing is known to be offline.
  const offline = devices !== null && !deviceOnline(device);
  // A device that is offline cannot answer; its task loads once it is back.
  const readable = !!task && deviceOnline(device);
  useEffect(() => {
    if (readable) openHistory(device, id);
  }, [readable, openHistory, device, id]);
  const loading = history(device, id);
  // Like the desktop, without what rewinds went back on (decision 0144).
  const visible = useMemo(() => visibleEvents(events ?? []), [events]);
  const items = useMemo(() => conversation(visible), [visible]);
  const turns = useMemo(() => turnTimes(visible), [visible]);
  const ended = useMemo(() => endedSteps(items, turns.ended), [items, turns]);
  const recent = useMemo(() => recentRows(items, turns), [items, turns]);
  const pending = useMemo(() => pendingRequests(events ?? []), [events]);
  const ask = pending[0];
  const queue = useMemo(() => queueOf(events ?? []), [events]);
  const firstPending = useMemo(() => initPending(events ?? []), [events]);
  const retry = useMemo(
    () => (task ? retryNotice(events ?? [], task.status) : ''),
    [events, task],
  );
  const step = useStepAction(device, id);
  const scroll = useRef<ComponentRef<typeof ScrollView>>(null);
  // Follow new output only while the reader is at the bottom, so scrolling up to read stays put.
  const atBottom = useRef(true);

  const active = task?.status === 'running' || task?.status === 'waiting';
  const blocked = offline ? '设备离线' : null;
  const respond = async (req: PermissionDecisionRequest) => {
    const err = await decide(device, id, ask?.request_id ?? '', req);
    setNotice(err ?? '');
    return err;
  };

  return (
    <SafeAreaView style={[styles.root, { backgroundColor: c.bg }]}>
      {/* Edge-to-edge Android does not resize the window for the keyboard, so pad on both platforms. */}
      <KeyboardAvoidingView style={styles.root} behavior="padding">
        <View style={[styles.nav, { borderBottomColor: c.separator }]}>
          <Pressable
            accessibilityRole="button"
            accessibilityLabel="返回"
            onPress={back}
            style={styles.back}
          >
            <Text style={[styles.backText, { color: c.text }]}>‹</Text>
          </Pressable>
          <View style={styles.navMain}>
            <Text
              numberOfLines={1}
              accessibilityHint={task ? '长按可以重命名' : undefined}
              onLongPress={task ? () => setRenaming(true) : undefined}
              style={[styles.t1, { color: c.text }]}
            >
              {task ? task.title || '未命名任务' : '任务'}
            </Text>
            {task && (
              <View style={styles.t2}>
                <Text
                  style={[
                    styles.chip,
                    { backgroundColor: c.fill, color: c.textSecondary },
                  ]}
                >
                  {agentShort[task.agent]}
                </Text>
                <Text
                  numberOfLines={1}
                  style={[styles.route, { color: c.textTertiary }]}
                >
                  {name} · {project}
                </Text>
              </View>
            )}
          </View>
          <View style={styles.back} />
        </View>

        {!task ? (
          <Text style={[styles.p, { color: c.textTertiary }]}>
            {state.gone[key]
              ? '这个任务已经删除。'
              : offline && !order.includes(device)
                ? '找不到这个任务，它所在的设备可能已被移除。'
                : offline
                  ? `${name} 离线了，等它重新上线后才能看到这个任务。`
                  : '正在读取任务…'}
          </Text>
        ) : (
          <>
            <View style={styles.status}>
              <Text style={[styles.statusText, { color: c.textTertiary }]}>
                {statusText[task.status]}
                {offline ? ' · 设备离线' : ''}
                {offline && items.length ? '，显示的是离线前收到的内容' : ''}
                {syncing.includes(device) ? ' · 正在同步…' : ''}
              </Text>
              {retry !== '' && (
                <Text
                  accessibilityRole="summary"
                  style={[
                    styles.statusText,
                    { color: colors.status.attention },
                  ]}
                >
                  {retry}
                </Text>
              )}
              {loading.loading && (
                <Text
                  accessibilityRole="summary"
                  style={[styles.statusText, { color: c.textTertiary }]}
                >
                  正在加载对话记录…
                </Text>
              )}
              {loading.error !== '' && (
                <View style={styles.loadFail}>
                  <Text
                    accessibilityRole="alert"
                    style={[
                      styles.statusText,
                      styles.grow,
                      { color: colors.status.attention },
                    ]}
                  >
                    没能加载对话记录：{loading.error}
                  </Text>
                  <Pressable
                    accessibilityRole="button"
                    onPress={() => retryHistory(device, id)}
                    style={styles.retryBtn}
                  >
                    <Text style={[styles.statusText, { color: c.text }]}>
                      重试
                    </Text>
                  </Pressable>
                </View>
              )}
              {[notice, step.notice].filter(Boolean).map((n) => (
                <Text
                  key={n}
                  accessibilityRole="alert"
                  style={[
                    styles.statusText,
                    { color: colors.status.attention },
                  ]}
                >
                  {n}
                </Text>
              ))}
            </View>
            <ScrollView
              ref={scroll}
              contentContainerStyle={styles.feed}
              onScroll={(e) => {
                const { contentOffset, contentSize, layoutMeasurement } =
                  e.nativeEvent;
                atBottom.current =
                  contentOffset.y + layoutMeasurement.height >=
                  contentSize.height - 48;
              }}
              scrollEventThrottle={100}
              onContentSizeChange={() => {
                if (atBottom.current)
                  scroll.current?.scrollToEnd({ animated: false });
              }}
            >
              {items.length === 0 && !loading.loading && !loading.error && (
                <Text style={[styles.p, { color: c.textTertiary }]}>
                  {offline ? '等设备上线后才能看到对话记录。' : '还没有内容。'}
                </Text>
              )}
              <Blocks
                items={items}
                ended={ended}
                recent={recent}
                workdir={task.workdir}
                onOpenAgent={(k) => router.push(agentHref(device, id, [k]))}
                onStep={step.run}
              />
              {!offline && awaitingReply(items, task.status) && <Thinking />}
              {task.status === 'error' && task.last_error !== '' && (
                <Text
                  accessibilityRole="alert"
                  style={[styles.p, { color: colors.status.error }]}
                >
                  {task.last_error}
                </Text>
              )}
            </ScrollView>
            {ask?.request_id ? (
              ask.tool === askTool ? (
                <AskCard
                  key={ask.request_id}
                  input={ask.input ?? {}}
                  more={pending.length - 1}
                  online={!blocked}
                  onRespond={respond}
                />
              ) : ask.tool === planTool ? (
                <PlanCard
                  key={ask.request_id}
                  input={ask.input ?? {}}
                  more={pending.length - 1}
                  online={!blocked}
                  onRespond={respond}
                />
              ) : (
                <ApprovalCard
                  key={ask.request_id}
                  request={ask}
                  agent={task.agent}
                  deviceName={name}
                  workdir={task.workdir}
                  project={project}
                  online={!blocked}
                  onRespond={respond}
                />
              )
            ) : chatReadOnly(task) ? (
              <Text style={[styles.readOnly, { color: c.textTertiary }]}>
                {chatReadOnlyNote}
              </Text>
            ) : (
              <>
                <QueueList
                  queue={queue}
                  disabled={!!blocked}
                  onOp={async (qid, op) => {
                    const err = await queued(device, id, qid, op);
                    setNotice(err ?? '');
                    return err;
                  }}
                  onResume={() =>
                    void resumeQueue(device, id).then((e) => setNotice(e ?? ''))
                  }
                />
                <Composer
                  active={active}
                  blocked={blocked}
                  firstPending={firstPending}
                  onSend={(text, mode) => send(device, id, text, mode)}
                  onInterrupt={() => interrupt(device, id)}
                />
              </>
            )}
          </>
        )}
      </KeyboardAvoidingView>
      {renaming && task && (
        <RenameTask
          device={device}
          id={id}
          title={task.title}
          onClose={() => setRenaming(false)}
        />
      )}
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1 },
  readOnly: {
    fontSize: 14,
    lineHeight: 20,
    textAlign: 'center',
    padding: space.lg,
  },
  nav: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    paddingHorizontal: space.md,
    height: 56,
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  back: {
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
  },
  backText: { fontSize: 30, lineHeight: 34 },
  navMain: { flex: 1, minWidth: 0, alignItems: 'center' },
  t1: { fontSize: 16, lineHeight: 22, fontWeight: '600' },
  t2: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
    marginTop: 1,
    maxWidth: '100%',
  },
  chip: {
    fontSize: 11,
    lineHeight: 16,
    fontWeight: '600',
    paddingHorizontal: 6,
    borderRadius: radius.micro,
    overflow: 'hidden',
  },
  route: { fontSize: 12, lineHeight: 16, flexShrink: 1 },
  status: { paddingHorizontal: space.lg, paddingTop: space.sm, gap: 2 },
  statusText: { fontSize: 12, lineHeight: 16 },
  loadFail: { flexDirection: 'row', alignItems: 'center', gap: space.sm },
  grow: { flex: 1 },
  retryBtn: {
    minHeight: 44,
    justifyContent: 'center',
    paddingHorizontal: space.md,
  },
  feed: { padding: space.lg, gap: space.md },
  p: { fontSize: 15, lineHeight: 21, padding: space.lg },
});
