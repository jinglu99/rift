import {
  askTool,
  planOf,
  planTool,
  questionsOf,
  userStepStatus,
} from '@shared/ask';
import {
  type AgentCard,
  type Block,
  editDiff,
  groupLine,
  type InitBlock,
  isLive,
  loneStep,
  type RunState,
  runText,
  type Step,
  type StepGroup,
  type ThinkBlock,
  thinkingIn,
  toolLabel,
} from '@shared/state';
import { type ReactNode, useLayoutEffect, useState } from 'react';
import {
  ActivityIndicator,
  Pressable,
  StyleSheet,
  Text,
  View,
} from 'react-native';

import { Markdown } from '@/markdown/markdown';
import type { StepAction } from '@/rift/client';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const MAX_LINES = 40;

// Long tool output keeps its tail, where errors and test summaries usually are.
export function tail(text: string): { text: string; cut: number } {
  const lines = text.split('\n');
  if (lines.length <= MAX_LINES) return { text, cut: 0 };
  return {
    text: lines.slice(-MAX_LINES).join('\n'),
    cut: lines.length - MAX_LINES,
  };
}

export type OnStep = (toolUseId: string, action: StepAction) => void;

type Ctx = {
  workdir: string;
  // Opens the sub-agent card with this key, one level below the current conversation.
  onOpenAgent(key: string): void;
  onStep: OnStep;
  // Groups of steps whose turn or sub-agent is over, so that what the reader opened in them folds.
  ended?: Set<string>;
};

// Blocks is a conversation as conversation() folds it: replies, folded steps and sub-agent cards.
export function Blocks(props: Ctx & { items: Block[] }) {
  const { items, ...ctx } = props;
  return items.map((b) => <BlockRow key={b.key} block={b} ctx={ctx} />);
}

function BlockRow({ block: b, ctx }: { block: Block; ctx: Ctx }) {
  const c = usePalette();
  switch (b.kind) {
    case 'user':
      return (
        <Text style={[styles.me, { backgroundColor: c.fill, color: c.text }]}>
          {b.text}
        </Text>
      );
    case 'say':
      return <Markdown text={b.text} cursor={b.streaming ? ' ▍' : undefined} />;
    case 'error':
      return (
        <Text
          accessibilityRole="alert"
          style={[styles.say, { color: colors.status.error }]}
        >
          {b.text}
        </Text>
      );
    case 'note':
      return (
        <Text style={[styles.note, { color: c.textTertiary }]}>{b.text}</Text>
      );
    case 'steps':
      return <StepsRow group={b} ended={!!ctx.ended?.has(b.key)} ctx={ctx} />;
    case 'agent':
      return <AgentRow card={b} ctx={ctx} />;
    case 'init':
      return <InitRow block={b} />;
    case 'think':
      return <ThinkRow block={b} />;
  }
}

// While thinking, an opened thought shows only its newest words.
const THOUGHT_TAIL = 240;

// ThinkRow is one stretch of thinking, folded to one line until tapped.
function ThinkRow({ block }: { block: ThinkBlock }) {
  const c = usePalette();
  const [open, setOpen] = useState(false);
  const text =
    block.streaming && block.text.length > THOUGHT_TAIL
      ? `…${block.text.slice(-THOUGHT_TAIL)}`
      : block.text;
  return (
    <View style={styles.tool}>
      <Head
        open={open}
        canOpen={block.text !== ''}
        onToggle={() => setOpen(!open)}
        label={block.streaming ? '思考中' : '思考过程'}
      >
        {block.streaming && (
          <ActivityIndicator size="small" color={c.textTertiary} />
        )}
      </Head>
      {open && (
        <View style={[styles.sub, { borderLeftColor: c.separator }]}>
          <Text style={[styles.meta, { color: c.textTertiary }]}>{text}</Text>
        </View>
      )}
    </View>
  );
}

// Thinking is the last line while the agent works on its answer and nothing else shows it.
export function Thinking() {
  const c = usePalette();
  return (
    <View
      accessibilityRole="text"
      accessibilityLabel="Agent 正在思考"
      style={styles.head}
    >
      <ActivityIndicator size="small" color={c.textTertiary} />
      <Text style={[styles.toolName, { color: c.textSecondary }]}>思考中</Text>
    </View>
  );
}

const stateColor = (s: RunState, c: ReturnType<typeof usePalette>) =>
  s === 'error'
    ? colors.status.error
    : s === 'stopped'
      ? colors.status.attention
      : s === 'done'
        ? colors.status.done
        : c.textTertiary;

export function RunStatus({ state }: { state: RunState }) {
  const c = usePalette();
  return (
    <View style={styles.run}>
      {isLive(state) && (
        <ActivityIndicator size="small" color={c.textTertiary} />
      )}
      <Text style={[styles.meta, { color: stateColor(state, c) }]}>
        {state === 'done' ? '✓ ' : ''}
        {runText(state)}
      </Text>
    </View>
  );
}

// Only commands and sub-agents can be stopped or moved to the background on their own.
const controllable = (tool: string) =>
  tool === 'Bash' || tool === 'Agent' || tool === 'Task';

export function StepActions(props: {
  id: string;
  tool: string;
  state: RunState;
  onStep: OnStep;
}) {
  const c = usePalette();
  if (!props.id || !controllable(props.tool) || !isLive(props.state))
    return null;
  const btn = (label: string, action: StepAction) => (
    <Pressable
      accessibilityRole="button"
      onPress={() => props.onStep(props.id, action)}
      style={[styles.sbtn, { borderColor: c.separator }]}
    >
      <Text style={[styles.sbtnText, { color: c.text }]}>{label}</Text>
    </Pressable>
  );
  return (
    <View style={styles.acts}>
      {btn('终止', 'stop')}
      {props.state === 'running' && btn('转到后台', 'background')}
    </View>
  );
}

// Head is a row that folds and unfolds the content under it.
function Head(props: {
  open: boolean;
  canOpen: boolean;
  onToggle(): void;
  label: string;
  children?: ReactNode;
}) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityState={{ expanded: props.open }}
      disabled={!props.canOpen}
      onPress={props.onToggle}
      style={styles.head}
    >
      <Text
        numberOfLines={1}
        style={[styles.toolName, { color: c.textSecondary }]}
      >
        {props.label}
      </Text>
      {props.children}
      {props.canOpen && (
        <Text style={[styles.meta, { color: c.textTertiary }]}>
          {props.open ? '⌄' : '›'}
        </Text>
      )}
    </Pressable>
  );
}

// useFold is the open state of a step row: what the reader opened folds again once the turn or
// sub-agent behind the steps is over; what they open after that stays open.
function useFold(ended?: boolean) {
  const [open, setOpen] = useState(false);
  useLayoutEffect(() => {
    if (ended) setOpen(false);
  }, [ended]);
  return [open, setOpen] as const;
}

// StepsRow folds the steps between two replies, and the thinking around them, into one line; a lone step is shown as
// itself.
function StepsRow({
  group,
  ended,
  ctx,
}: {
  group: StepGroup;
  ended?: boolean;
  ctx: Ctx;
}) {
  const c = usePalette();
  const [open, setOpen] = useFold(ended);
  const { steps, rows } = group;
  if (rows.length === 1)
    return <StepRow step={steps[0]} ended={ended} ctx={ctx} />;
  const live = steps.filter((s) => isLive(s.state)).length;
  const lone = loneStep(group);
  return (
    <View style={styles.tool}>
      <Head
        open={open}
        canOpen
        onToggle={() => setOpen(!open)}
        label={groupLine(group, ctx.workdir)}
      >
        {thinkingIn(group) && live === 0 && (
          <ActivityIndicator size="small" color={c.textTertiary} />
        )}
        {lone && (
          <>
            <Text style={[styles.meta, { color: c.textTertiary }]}>
              思考 {rows.length - 1} 次
            </Text>
            {lone.denied ? (
              <Text style={[styles.meta, { color: colors.status.error }]}>
                {lone.denied}
              </Text>
            ) : (
              <RunStatus state={lone.state} />
            )}
          </>
        )}
        {!lone && live > 0 && (
          <>
            <Text style={[styles.meta, { color: c.textTertiary }]}>
              {live} 个运行中
            </Text>
            <ActivityIndicator size="small" color={c.textTertiary} />
          </>
        )}
      </Head>
      {open && (
        <View style={[styles.sub, { borderLeftColor: c.separator }]}>
          {rows.map((r) =>
            r.kind === 'think' ? (
              <ThinkRow key={r.key} block={r} />
            ) : (
              <StepRow key={r.key} step={r} ended={ended} ctx={ctx} />
            ),
          )}
        </View>
      )}
    </View>
  );
}

function StepRow({
  step,
  ended,
  ctx,
}: {
  step: Step;
  ended?: boolean;
  ctx: Ctx;
}) {
  const c = usePalette();
  const [open, setOpen] = useFold(ended);
  const user = step.tool === askTool || step.tool === planTool;
  const diff = editDiff(step.tool, step.input);
  const added = diff?.filter((l) => l.sign === '+').length ?? 0;
  const removed = diff?.filter((l) => l.sign === '-').length ?? 0;
  const command = step.tool === 'Bash' ? String(step.input.command ?? '') : '';
  const out =
    step.result !== undefined ? tail(step.result || '（没有输出）') : null;
  const canOpen =
    user || diff !== null || out !== null || command.includes('\n');
  return (
    <View style={styles.tool}>
      <Head
        open={open}
        canOpen={canOpen}
        onToggle={() => setOpen(!open)}
        label={toolLabel(step.tool, step.input, ctx.workdir)}
      >
        {user ? (
          <Text style={[styles.meta, { color: c.textTertiary }]}>
            {userStepStatus(step)}
          </Text>
        ) : step.denied ? (
          <Text style={[styles.meta, { color: colors.status.error }]}>
            {step.denied}
          </Text>
        ) : diff ? (
          <Text style={styles.meta}>
            <Text style={{ color: colors.status.done }}>+{added}</Text>{' '}
            <Text style={{ color: colors.status.error }}>−{removed}</Text>
          </Text>
        ) : (
          <RunStatus state={step.state} />
        )}
      </Head>
      <StepActions
        id={step.id}
        tool={step.tool}
        state={step.state}
        onStep={ctx.onStep}
      />
      {open && step.tool === askTool && <AskStepBody step={step} />}
      {open && step.tool === planTool && <PlanStepBody step={step} />}
      {open && diff && (
        <View style={[styles.box, { borderColor: c.separator }]}>
          {diff.map((l, i) => (
            <Text
              key={i}
              style={[
                styles.mono,
                { color: c.text },
                l.sign === '+' && { backgroundColor: c.diffAdd },
                l.sign === '-' && { backgroundColor: c.diffDel },
              ]}
            >
              {l.sign === '-' ? '−' : '+'} {l.text}
            </Text>
          ))}
        </View>
      )}
      {open && !user && !diff && (command || out) && (
        <View
          style={[styles.box, { backgroundColor: c.code, borderColor: c.code }]}
        >
          {command !== '' && (
            <Text selectable style={[styles.mono, { color: c.text }]}>
              {command}
            </Text>
          )}
          {out && out.cut > 0 && (
            <Text style={[styles.mono, { color: c.textTertiary }]}>
              前面还有 {out.cut} 行，只显示最后 {MAX_LINES} 行
            </Text>
          )}
          {out && (
            <Text
              selectable
              style={[
                styles.mono,
                { color: step.isError ? colors.status.error : c.textSecondary },
              ]}
            >
              {out.text}
            </Text>
          )}
        </View>
      )}
    </View>
  );
}

const shown = (a: string | string[] | undefined) =>
  Array.isArray(a) ? a.join('、') : a;

// AskStepBody is the expanded 提问 step: each question with what the user answered.
function AskStepBody({ step }: { step: Step }) {
  const c = usePalette();
  return (
    <View style={[styles.box, styles.pad, { borderColor: c.separator }]}>
      {questionsOf(step.input).map((q) => (
        <View key={q.question}>
          <Text style={[styles.meta, { color: c.textTertiary }]}>
            {q.question}
          </Text>
          <Text style={[styles.say, { color: c.text }]}>
            {shown(step.answers?.[q.question]) ??
              (step.denied ? '没有回答' : '等你回答')}
          </Text>
        </View>
      ))}
    </View>
  );
}

// PlanStepBody is the expanded 计划 step: the whole plan and what became of it.
function PlanStepBody({ step }: { step: Step }) {
  const c = usePalette();
  return (
    <View style={[styles.box, styles.pad, { borderColor: c.separator }]}>
      <Markdown text={planOf(step.input)} />
      {step.note && (
        <Text style={[styles.meta, { color: c.textTertiary }]}>
          修改意见：{step.note}
        </Text>
      )}
    </View>
  );
}

// AgentRow is a sub-agent call; tapping it opens the sub-agent's conversation.
function AgentRow({ card, ctx }: { card: AgentCard; ctx: Ctx }) {
  const c = usePalette();
  return (
    <View
      style={[
        styles.agent,
        { borderColor: c.separator, backgroundColor: c.surface },
      ]}
    >
      <Pressable
        accessibilityRole="button"
        onPress={() => ctx.onOpenAgent(card.key)}
        style={styles.head}
      >
        <Text numberOfLines={1} style={[styles.toolName, { color: c.text }]}>
          子 agent{card.description ? ` · ${card.description}` : ''}
        </Text>
        <RunStatus state={card.state} />
        <Text style={[styles.meta, { color: c.textTertiary }]}>
          {card.steps} 步 ›
        </Text>
      </Pressable>
      <StepActions
        id={card.id}
        tool={card.tool}
        state={card.state}
        onStep={ctx.onStep}
      />
    </View>
  );
}

const initText = (b: InitBlock) =>
  b.state === 'done'
    ? '已完成'
    : b.state === 'stopped'
      ? '已中断'
      : b.error || '初始化脚本失败';

// InitRow is the project's init script run before the first message; open while running or failed.
function InitRow({ block }: { block: InitBlock }) {
  const c = usePalette();
  const [open, setOpen] = useState<boolean | null>(null);
  const shownOpen =
    open ?? (block.state === 'running' || block.state === 'failed');
  const failed = block.state === 'failed';
  return (
    <View style={styles.tool}>
      <Head
        open={shownOpen}
        canOpen
        onToggle={() => setOpen(!shownOpen)}
        label="初始化脚本"
      >
        {block.state === 'running' ? (
          <ActivityIndicator size="small" color={c.textTertiary} />
        ) : (
          <Text
            style={[
              styles.meta,
              { color: failed ? colors.status.error : c.textTertiary },
            ]}
          >
            {initText(block)}
          </Text>
        )}
      </Head>
      {shownOpen && (
        <View
          style={[styles.box, { backgroundColor: c.code, borderColor: c.code }]}
        >
          <Text
            style={[
              styles.mono,
              { color: failed ? colors.status.error : c.textSecondary },
            ]}
          >
            {
              tail(
                block.output ||
                  (block.state === 'running' ? '' : '（没有输出）'),
              ).text
            }
          </Text>
        </View>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  me: {
    alignSelf: 'flex-end',
    maxWidth: '82%',
    borderRadius: radius.container,
    paddingVertical: 10,
    paddingHorizontal: space.md,
    fontSize: 15,
    lineHeight: 21,
    overflow: 'hidden',
  },
  say: { fontSize: 15, lineHeight: 22 },
  note: { fontSize: 13, lineHeight: 18, textAlign: 'center' },
  tool: { gap: space.sm },
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: 24,
  },
  toolName: { flex: 1, fontSize: 13, lineHeight: 18 },
  meta: { fontSize: 13, lineHeight: 18 },
  run: { flexDirection: 'row', alignItems: 'center', gap: space.xs },
  acts: { flexDirection: 'row', gap: space.sm },
  sbtn: {
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.control,
    paddingHorizontal: space.md,
    minHeight: 32,
    justifyContent: 'center',
  },
  sbtnText: { fontSize: 13, lineHeight: 18, fontWeight: '600' },
  sub: {
    borderLeftWidth: 2,
    paddingLeft: space.md,
    gap: space.sm,
  },
  agent: {
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.container,
    padding: space.md,
    gap: space.sm,
  },
  box: {
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.control,
    paddingVertical: space.xs,
    overflow: 'hidden',
  },
  pad: { padding: space.sm, gap: space.sm },
  mono: {
    fontFamily: 'monospace',
    fontSize: 12,
    lineHeight: 20,
    paddingHorizontal: space.sm,
  },
});
