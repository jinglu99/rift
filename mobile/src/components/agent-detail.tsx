import { currentStep, findAgent } from '@shared/agents';
import {
  conversation,
  isLive,
  pendingRequests,
  runText,
  taskKey,
  toolLabel,
  withCarried,
} from '@shared/state';
import {
  agentRecentRows,
  agentStepsEnded,
  recentCountPhone,
} from '@shared/turns';
import { useEffect, useMemo } from 'react';
import { ScrollView, StyleSheet, Text, View } from 'react-native';

import { Blocks, StepActions } from '@/components/feed-row';
import { PanelPage } from '@/components/panel-page';
import { Spinner } from '@/components/spinner';
import { ToLatest } from '@/components/to-latest';
import { useFollow } from '@/components/use-follow';
import { Markdown } from '@/markdown/markdown';
import { useTaskStore } from '@/rift/tasks';
import { useStepAction } from '@/rift/use-step-action';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// AgentDetail is one sub-agent's whole conversation: its instructions, what it did and said, and
// the result it handed back.
export function AgentDetail(props: {
  device: string;
  id: string;
  path: string[];
  onOpen(key: string): void;
  onOpenThought(key: string): void;
  // Absent for one there is nothing under.
  onBack?(): void;
  onClose(): void;
}) {
  const { device, id, path } = props;
  const c = usePalette();
  const { state, history, openHistory } = useTaskStore();
  const key = taskKey(device, id);
  const task = state.tasks[key];
  const events = state.events[key];
  const carried = state.carried[key];
  const shown = !!task;
  useEffect(() => {
    if (shown) openHistory(device, id);
  }, [shown, openHistory, device, id]);
  const loading = history(device, id);
  const items = useMemo(
    () => conversation(withCarried(carried, events ?? [])),
    [carried, events],
  );
  const asking = useMemo(
    () =>
      new Set(pendingRequests(events ?? []).map((p) => p.tool_use_id ?? '')),
    [events],
  );
  const card = findAgent(items, path);
  const ended = useMemo(
    () => (card ? agentStepsEnded(card) : undefined),
    [card],
  );
  const recent = useMemo(
    () => (card ? agentRecentRows(card, recentCountPhone) : undefined),
    [card],
  );
  const step = useStepAction(device, id);
  const follow = useFollow('end', events?.length);
  const live = !!card && isLive(card.state);
  const now = live ? currentStep(card.items) : null;
  const workdir = task?.workdir ?? '';
  const label = { color: c.textTertiary };

  return (
    <PanelPage
      title={card?.description || '子 agent'}
      sub={
        card ? `子 agent，${runText(card.state)}，${card.steps} 步` : undefined
      }
      onBack={props.onBack}
      onClose={props.onClose}
    >
      {card && (
        <View style={styles.acts}>
          <StepActions
            id={card.id}
            tool={card.tool}
            state={card.state}
            onStep={step.run}
          />
        </View>
      )}
      {step.notice !== '' && (
        <Text
          accessibilityRole="alert"
          style={[styles.notice, { color: c.textAttention }]}
        >
          {step.notice}
        </Text>
      )}
      {!card ? (
        <Text style={[styles.p, label]}>
          {!task
            ? state.gone[key]
              ? '这个任务已经删除。'
              : '正在读取任务…'
            : loading.loading
              ? '正在加载对话记录…'
              : loading.error
                ? `没能加载对话记录：${loading.error}`
                : '找不到这个子 agent。'}
        </Text>
      ) : (
        <View style={styles.scroll}>
          <ScrollView
            {...follow.props}
            style={styles.scroll}
            contentContainerStyle={styles.feed}
          >
            {card.prompt !== '' && (
              <View style={styles.part}>
                <Text style={[styles.label, label]}>它收到的指令</Text>
                <View
                  accessibilityLabel="指令"
                  style={[styles.box, { backgroundColor: c.surface }]}
                >
                  <Markdown text={card.prompt} />
                </View>
              </View>
            )}
            <Blocks
              items={card.items}
              ended={ended}
              recent={recent}
              asking={asking}
              workdir={workdir}
              onOpenAgent={props.onOpen}
              onOpenThought={props.onOpenThought}
              onStep={step.run}
            />
            {card.denied && (
              <Text style={[styles.text, { color: c.textError }]}>
                {card.denied}
              </Text>
            )}
            {card.result !== undefined && (
              <View accessibilityLabel="结果" style={styles.part}>
                <Text
                  style={[
                    styles.label,
                    card.isError ? { color: c.textError } : label,
                  ]}
                >
                  {card.isError ? '出错，交回主 agent' : '交回主 agent 的结果'}
                </Text>
                <Markdown text={card.result || '（没有输出）'} />
              </View>
            )}
          </ScrollView>
          <ToLatest
            away={follow.away}
            unread={follow.unread}
            onPress={follow.latest}
          />
        </View>
      )}
      {live && (
        <View
          accessibilityRole="summary"
          style={[styles.now, { borderTopColor: c.separator }]}
        >
          <Spinner />
          <Text
            numberOfLines={1}
            style={[styles.nowText, { color: c.textSecondary }]}
          >
            {now
              ? toolLabel(now.tool, now.input, workdir)
              : runText(card.state)}
          </Text>
        </View>
      )}
    </PanelPage>
  );
}

const styles = StyleSheet.create({
  acts: { paddingHorizontal: 20 },
  notice: { fontSize: 13, lineHeight: 18, paddingHorizontal: 20 },
  scroll: { flex: 1 },
  feed: { paddingHorizontal: 20, paddingVertical: space.sm, gap: space.md },
  part: { gap: space.sm },
  label: { fontSize: 13, lineHeight: 18 },
  box: { borderRadius: radius.container, padding: 14 },
  text: { fontSize: 15, lineHeight: 21 },
  p: { fontSize: 15, lineHeight: 21, paddingHorizontal: 20 },
  now: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: 48,
    paddingHorizontal: 20,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  nowText: { flex: 1, fontSize: 14, lineHeight: 20 },
});
