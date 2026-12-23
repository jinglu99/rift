import { askTool, enterPlanTool, planOf, planTool } from '@shared/ask';
import { chatReadOnly, chatReadOnlyNote } from '@shared/chat';
import { agentName } from '@shared/format';
import { projectLabels } from '@shared/projects';
import { routes } from '@shared/routes';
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
import { visibleEvents } from '@shared/rewind';
import {
  endedSteps,
  recentCountPhone,
  recentRows,
  turnTimes,
} from '@shared/turns';
import type { PermissionDecisionRequest } from '@shared/types';
import { useEffect, useMemo, useState } from 'react';
import {
  KeyboardAvoidingView,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';

import { ApprovalCard } from '@/components/approval-card';
import { AskCard, EnterPlanCard, PlanCard } from '@/components/ask-card';
import { Button } from '@/components/button';
import { Composer } from '@/components/composer';
import { LINE } from '@/components/dock';
import { Blocks, Thinking } from '@/components/feed-row';
import { IconButton } from '@/components/icon-button';
import { QueueList } from '@/components/queue-list';
import { RenameTask } from '@/components/rename-task';
import { useTaskMenu } from '@/components/task-menu';
import { TextButton } from '@/components/text-button';
import { useFollow } from '@/components/use-follow';
import { useSeeing } from '@/components/use-seeing';
import { Page, PageHead } from '@/layout/page';
import { Markdown } from '@/markdown/markdown';
import { useTaskStore } from '@/rift/tasks';
import { useStepAction } from '@/rift/use-step-action';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export function TaskDetail(props: {
  device: string;
  id: string;
  // There is a panel to its right.
  beside: boolean;
  // The sub-agent shown in it, by its card's key.
  agent?: string;
  onOpenAgent(key: string): void;
  onOpenThought(key: string): void;
}) {
  const { device, id } = props;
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
    act,
    projects,
    order,
    deviceName,
    deviceOnline,
    history,
    openHistory,
    retryHistory,
  } = useTaskStore();
  const menu = useTaskMenu();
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
  const recent = useMemo(
    () => recentRows(items, turns, recentCountPhone),
    [items, turns],
  );
  const pending = useMemo(() => pendingRequests(events ?? []), [events]);
  const asking = useMemo(
    () => new Set(pending.map((p) => p.tool_use_id ?? '')),
    [pending],
  );
  const ask = pending[0];
  const queue = useMemo(() => queueOf(events ?? []), [events]);
  const firstPending = useMemo(() => initPending(events ?? []), [events]);
  const retry = useMemo(
    () => (task ? retryNotice(events ?? [], task.status) : ''),
    [events, task],
  );
  const step = useStepAction(device, id);
  const follow = useFollow();

  useSeeing(task);

  const active = task?.status === 'running' || task?.status === 'waiting';
  const blocked = offline ? '设备离线' : null;
  const respond = async (req: PermissionDecisionRequest) => {
    const err = await decide(device, id, ask?.request_id ?? '', req);
    setNotice(err ?? '');
    return err;
  };
  const card = {
    id: `${key}/${ask?.request_id}`,
    more: pending.length - 1,
    online: !blocked,
    onRespond: respond,
  };
  const quiet = { color: c.textTertiary };
  const loud = { color: c.textAttention };

  return (
    <Page beside={props.beside}>
      {/* Edge-to-edge Android does not resize the window for the keyboard, so pad on both platforms. */}
      <KeyboardAvoidingView style={styles.root} behavior="padding">
        <PageHead
          small
          title={task ? task.title || '未命名任务' : '任务'}
          sub={
            !task
              ? undefined
              : syncing.includes(device)
                ? '正在同步…'
                : [
                    project,
                    `在 ${name} 上`,
                    task.model || agentName[task.agent],
                  ].join('，')
          }
          onLongPress={task ? () => setRenaming(true) : undefined}
          right={
            task && (
              <IconButton
                icon="more"
                label="更多操作"
                onPress={() => menu(task)}
              />
            )
          }
        />

        {!task ? (
          <Text style={[styles.p, styles.alone, quiet]}>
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
            <View style={styles.notes}>
              {offline && items.length > 0 && (
                <Text style={[styles.note, quiet]}>
                  设备离线，显示的是离线前收到的内容
                </Text>
              )}
              {retry !== '' && (
                <Text accessibilityRole="summary" style={[styles.note, loud]}>
                  {retry}
                </Text>
              )}
              {loading.loading && (
                <Text accessibilityRole="summary" style={[styles.note, quiet]}>
                  正在加载对话记录…
                </Text>
              )}
              {loading.error !== '' && (
                <View style={styles.failed}>
                  <Text
                    accessibilityRole="alert"
                    style={[styles.note, styles.grow, loud]}
                  >
                    没能加载对话记录：{loading.error}
                  </Text>
                  <TextButton
                    label="重试"
                    onPress={() => retryHistory(device, id)}
                  />
                </View>
              )}
              {[notice, step.notice].filter(Boolean).map((n) => (
                <Text
                  key={n}
                  accessibilityRole="alert"
                  style={[styles.note, loud]}
                >
                  {n}
                </Text>
              ))}
            </View>
            <ScrollView
              {...follow}
              testID="feed"
              style={styles.root}
              contentContainerStyle={styles.feed}
            >
              {items.length === 0 && !loading.loading && !loading.error && (
                <Text style={[styles.p, quiet]}>
                  {offline ? '等设备上线后才能看到对话记录。' : '还没有内容。'}
                </Text>
              )}
              <Blocks
                items={items}
                ended={ended}
                recent={recent}
                asking={asking}
                agent={props.agent}
                workdir={task.workdir}
                onOpenAgent={props.onOpenAgent}
                onOpenThought={props.onOpenThought}
                onStep={step.run}
              />
              {ask?.tool === planTool && (
                <View accessibilityLabel="计划">
                  <Markdown
                    text={planOf(ask.input ?? {}) || '（计划是空的）'}
                  />
                </View>
              )}
              {!offline && awaitingReply(items, task.status) && <Thinking />}
              {firstPending && !active && (
                <View style={styles.rerun}>
                  <Text style={[styles.p, quiet]}>
                    第一条消息还没交给
                    Agent，改好项目的初始化脚本后可以重新运行。
                  </Text>
                  <Button
                    label="重新运行初始化脚本"
                    disabled={!!blocked}
                    onPress={() =>
                      void act(routes.retryInitScript(device, id)).then((e) =>
                        setNotice(e ?? ''),
                      )
                    }
                  />
                </View>
              )}
              {task.status === 'error' && task.last_error !== '' && (
                <Text
                  accessibilityRole="alert"
                  style={[styles.p, { color: c.textError }]}
                >
                  {task.last_error}
                </Text>
              )}
            </ScrollView>
            {ask?.request_id ? (
              ask.tool === askTool ? (
                <AskCard key={card.id} input={ask.input ?? {}} {...card} />
              ) : ask.tool === planTool ? (
                <PlanCard key={card.id} {...card} />
              ) : ask.tool === enterPlanTool ? (
                <EnterPlanCard key={card.id} {...card} />
              ) : (
                <ApprovalCard
                  key={card.id}
                  request={ask}
                  workdir={task.workdir}
                  {...card}
                />
              )
            ) : chatReadOnly(task) ? (
              <Text style={[styles.readOnly, quiet]}>{chatReadOnlyNote}</Text>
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
                  task={task}
                  active={active}
                  blocked={blocked}
                  firstPending={firstPending}
                  onSend={(text, mode, files) =>
                    send(device, id, text, mode, files)
                  }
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
    </Page>
  );
}

const column = {
  width: '100%',
  maxWidth: LINE + 40,
  alignSelf: 'center',
  paddingHorizontal: 20,
} as const;

const styles = StyleSheet.create({
  root: { flex: 1 },
  notes: { ...column, gap: 2 },
  note: { fontSize: 13, lineHeight: 18 },
  failed: { flexDirection: 'row', alignItems: 'center' },
  grow: { flex: 1 },
  feed: {
    ...column,
    paddingTop: space.md,
    paddingBottom: space.lg,
    gap: space.md,
  },
  rerun: { gap: space.sm, alignItems: 'flex-start' },
  p: { fontSize: 15, lineHeight: 22 },
  alone: { padding: 20 },
  readOnly: {
    fontSize: 14,
    lineHeight: 20,
    textAlign: 'center',
    padding: space.lg,
  },
});
