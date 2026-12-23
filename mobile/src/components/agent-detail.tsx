import { currentStep, findAgent } from '@shared/agents';
import {
  conversation,
  isLive,
  runText,
  taskKey,
  toolLabel,
} from '@shared/state';
import { agentRecentRows, agentStepsEnded } from '@shared/turns';
import { router } from 'expo-router';
import { type ComponentRef, useEffect, useMemo, useRef } from 'react';
import {
  ActivityIndicator,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { Blocks, RunStatus, StepActions } from '@/components/feed-row';
import { Markdown } from '@/markdown/markdown';
import { agentHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useStepAction } from '@/rift/use-step-action';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// AgentDetail is one sub-agent's whole conversation: its instructions, what it did and said, and
// the result it handed back.
export function AgentDetail(props: {
  device: string;
  id: string;
  path: string[];
}) {
  const { device, id, path } = props;
  const c = usePalette();
  const { state, history, openHistory } = useTaskStore();
  const key = taskKey(device, id);
  const task = state.tasks[key];
  const events = state.events[key];
  const shown = !!task;
  useEffect(() => {
    if (shown) openHistory(device, id);
  }, [shown, openHistory, device, id]);
  const loading = history(device, id);
  const items = useMemo(() => conversation(events ?? []), [events]);
  const card = findAgent(items, path);
  const ended = useMemo(
    () => (card ? agentStepsEnded(card) : undefined),
    [card],
  );
  const recent = useMemo(
    () => (card ? agentRecentRows(card) : undefined),
    [card],
  );
  const step = useStepAction(device, id);
  const scroll = useRef<ComponentRef<typeof ScrollView>>(null);
  const atBottom = useRef(true);
  const back = () => (router.canGoBack() ? router.back() : router.replace('/'));
  const now = card && isLive(card.state) ? currentStep(card.items) : null;
  const workdir = task?.workdir ?? '';

  return (
    <SafeAreaView style={[styles.root, { backgroundColor: c.bg }]}>
      <View style={[styles.nav, { borderBottomColor: c.separator }]}>
        <Pressable
          accessibilityRole="button"
          accessibilityLabel={path.length > 1 ? '返回上一层' : '返回'}
          onPress={back}
          style={styles.back}
        >
          <Text style={[styles.backText, { color: c.text }]}>‹</Text>
        </Pressable>
        <View style={styles.navMain}>
          <Text numberOfLines={1} style={[styles.t1, { color: c.text }]}>
            子 agent{card?.description ? ` · ${card.description}` : ''}
          </Text>
          {card && <RunStatus state={card.state} />}
        </View>
        <View style={styles.back} />
      </View>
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
          style={[styles.notice, { color: colors.status.attention }]}
        >
          {step.notice}
        </Text>
      )}
      {!card ? (
        <Text style={[styles.p, { color: c.textTertiary }]}>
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
          {card.prompt !== '' && (
            <View
              accessibilityLabel="指令"
              style={[styles.me, { backgroundColor: c.fill }]}
            >
              <Markdown text={card.prompt} />
            </View>
          )}
          <Blocks
            items={card.items}
            ended={ended}
            recent={recent}
            workdir={workdir}
            onOpenAgent={(k) =>
              router.push(agentHref(device, id, [...path, k]))
            }
            onStep={step.run}
          />
          {card.denied && (
            <Text style={[styles.p, { color: colors.status.error }]}>
              {card.denied}
            </Text>
          )}
          {card.result !== undefined && (
            <View
              accessibilityLabel="结果"
              style={[
                styles.result,
                {
                  borderColor: card.isError ? colors.status.error : c.separator,
                },
              ]}
            >
              <Text
                style={[
                  styles.lbl,
                  {
                    color: card.isError ? colors.status.error : c.textTertiary,
                  },
                ]}
              >
                {card.isError ? '出错，交回主 agent' : '交回主 agent 的结果'}
              </Text>
              <Markdown text={card.result || '（没有输出）'} />
            </View>
          )}
        </ScrollView>
      )}
      {card && isLive(card.state) && (
        <View
          accessibilityRole="summary"
          style={[styles.now, { borderTopColor: c.separator }]}
        >
          <ActivityIndicator size="small" color={c.textTertiary} />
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
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1 },
  nav: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    paddingHorizontal: space.md,
    minHeight: 56,
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  back: {
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
  },
  backText: { fontSize: 30, lineHeight: 34 },
  navMain: { flex: 1, minWidth: 0, alignItems: 'center', gap: 2 },
  t1: { fontSize: 16, lineHeight: 22, fontWeight: '600' },
  acts: { paddingHorizontal: space.lg, paddingTop: space.sm },
  notice: { fontSize: 12, lineHeight: 16, paddingHorizontal: space.lg },
  feed: { padding: space.lg, gap: space.md },
  me: {
    alignSelf: 'flex-end',
    maxWidth: '90%',
    borderRadius: radius.container,
    padding: space.md,
  },
  result: {
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.container,
    padding: space.md,
    gap: space.sm,
  },
  lbl: { fontSize: 12, lineHeight: 16 },
  p: { fontSize: 15, lineHeight: 21, padding: space.lg },
  now: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    paddingHorizontal: space.lg,
    paddingVertical: space.sm,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  nowText: { flex: 1, fontSize: 13, lineHeight: 18 },
});
