import type { Switched } from '@shared/agentswitch';
import type { replyTurns } from '@shared/bossreply';
import { clockTime, duration } from '@shared/format';
import { memoryChangeText } from '@shared/memory';
import { ownFiles } from '@shared/attachments';
import { plainMessage, splitMessage } from '@shared/pasted';
import {
  lineOpen,
  listed,
  type Opened,
  noneOpened,
  openReply,
  toggleEarlier,
  toggleLine,
  toggleTurn,
} from '@shared/progress';
import type { Quote } from '@shared/quote';
import type { TurnEnd } from '@shared/turns';
import type { MemoryNote, TaskWait } from '@shared/types';
import { isWaited } from '@shared/waits';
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
  stepsSummary,
  thoughtLine,
  type RunState,
  runText,
  type Step,
  type StepGroup,
  type ThinkBlock,
  thinkingIn,
  toolLabel,
} from '@shared/state';
import {
  type ComponentRef,
  type ReactNode,
  Fragment,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import {
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  useWindowDimensions,
  View,
} from 'react-native';

import { SaidWords } from '@/components/tagged';
import { Answer, Aside, FromOthers, Handed } from '@/components/bosses';
import { BossFoot, BossReply, type Speaker } from '@/components/boss-reply';
import { Answered } from '@/components/consent';
import { Icon, type IconName } from '@/components/icon';
import { RightClick } from '@/components/input-view';
import { NotGiven } from '@/components/limits';
import { Attached } from '@/components/media';
import type { Held } from '@/components/message-menu';
import { PastedCards } from '@/components/pasted';
import { Progress } from '@/components/progress';
import { QuoteButton, QuoteCards } from '@/components/quotes';
import { Spinner } from '@/components/spinner';
import { WorkMade } from '@/components/works';
import { SwitchedLine } from '@/components/switched';
import { Waited, WaitMark } from '@/components/waits';
import { Took } from '@/components/took';
import { Markdown } from '@/markdown/markdown';
import type { StepAction } from '@/rift/client';
import { radius, space } from '@/theme/tokens';
import { useSized } from '@/theme/look';
import { usePalette } from '@/theme/use-palette';

import { Working } from './working';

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
  // The device the task is on, for the way to others there.
  device?: string;
  taskId?: string;
  // Opens the sub-agent card with this key, one level below the current conversation.
  onOpenAgent(key: string): void;
  onStep: OnStep;
  // Groups of steps whose turn or sub-agent is over, so that what the reader opened in them folds.
  ended?: Set<string>;
  // Steps and thoughts to keep in sight while the agent works.
  recent?: ReadonlySet<string>;
  // Steps that wait for the user to allow them, by tool_use_id: they have not begun.
  asking?: ReadonlySet<string>;
  // What the task waits for.
  wait?: TaskWait;
  // The sub-agent open beside the conversation, by its card's key.
  agent?: string;
  // Opens all of a thought, or a command with its output, by its key.
  onOpenThought(key: string): void;
  // Only the conversation of the task itself has these: when each message was sent, by its key, where each turn ended,
  // and what can be done with either.
  times?: ReadonlyMap<string, string>;
  ends?: ReadonlyMap<string, TurnEnd>;
  onHold?(h: Held): void;
  // Has the message being written quote a message or the answer of a turn, and leads from a quote to where it was said.
  quoting?: {
    has(endSeq: number): boolean;
    loading: number | null;
    turn(endSeq: number): void;
    block(b: Block, part?: string): void;
    open(q: Quote, from: number): void;
  };
  rewind?: {
    // The messages that can be gone back to; none that were gone back on already.
    to: ReadonlySet<string>;
    why?: string;
    go(seq: number): void;
    edit(seq: number): void;
    // Rewinds whose turns are shown again, and the events they went back on.
    shown: ReadonlySet<number>;
    hidden: ReadonlySet<number>;
    toggle(seq: number): void;
  };
  fork?: { why?: string; go(seq: number): void };
  // Names the agent that answered a turn, by the event that ended it, where more than one has; turns from before from
  // cannot be forked.
  who?(endSeq: number): string;
  from?: number;
  // Shows what an agent was told when it went on.
  onHandover?(of: Switched): void;
  // The error the task stopped at is shown elsewhere.
  failed?: string;
  // The lines of progress the reader opened, and the turns in them.
  opened?: Opened;
  onOpened?(o: Opened): void;
  // The one who answers here, when it is a boss, and how its replies are laid out, by all of the conversation.
  boss?: Speaker & { replies: ReturnType<typeof replyTurns> };
  memory?: {
    // Takes back what the agent changed; answers why it could not.
    undo(note: MemoryNote): Promise<string | null>;
    // Opens the import of what Claude Code remembered before.
    old(): void;
  };
  // The block to lead the reader to, by its key, and where it turned out to be.
  // Told of where each block of the conversation is.
  onPlace?(key: string, y: number, height: number): void;
  // n is another one each time; quiet leaves out that it stands out for a moment.
  target?: {
    key: string;
    n?: number;
    quiet?: boolean;
    found(y: number): void;
  };
  // The block that what is new to the reader starts with, by its key.
  newFrom?: string;
};

const toolIcon = (tool: string): IconName => {
  switch (tool) {
    case 'Bash':
      return 'terminal';
    case 'Edit':
    case 'MultiEdit':
    case 'Write':
    case 'NotebookEdit':
      return 'pen';
    case 'Glob':
    case 'Grep':
      return 'search';
    case 'WebFetch':
    case 'WebSearch':
      return 'globe';
    case 'Read':
    case 'NotebookRead':
    case 'LS':
      return 'file';
    case 'Agent':
    case 'Task':
      return 'bot';
    case askTool:
      return 'message';
    case planTool:
      return 'plan';
    default:
      return 'tool';
  }
};

function groupIcon({ steps }: StepGroup): IconName {
  if (!steps.length) return 'brain';
  return new Set(steps.map((s) => s.tool)).size === 1
    ? toolIcon(steps[0].tool)
    : 'layers-down';
}

// Blocks is a conversation as conversation() folds it: replies, folded steps and sub-agent cards.
export function Blocks(props: Ctx & { items: Block[] }) {
  const { items, ...ctx } = props;
  return items.map((b, i) => {
    const end = ctx.ends?.get(b.key);
    return (
      <Fragment key={b.key}>
        {b.key === ctx.newFrom && <NewLine />}
        <Place
          key={ctx.target?.key === b.key ? `to ${ctx.target.n}` : ''}
          k={b.key}
          target={ctx.target?.key === b.key ? ctx.target : undefined}
          onPlace={ctx.onPlace}
        >
          <BlockRow block={b} newest={i === items.length - 1} ctx={ctx} />
        </Place>
        {end && <TurnFoot end={end} ctx={ctx} />}
      </Fragment>
    );
  });
}

// NewLine stands above what is new to the reader.
function NewLine() {
  const c = usePalette();
  const rule = [styles.rule, { backgroundColor: c.separator }];
  return (
    <View style={styles.newLine}>
      <View style={rule} />
      <Text style={[styles.meta, { color: c.textSecondary }]}>
        以下是新消息
      </Text>
      <View style={rule} />
    </View>
  );
}

const MARKED = 1800;

// Place tells where a block is. The one that is led to stands out for a moment, unless that is to be quiet.
function Place(props: {
  k: string;
  target?: Ctx['target'];
  onPlace?: Ctx['onPlace'];
  children: ReactNode;
}) {
  const { k, target, onPlace } = props;
  const c = usePalette();
  const [marked, setMarked] = useState(!!target && !target.quiet);
  useEffect(() => {
    if (!marked) return;
    const timer = setTimeout(() => setMarked(false), MARKED);
    return () => clearTimeout(timer);
  }, [marked]);
  if (!target && !onPlace) return props.children;
  return (
    <View
      testID={target && 'target'}
      collapsable={false}
      onLayout={({ nativeEvent: { layout } }) => {
        onPlace?.(k, layout.y, layout.height);
        target?.found(layout.y);
      }}
      style={target && [styles.target, marked && { backgroundColor: c.ring }]}
    >
      {props.children}
    </View>
  );
}

// TurnFoot closes a turn with when it ended, how long it ran, and a way to go on from there in another task.
function TurnFoot({ end, ctx }: { end: TurnEnd; ctx: Ctx }) {
  const c = usePalette();
  const says = [
    clockTime(end.end, new Date()),
    end.ms === undefined ? '' : `用时 ${duration(end.ms)}`,
    ctx.who?.(end.endSeq) ?? '',
  ].filter(Boolean);
  const fork = ctx.fork && end.endSeq > (ctx.from ?? 0) && end.fork;
  const gone = ctx.rewind?.hidden.has(end.endSeq);
  const { quoting } = ctx;
  const quotes = quoting?.has(end.endSeq);
  const boss = ctx.boss?.replies.feet.get(end.endSeq);
  if (!says.length && !fork && !quotes) return null;
  return (
    <View style={styles.foot}>
      <Text style={[styles.meta, { color: c.textTertiary }]}>
        {says.join('，')}
      </Text>
      {quotes && boss && (
        <BossFoot
          foot={boss}
          device={ctx.device ?? ''}
          busy={quoting!.loading !== null}
          onQuote={() => quoting!.turn(end.endSeq)}
        />
      )}
      {quotes && !boss && (
        <QuoteButton
          label="引用这次回复"
          disabled={quoting!.loading !== null}
          onPress={() => quoting!.turn(end.endSeq)}
        />
      )}
      {fork && fork.ok && !gone && !ctx.fork!.why && (
        <Pressable
          accessibilityRole="button"
          accessibilityLabel="从这一轮分叉"
          hitSlop={8}
          onPress={() => ctx.fork!.go(fork.seq)}
          style={({ pressed }) => [styles.fork, { opacity: pressed ? 0.5 : 1 }]}
        >
          <Icon name="fork" size={14} color={c.textTertiary} />
          <Text style={[styles.meta, { color: c.textTertiary }]}>分叉</Text>
        </Pressable>
      )}
    </View>
  );
}

// Elapsed counts up from since while a turn runs.
export function Elapsed({ since }: { since: string }) {
  const c = usePalette();
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, []);
  const ms = now - Date.parse(since);
  if (Number.isNaN(ms)) return null;
  return (
    <Text style={[styles.meta, { color: c.textTertiary }]}>
      已运行 {duration(ms)}
    </Text>
  );
}

function BlockRow({
  block: b,
  newest,
  ctx,
}: {
  block: Block;
  newest: boolean;
  ctx: Ctx;
}) {
  const c = usePalette();
  const sized = useSized();
  const back = ctx.rewind?.to.has(b.key)
    ? {
        go: () => ctx.rewind!.go(Number(b.key)),
        edit: () => ctx.rewind!.edit(Number(b.key)),
        ...(ctx.rewind.why ? { why: ctx.rewind.why } : {}),
      }
    : undefined;
  const { quoting } = ctx;
  const quote = quoting && ((part?: string) => quoting.block(b, part));
  const hold = (text: string) =>
    ctx.onHold && (() => ctx.onHold!({ text, rewind: back, quote }));
  const sent = clockTime(ctx.times?.get(b.key) ?? '', new Date());
  switch (b.kind) {
    case 'user': {
      if (b.from)
        return (
          <FromOthers
            from={b.from}
            text={b.text}
            device={ctx.device ?? ''}
            onQuote={quote}
          />
        );
      const said = splitMessage(b.text);
      const own = ownFiles(b.attachments, said.quotes);
      // The projects are named in the sentence itself.
      const quoted = !!said.quotes?.some((q) => q.kind !== 'project');
      return (
        <RightClick onMenu={hold(plainMessage(b.text)) || undefined}>
          <Pressable
            accessible={false}
            onLongPress={hold(plainMessage(b.text))}
            style={styles.mine}
          >
            {own.length > 0 && <Attached list={own} own />}
            <PastedCards pastes={said.pastes} />
            {quoted && (
              <View
                style={[styles.me, styles.quoting, { backgroundColor: c.fill }]}
              >
                <QuoteCards
                  quotes={said.quotes}
                  home={{ device: ctx.device ?? '', id: ctx.taskId ?? '' }}
                  onOpen={quoting && ((q) => quoting.open(q, Number(b.key)))}
                />
                {said.text !== '' && (
                  <SaidWords
                    text={said.text}
                    quotes={said.quotes}
                    onLongPress={hold(plainMessage(b.text))}
                    style={[sized(16, 24), { color: c.text }]}
                  />
                )}
              </View>
            )}
            {said.text !== '' && !quoted && (
              <SaidWords
                text={said.text}
                quotes={said.quotes}
                onLongPress={hold(plainMessage(b.text))}
                style={[
                  styles.me,
                  sized(16, 24),
                  { backgroundColor: c.fill, color: c.text },
                ]}
              />
            )}
            {(!!sent || quote) && (
              <View style={styles.sentRow}>
                {!!sent && (
                  <Text style={[styles.sent, { color: c.textTertiary }]}>
                    {sent}
                  </Text>
                )}
                {quote && (
                  <QuoteButton label="引用这条消息" onPress={() => quote()} />
                )}
              </View>
            )}
          </Pressable>
        </RightClick>
      );
    }
    case 'answer':
      return (
        <Answer
          from={b.from}
          text={b.text}
          isError={b.isError}
          device={ctx.device ?? ''}
          onQuote={b.isError ? undefined : quote}
        />
      );
    case 'work':
      return (
        <WorkMade n={b.note} device={ctx.device ?? ''} here={ctx.taskId} />
      );
    case 'handed':
      return <Handed ids={b.ids} lined={b.lined} device={ctx.device ?? ''} />;
    case 'settled':
      return (
        <Took
          notes={b.notes}
          device={ctx.device ?? ''}
          taskId={ctx.taskId ?? ''}
          onOpen={
            quoting &&
            ((q) => quoting.open(q, Number(b.key.replace(/^settled:/, ''))))
          }
        />
      );
    case 'say':
      if (ctx.boss)
        return (
          <BossReply
            text={b.text}
            device={ctx.device ?? ''}
            cursor={b.streaming ? ' ▍' : undefined}
            speaker={ctx.boss.replies.heads.has(b.key) ? ctx.boss : undefined}
            onQuote={quote}
            onHold={ctx.onHold}
            mark={ctx.boss.replies.marks.get(b.key)}
            onRest={
              ctx.boss.replies.marks.has(b.key) &&
              ctx.onOpened &&
              !ctx.opened?.replies.has(b.key)
                ? () =>
                    ctx.onOpened!(openReply(ctx.opened ?? noneOpened, b.key))
                : undefined
            }
            asks={ctx.boss.replies.asks.get(b.key)}
            taskId={ctx.taskId}
            onOpen={quoting && ((q) => quoting.open(q, Number(b.key)))}
          />
        );
      return (
        <RightClick
          onMenu={ctx.onHold && (() => ctx.onHold!({ text: b.text, quote }))}
        >
          <Pressable
            accessible={false}
            disabled={!ctx.onHold}
            onLongPress={() => ctx.onHold?.({ text: b.text, quote })}
          >
            <Markdown text={b.text} cursor={b.streaming ? ' ▍' : undefined} />
          </Pressable>
        </RightClick>
      );
    case 'switched':
      return (
        <SwitchedLine
          of={b}
          onHandover={ctx.onHandover && (() => ctx.onHandover!(b))}
        />
      );
    case 'error':
      if (ctx.failed === b.key) return null;
      return (
        <Text
          accessibilityRole="alert"
          style={[sized(16, 26), { color: c.textError }]}
        >
          {b.text}
        </Text>
      );
    case 'rewound': {
      const { rewind } = ctx;
      const open = !!rewind?.shown.has(Number(b.key));
      return (
        <View style={styles.rewound}>
          <Text style={[styles.note, { color: c.textTertiary }]}>{b.text}</Text>
          {b.conversation && rewind && (
            <Pressable
              accessibilityRole="button"
              accessibilityState={{ expanded: open }}
              hitSlop={10}
              onPress={() => rewind.toggle(Number(b.key))}
            >
              <Text style={[styles.sbtnText, { color: c.text }]}>
                {open ? '收起' : '显示'}
              </Text>
            </Pressable>
          )}
        </View>
      );
    }
    case 'memory':
      return <MemoryLine note={b.note} undone={b.undone} ctx={ctx} />;
    case 'legacy':
      return (
        <View style={styles.memory}>
          <Icon name="bookmark" size={16} color={c.textTertiary} />
          <View style={styles.memoryWords}>
            <Text style={[styles.memoryText, { color: c.textTertiary }]}>
              {b.text}
            </Text>
            {ctx.memory && (
              <Pressable
                accessibilityRole="button"
                hitSlop={10}
                onPress={ctx.memory.old}
              >
                <Text style={[styles.sbtnText, { color: c.text }]}>
                  选择导入或跳过
                </Text>
              </Pressable>
            )}
          </View>
        </View>
      );
    case 'note':
      if (b.from?.answer)
        return <Answered answer={b.from.answer} device={ctx.device ?? ''} />;
      if (b.from)
        return <Aside text={b.text} from={b.from} device={ctx.device ?? ''} />;
      if (b.limit) return <NotGiven text={b.text} category={b.limit} />;
      return (
        <Text style={[styles.note, { color: c.textTertiary }]}>{b.text}</Text>
      );
    // A thought may turn into the first row of a group; as one of its own it keeps its place and stays open.
    case 'think':
    case 'steps':
      return (
        <StepsRow
          group={
            b.kind === 'steps'
              ? b
              : { kind: 'steps', key: b.key, steps: [], rows: [b] }
          }
          ended={!!ctx.ended?.has(b.key)}
          working={newest}
          ctx={ctx}
        />
      );
    case 'agent':
      return <AgentRow card={b} ctx={ctx} />;
    case 'init':
      return <InitRow block={b} />;
    case 'progress': {
      const opened = ctx.opened ?? noneOpened;
      // Where things are is known of the line, not of what is in it.
      const inside = { ...ctx, onPlace: undefined, target: undefined };
      return (
        <Progress
          block={b}
          device={ctx.device ?? ''}
          open={lineOpen(opened, b)}
          onToggle={() => ctx.onOpened?.(toggleLine(opened, b))}
          list={listed(opened, b, new Date())}
          onEarlier={() => ctx.onOpened?.(toggleEarlier(opened, b))}
          whole={opened.turns}
          onWhole={(seq) => ctx.onOpened?.(toggleTurn(opened, seq))}
          all={(t) => <Blocks {...inside} items={t.items} />}
        />
      );
    }
  }
}

const THOUGHT_LINES = 5;
const THOUGHT_LINE = 18;

// What can show of a thought in a few lines. The end moves on a chunk at a time, as the lines would be broken anew with
// every word if it moved with them.
const CHUNK = 1000;
export const thoughtPart = (text: string, end: boolean) =>
  end
    ? text
        .slice(Math.max(0, Math.floor(text.length / CHUNK) - 1) * CHUNK)
        .trimEnd()
    : text.slice(0, 2 * CHUNK);

// ThinkRow is one stretch of thinking, folded to one line until tapped. Open it is a few lines high at most, also once
// it is over; all of a long one is in a panel only (decision 0146).
function ThinkRow({
  block,
  lined,
  onOpen,
  ctx,
}: {
  block: ThinkBlock;
  lined?: boolean;
  onOpen?(open: boolean): void;
  ctx: Ctx;
}) {
  const c = usePalette();
  const { fontScale } = useWindowDimensions();
  const [open, setOpen] = useState(false);
  // Opened while the agent thought, it stays at the end it was read at.
  const [atEnd, setAtEnd] = useState(false);
  const [height, setHeight] = useState(0);
  const box = useRef<ComponentRef<typeof ScrollView>>(null);
  const most = THOUGHT_LINES * THOUGHT_LINE * fontScale;
  return (
    <View style={styles.tool}>
      <Head
        open={open}
        canOpen={block.text !== ''}
        onToggle={() => {
          setOpen(!open);
          setAtEnd(block.streaming);
          setHeight(0);
          onOpen?.(!open);
        }}
        label={block.streaming ? '思考中' : '思考过程'}
        about={lined && !open ? thoughtLine(block.text) : ''}
        icon="brain"
        working={block.streaming}
      >
        {open && height > most + 1 && (
          <Pressable
            accessibilityRole="button"
            onPress={() => ctx.onOpenThought(block.key)}
            hitSlop={{ top: 4, bottom: 4 }}
            style={({ pressed }) => [
              styles.sbtn,
              { opacity: pressed ? 0.5 : 1 },
            ]}
          >
            <Text style={[styles.sbtnText, { color: c.text }]}>看全文</Text>
          </Pressable>
        )}
      </Head>
      {open && (
        <View style={[styles.sub, { borderLeftColor: c.separator }]}>
          {/* A text inside a plain view would be measured no higher than that, and never known to be longer. It takes
              no touches, which are the conversation's to scroll by. */}
          <ScrollView
            ref={box}
            testID="thought"
            scrollEnabled={false}
            showsVerticalScrollIndicator={false}
            style={[styles.thought, { maxHeight: most }]}
            onContentSizeChange={(_, h) => {
              setHeight(h);
              if (atEnd) box.current?.scrollToEnd({ animated: false });
            }}
          >
            <Text style={[styles.meta, { color: c.textTertiary }]}>
              {thoughtPart(block.text, atEnd)}
            </Text>
          </ScrollView>
        </View>
      )}
    </View>
  );
}

// Thinking is the last line while the agent works on its answer and nothing else shows it. After steps that are in sight
// it is where the next one comes, so that nothing moves when that takes its place.
export function Thinking({ next }: { next?: boolean }) {
  const c = usePalette();
  return (
    <View
      accessibilityRole="text"
      accessibilityLabel="Agent 正在思考"
      style={[
        styles.head,
        next && [styles.lined, styles.next, { borderLeftColor: c.separator }],
      ]}
    >
      <Spinner />
      <Working style={styles.toolName}>思考中</Working>
    </View>
  );
}

const stateColor = (s: RunState, c: ReturnType<typeof usePalette>) =>
  s === 'error'
    ? c.textError
    : s === 'stopped'
      ? c.textAttention
      : s === 'done'
        ? c.textDone
        : c.textTertiary;

// RunStatus names a step's state where its icon does not: a turning ring runs, and what is over is over.
function RunStatus({ state, wait }: { state: RunState; wait?: TaskWait }) {
  const c = usePalette();
  // What for is said below the title of the page.
  if (wait && state === 'running' && isWaited(state, wait))
    return (
      <View style={styles.waits}>
        <WaitMark size={13} />
        <Text style={[styles.meta, { color: c.textTertiary }]}>
          <Waited wait={wait} brief />
        </Text>
      </View>
    );
  if (state === 'done' || state === 'running') return null;
  return (
    <Text style={[styles.meta, { color: stateColor(state, c) }]}>
      {runText(state)}
    </Text>
  );
}

// Only commands and sub-agents can be stopped or moved to the background on their own.
const controllable = (tool: string) =>
  tool === 'Bash' || tool === 'Agent' || tool === 'Task';

export function StepActions(props: {
  id: string;
  tool: string;
  state: RunState;
  // Only the one there is room for beside a step.
  brief?: boolean;
  onStep: OnStep;
}) {
  const c = usePalette();
  if (!props.id || !controllable(props.tool) || !isLive(props.state))
    return null;
  const btn = (label: string, action: StepAction) => (
    <Pressable
      accessibilityRole="button"
      onPress={() => props.onStep(props.id, action)}
      hitSlop={{ top: 4, bottom: 4 }}
      style={({ pressed }) => [styles.sbtn, { opacity: pressed ? 0.5 : 1 }]}
    >
      <Text style={[styles.sbtnText, { color: c.text }]}>{label}</Text>
    </Pressable>
  );
  return (
    <View style={styles.acts}>
      {btn('终止', 'stop')}
      {props.state === 'running' &&
        !props.brief &&
        btn('转到后台', 'background')}
    </View>
  );
}

// Head is a row that folds and unfolds the content under it.
function Head(props: {
  open: boolean;
  canOpen: boolean;
  onToggle(): void;
  label: string;
  icon: IconName;
  // Said beside the label, in what room is left.
  about?: string;
  // The agent is at it now: the label changes colour as long as it is.
  working?: boolean;
  children?: ReactNode;
}) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityState={{ expanded: props.open }}
      disabled={!props.canOpen}
      onPress={props.onToggle}
      style={({ pressed }) => [styles.head, { opacity: pressed ? 0.5 : 1 }]}
    >
      {props.working ? (
        <Spinner />
      ) : (
        <Icon name={props.icon} size={17} color={c.textTertiary} />
      )}
      {props.working ? (
        <Working style={props.about ? styles.toolNameFit : styles.toolName}>
          {props.label}
        </Working>
      ) : (
        <Text
          numberOfLines={1}
          style={[
            props.about ? styles.toolNameFit : styles.toolName,
            { color: c.textSecondary },
          ]}
        >
          {props.label}
        </Text>
      )}
      {!!props.about && (
        <Text
          numberOfLines={1}
          style={[styles.toolName, { color: c.textTertiary }]}
        >
          {props.about}
        </Text>
      )}
      {props.children}
      {props.canOpen && (
        <Icon
          name={props.open ? 'chevron-down' : 'chevron'}
          size={16}
          color={c.textTertiary}
        />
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

const noRows: ReadonlySet<string> = new Set();

// StepsRow is the steps between two replies and the thinking around them. While the agent works its newest rows stay in
// sight under a line that sums the group up, and so do those the reader opened; once the turn is over only the line is
// left.
function StepsRow({
  group,
  ended,
  working,
  ctx,
}: {
  group: StepGroup;
  ended?: boolean;
  // The agent is at this very group.
  working: boolean;
  ctx: Ctx;
}) {
  const c = usePalette();
  const [held, setHeld] = useState(noRows);
  const [all, setAll] = useState(false);
  useLayoutEffect(() => {
    if (!ended) return;
    setHeld(noRows);
    setAll(false);
  }, [ended]);
  const { rows } = group;
  const near = (key: string) => !!ctx.recent?.has(key) || held.has(key);
  const lined = !ended && rows.some((r) => near(r.key));
  const waits = group.steps.some((s) => ctx.asking?.has(s.id));
  if (!lined && rows.length > 1)
    return <FoldedSteps group={group} ended={ended} ctx={ctx} />;
  const hold = (key: string) => (open: boolean) =>
    setHeld((h) => {
      const next = new Set(h);
      if (open) next.add(key);
      else next.delete(key);
      return next;
    });
  // A row alone stays where it is when the turn ends, so a thought being read stays open (decision 0131).
  const shown = lined && !all ? rows.filter((r) => near(r.key)) : rows;
  const hidden = lined ? rows.filter((r) => !near(r.key)).length : 0;
  return (
    <View style={styles.rows}>
      {lined && (
        <Head
          key="head"
          icon={groupIcon(group)}
          open={all}
          canOpen={hidden > 0}
          onToggle={() => setAll(!all)}
          label={stepsSummary(group.steps, rows.length - group.steps.length)}
          working={
            working &&
            !waits &&
            !group.steps.some((s) => isWaited(s.state, ctx.wait))
          }
        >
          {hidden > 0 && (
            <Text style={[styles.meta, { color: c.textTertiary }]}>
              {all ? '收起' : '展开'}前 {hidden} 步
            </Text>
          )}
        </Head>
      )}
      {shown.map((r) => (
        <View
          key={r.key}
          style={lined && [styles.lined, { borderLeftColor: c.separator }]}
        >
          {r.kind === 'think' ? (
            <ThinkRow
              key="row"
              block={r}
              lined={lined}
              onOpen={hold(r.key)}
              ctx={ctx}
            />
          ) : (
            <StepRow
              key="row"
              step={r}
              ended={ended}
              onOpen={hold(r.key)}
              ctx={ctx}
            />
          )}
        </View>
      ))}
    </View>
  );
}

// FoldedSteps is a whole group folded into one line.
function FoldedSteps({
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
  const live = steps.filter(
    (s) => isLive(s.state) && !ctx.asking?.has(s.id),
  ).length;
  const waited = steps.find((s) => isWaited(s.state, ctx.wait));
  const lone = loneStep(group);
  return (
    <View style={styles.tool}>
      <Head
        icon={groupIcon(group)}
        open={open}
        canOpen
        onToggle={() => setOpen(!open)}
        label={groupLine(group, ctx.workdir)}
        working={(live > 0 && !waited) || thinkingIn(group)}
      >
        {lone && (
          <>
            <Text style={[styles.meta, { color: c.textTertiary }]}>
              思考 {rows.length - 1} 次
            </Text>
            {lone.denied ? (
              <Text style={[styles.meta, { color: c.textError }]}>
                {lone.denied}
              </Text>
            ) : (
              <RunStatus state={lone.state} wait={ctx.wait} />
            )}
          </>
        )}
        {!lone && waited && <RunStatus state={waited.state} wait={ctx.wait} />}
        {!lone && live > 0 && !waited && (
          <Text style={[styles.meta, { color: c.textTertiary }]}>
            {live} 个运行中
          </Text>
        )}
      </Head>
      {open && (
        <View style={[styles.sub, { borderLeftColor: c.separator }]}>
          {rows.map((r) =>
            r.kind === 'think' ? (
              <ThinkRow key={r.key} block={r} ctx={ctx} />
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
  onOpen,
  ctx,
}: {
  step: Step;
  ended?: boolean;
  onOpen?(open: boolean): void;
  ctx: Ctx;
}) {
  const c = usePalette();
  const [open, setOpen] = useFold(ended);
  const user = step.tool === askTool || step.tool === planTool;
  const asking = !user && !!ctx.asking?.has(step.id);
  const live = isLive(step.state) && !asking;
  const diff = editDiff(step.tool, step.input);
  const added = diff?.filter((l) => l.sign === '+').length ?? 0;
  const removed = diff?.filter((l) => l.sign === '-').length ?? 0;
  const command = step.tool === 'Bash' ? String(step.input.command ?? '') : '';
  const out =
    step.result !== undefined ? tail(step.result || '（没有输出）') : null;
  // What runs can be moved to the background from inside.
  const canOpen =
    user ||
    diff !== null ||
    out !== null ||
    !!step.attachments?.length ||
    command.includes('\n') ||
    (live && step.state === 'running' && controllable(step.tool));
  return (
    <View style={styles.tool}>
      <Head
        open={open}
        canOpen={canOpen}
        onToggle={() => {
          setOpen(!open);
          onOpen?.(!open);
        }}
        icon={asking ? 'shield' : toolIcon(step.tool)}
        label={toolLabel(step.tool, step.input, ctx.workdir)}
        working={live && !user && !isWaited(step.state, ctx.wait)}
      >
        {user ? (
          <Text style={[styles.meta, { color: c.textTertiary }]}>
            {userStepStatus(step)}
          </Text>
        ) : asking ? (
          <Text style={[styles.meta, { color: c.textAwaiting }]}>等你批准</Text>
        ) : step.denied ? (
          <Text style={[styles.meta, { color: c.textError }]}>
            {step.denied}
          </Text>
        ) : diff ? (
          <Text style={styles.meta}>
            <Text style={{ color: c.textDone }}>+{added}</Text>{' '}
            <Text style={{ color: c.textError }}>−{removed}</Text>
          </Text>
        ) : (
          <>
            <RunStatus state={step.state} wait={ctx.wait} />
            {open && step.tool === 'Bash' && (
              <Pressable
                accessibilityRole="button"
                onPress={() => ctx.onOpenThought(step.key)}
                hitSlop={{ top: 4, bottom: 4 }}
                style={({ pressed }) => [
                  styles.sbtn,
                  { opacity: pressed ? 0.5 : 1 },
                ]}
              >
                <Text style={[styles.sbtnText, { color: c.text }]}>看详情</Text>
              </Pressable>
            )}
            {live && !open && (
              <StepActions
                id={step.id}
                tool={step.tool}
                state={step.state}
                brief
                onStep={ctx.onStep}
              />
            )}
          </>
        )}
      </Head>
      {live && open && (
        <StepActions
          id={step.id}
          tool={step.tool}
          state={step.state}
          onStep={ctx.onStep}
        />
      )}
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
      {open && !!step.attachments?.length && (
        <View style={styles.images}>
          <Attached list={step.attachments} />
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
                { color: step.isError ? c.textError : c.textSecondary },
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
      // Android drops the round corners of a view it first left out for having nothing to draw.
      collapsable={false}
      style={[
        styles.agent,
        card.key === ctx.agent && { backgroundColor: c.fill },
      ]}
    >
      <Head
        open={false}
        canOpen
        onToggle={() => ctx.onOpenAgent(card.key)}
        icon="bot"
        label={`子 agent${card.description ? ` · ${card.description}` : ''}`}
        working={isLive(card.state)}
      >
        <RunStatus state={card.state} />
        <Text style={[styles.meta, { color: c.textTertiary }]}>
          {card.steps} 步
        </Text>
        <StepActions
          id={card.id}
          tool={card.tool}
          state={card.state}
          brief
          onStep={ctx.onStep}
        />
      </Head>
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
        icon="terminal"
        label="初始化脚本"
        working={block.state === 'running'}
      >
        {block.state !== 'running' && (
          <Text
            style={[
              styles.meta,
              { color: failed ? c.textError : c.textTertiary },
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
              { color: failed ? c.textError : c.textSecondary },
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
  newLine: { flexDirection: 'row', alignItems: 'center', gap: space.md },
  rule: { flex: 1, height: StyleSheet.hairlineWidth },
  target: {
    margin: -space.sm,
    padding: space.sm,
    borderRadius: radius.control,
  },
  mine: { gap: space.sm },
  sent: { fontSize: 12, lineHeight: 16 },
  // What is quoted is in the same bubble, above the words about it.
  quoting: { gap: space.sm, paddingHorizontal: space.md },
  sentRow: {
    alignSelf: 'flex-end',
    flexDirection: 'row',
    alignItems: 'center',
    marginTop: -2,
    marginRight: -space.sm,
  },
  foot: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: space.lg,
    marginTop: -space.xs,
  },
  fork: { flexDirection: 'row', alignItems: 'center', gap: 5 },
  rewound: {
    flexDirection: 'row',
    justifyContent: 'center',
    alignItems: 'center',
    gap: space.sm,
  },
  images: { paddingBottom: space.sm },
  me: {
    alignSelf: 'flex-end',
    maxWidth: '84%',
    borderRadius: 20,
    borderBottomRightRadius: 6,
    paddingVertical: space.md,
    paddingHorizontal: space.lg,
    overflow: 'hidden',
  },
  say: { fontSize: 16, lineHeight: 26 },
  note: { fontSize: 13, lineHeight: 18, textAlign: 'center' },
  memory: { flexDirection: 'row', alignItems: 'flex-start', gap: space.sm },
  memoryWords: {
    flex: 1,
    minWidth: 0,
    flexDirection: 'row',
    flexWrap: 'wrap',
    alignItems: 'center',
    columnGap: space.sm,
  },
  memoryText: { fontSize: 15, lineHeight: 22 },
  memoryTitle: { flexShrink: 1, fontWeight: '500' },
  tool: { gap: space.xs },
  rows: {},
  lined: { marginLeft: space.sm, paddingLeft: 18, borderLeftWidth: 1.5 },
  // Takes back the gap between the blocks of a conversation.
  next: { marginTop: -space.md },
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 44,
  },
  toolName: { flex: 1, fontSize: 15, lineHeight: 21 },
  toolNameFit: { flexShrink: 0, fontSize: 15, lineHeight: 21 },
  meta: { fontSize: 13, lineHeight: 18 },
  acts: { flexDirection: 'row', gap: space.lg },
  waits: { flexDirection: 'row', alignItems: 'center', gap: 4 },
  sbtn: { minHeight: 36, justifyContent: 'center' },
  sbtnText: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
  sub: {
    marginLeft: space.sm,
    borderLeftWidth: 1.5,
    paddingLeft: 18,
  },
  thought: { flexGrow: 0 },
  agent: {
    marginHorizontal: -space.sm,
    paddingHorizontal: space.sm,
    borderRadius: radius.control,
  },
  box: {
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.control,
    paddingVertical: space.sm,
    marginBottom: space.sm,
    overflow: 'hidden',
  },
  pad: { padding: space.md, gap: space.sm },
  mono: {
    fontFamily: 'monospace',
    fontSize: 12,
    lineHeight: 20,
    paddingHorizontal: space.md,
  },
});

// MemoryLine is a change the agent made to its memory, in the conversation it made it in.
function MemoryLine(props: { note: MemoryNote; undone: boolean; ctx: Ctx }) {
  const { note, undone, ctx } = props;
  const c = usePalette();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  if (note.change === 'undone') return null;
  const undo = async () => {
    setBusy(true);
    const why = await ctx.memory!.undo(note);
    setBusy(false);
    setError(why ?? '');
  };
  return (
    <View accessibilityLabel="记忆" style={styles.memory}>
      <View style={{ paddingTop: 3 }}>
        <Icon name="bookmark" size={16} color={c.textTertiary} />
      </View>
      <View style={styles.memoryWords}>
        <Text style={[styles.memoryText, { color: c.textTertiary }]}>
          {memoryChangeText[note.change]}
        </Text>
        <Text
          numberOfLines={2}
          style={[
            styles.memoryText,
            styles.memoryTitle,
            { color: c.textSecondary },
          ]}
        >
          {note.title}
        </Text>
        {undone ? (
          <Text style={[styles.memoryText, { color: c.textTertiary }]}>
            已撤销
          </Text>
        ) : (
          ctx.memory && (
            <Pressable
              accessibilityRole="button"
              accessibilityLabel={`撤销，${note.title}`}
              accessibilityState={{ disabled: busy }}
              disabled={busy}
              hitSlop={12}
              onPress={() => void undo()}
            >
              <Text style={[styles.sbtnText, { color: c.text }]}>撤销</Text>
            </Pressable>
          )
        )}
        {!!error && (
          <Text
            accessibilityRole="alert"
            style={[styles.memoryText, { color: c.textError }]}
          >
            {error}
          </Text>
        )}
      </View>
    </View>
  );
}
