import { type Boss, bossy } from '../../shared/bosses';
import {
  agreeText,
  declineText,
  inMarkdown,
  isHubTool,
} from '../../shared/hub';
import { letterOf } from '../../shared/bosspage';
import { GO_ON, halted, limitsOn } from '../../shared/sources';
import {
  cutShort,
  type Foot,
  replyTurns,
  type SaidFor,
} from '../../shared/bossreply';
import {
  foldProgress,
  goesFurther,
  hiddenIn,
  lineOpen,
  listed,
  type Mark,
  noneOpened,
  openAt,
  openReply,
  type Opened,
  toggleEarlier,
  toggleLine,
  toggleTurn,
  withoutPassed,
} from '../../shared/progress';
import { Progress } from './Progress';
import { BossFoot, BossReply, type Speaker } from './BossReply';
import { Face } from './Face';
import { type HereWork, talkHint, workReadOnly } from '../../shared/workview';
import {
  HeldDock,
  InWork,
  WaitsForFolder,
  workCall,
  WorkHead,
  WorkMade,
  workMenu,
  WorkPanel,
  Works,
} from './Works';
import {
  Answer,
  Aside,
  BossHead,
  CleanedLine,
  bossHint,
  FromOthers,
  Handed,
  OtherTasks,
} from './Bosses';
import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import {
  askTool,
  directMessage,
  enterPlanTool,
  planTool,
  reviseMessage,
  skipMessage,
  userStepStatus,
} from '../../shared/ask';
import { chatReadOnly, chatReadOnlyNote } from '../../shared/chat';
import { modelChoices as listModels, modelsOf } from '../../shared/agentchoice';
import type { AgentHost } from '../../shared/agentchoice';
import {
  type ModelPick,
  type PickPlace,
  pickLabel,
  takesEffort,
  taskPick,
} from '../../shared/agentpick';
import {
  lastSwitch,
  others as otherAgents,
  speakers,
  type Switched,
  wayTo,
} from '../../shared/agentswitch';
import {
  agentName,
  agentShort,
  baseName,
  clockTime,
  duration,
  fullTime,
  modeName,
} from '../../shared/format';
import {
  agentRecentRows,
  agentStepsEnded,
  endedSteps,
  recentRows,
  type TurnEnd,
  turnEnds,
  turnTimes,
} from '../../shared/turns';
import { AskCard, AskStepBody } from './AskCard';
import { BackgroundBar } from './BackgroundBar';
import { CutOffDock } from './CutOff';
import { ContextMeter } from './ContextMeter';
import {
  AttachmentLightbox,
  fetchAttachment,
  DraftStrip,
  MessageAttachments,
  useDraftAttachments,
} from './AttachmentViews';
import {
  canSendMessage,
  type DraftAttachment,
  hasUploading,
  readyAttachmentIds,
  MAX_ATTACHMENTS,
  ownFiles,
} from '../../shared/attachments';
import { EnvOnCard, EnvRequestCard } from './EnvVars';
import { MemoryLine } from './Memory';
import { asksForEnvVar } from '../../shared/envvars';
import { passedOver, type Thing } from '../../shared/board';
import { Answered, Asks } from './Consent';
import { useDraft } from './drafts';
import { EnterPlanCard } from './EnterPlanCard';
import { Icon, type IconName } from './Icon';
import { NewProjectPlan } from './NewProjectPlan';
import { AsksBelow, useAsksBelow } from './asksbelow';
import { atBottom, useFollow } from './follow';
import { jumpTarget } from '../../shared/search';
import { blockEl, showBlock, topOf } from './locate';
import type { Spot } from '../../shared/spot';
import { backTo, spotOf } from './spot';
import {
  firstUnseen,
  lineAt,
  readOn,
  unseenIndex,
  watched,
} from '../../shared/unseen';
import { Markdown, MdImages, MdLinks } from './Markdown';
import {
  cachedLoader,
  fileGeneration,
  imageLoader,
} from '../../shared/mdimage';
import { Menu } from './Menu';
import { joinMessage, messageProblem, splitMessage } from '../../shared/pasted';
import { existsLoader } from '../../shared/pathlinks';
import { isLocalUrl } from '../../shared/localpage';
import { openHere } from './panels/remotepage';
import { isWeb } from './platform';
import type { Reveal } from '../../shared/files';
import { agentList, currentStep, findAgent } from './panels/agents';
import { backgroundList } from '../../shared/background';
import {
  type DetailItem,
  detailName,
  detailOf,
  findDetail,
} from '../../shared/detail';
import { SidePanels } from './panels/SidePanels';
import type { About } from '../../shared/bosspanel';
import type { BossRow } from '../../shared/bosswork';
import {
  ONLY_NAMES,
  onlyNames,
  rowOf,
  workAt,
  workNow,
  workQuote,
} from '../../shared/workquote';
import { bossCall, BossPanel, type BossSide } from './panels/BossPanel';
import { type Panels, togglePanels } from './panels/state';
import { useOpenBeside, usePanels } from './panels/usePanels';
import { PickMenu, type PickItem } from './PickMenu';
import { AgentModelPicker } from './AgentModelPicker';
import { HandoverDialog, SwitchedLine } from './switched';
import { HaltedDock, NotGiven } from './BossModels';
import { PlanCard, PlanStepBody } from './PlanCard';
import { PastedCards, PastedStrip, typed, usePastes } from './Pasted';
import { clearSent, composerMode, QueueList } from './Queue';
import {
  QuoteCards,
  QuotedText,
  QuoteStrip,
  sealed,
  SelectionBar,
} from './Quotes';
import { agentCalled } from '../../shared/quotepick';
import { fileOf, wholeOf, wholeProblem } from '../../shared/wholechat';
import { type ChatsToQuote, QuotePicker } from './QuotePicker';
import { quotableBlocks, useQuoting } from './quoting';
import {
  filesOf,
  type Quote,
  quoteFrom,
  quoteText,
  thingQuote,
} from '../../shared/quote';
import { isWaited, waitNow } from '../../shared/waits';
import { RunStatus } from './RunStatus';
import { StepWait } from './Waits';
import { breakLine, enterDoes, sendHint, SendKeys } from './sendkey';
import { carried, commanded, type PanelCommand } from './panels/command';
import { tightHead } from './sidewidth';
import { useSideWidth } from './SideHandle';
import { MentionMenu, useMention } from './MentionMenu';
import { ProjectMenu } from './ProjectMenu';
import { SaidWords, Tagged } from './Tagged';
import {
  asOfNow,
  inSentence,
  labelsOf,
  type Offer,
} from '../../shared/projectref';
import { SlashMenu, useSlash } from './SlashMenu';
import { type TaskAction, taskMenu } from './taskmenu';
import { TitleEditor } from './TitleEditor';
import { Took } from './Took';
import { newId } from './uuid';
import { useShown } from './useshown';
import { useTaskGit, Workplace } from './Workplace';
import { ForkDialog } from './ForkDialog';
import { EditMessage } from './EditMessage';
import { RewindDialog, type RewindKind } from './RewindDialog';
import {
  hiddenSeqs,
  retryFrom,
  rewindTargets,
  visibleEvents,
} from '../../shared/rewind';
import { reviewFiles } from '../../shared/review';
import { type EarlierFeed, type TaskHistory, useEarlierFeed } from './history';
import {
  type AgentCard,
  awaitingReply,
  type Block,
  conversation,
  type DeviceTask,
  isLive,
  type InitBlock,
  initPending,
  pendingRequests,
  permissionTitle,
  riftApiTool,
  queueOf,
  withCarried,
  relative,
  requestDetail,
  retryNotice,
  type RunState,
  runText,
  type Step,
  groupLine,
  loneStep,
  rowState,
  stepsSummary,
  thoughtLine,
  type StepGroup,
  thinkingIn,
  type ThinkBlock,
  toolLabel,
} from '../../shared/state';
import type {
  Category,
  AgentKind,
  AgentPrefs,
  Answers,
  AttachmentRef,
  Event,
  ForkWorktree,
  Info,
  PermissionMode,
  ProvidersView,
  SendMode,
  Task,
  Todo,
} from '../../shared/types';

const modeIcon = {
  ask: 'shield-ask',
  auto: 'shield-check',
  all: 'shield-open',
} as const;

const toolIcon = (tool: string): IconName =>
  tool === 'Bash'
    ? 'terminal'
    : ['Edit', 'MultiEdit', 'Write', 'NotebookEdit'].includes(tool)
      ? 'pen'
      : ['Glob', 'Grep'].includes(tool)
        ? 'search'
        : ['WebFetch', 'WebSearch'].includes(tool)
          ? 'globe'
          : ['Read', 'NotebookRead', 'LS'].includes(tool)
            ? 'file'
            : 'tool';

export type StepAction = 'stop' | 'background';
// Left out where a task can only be read.
type OnStep = ((id: string, action: StepAction) => void) | undefined;

// StepMedia lets steps anywhere in a task, sub-agents included, show the images a tool returned.
export const StepMedia = createContext<{
  device: string;
  taskId: string;
  onOpen: (att: AttachmentRef) => void;
} | null>(null);

// Detail opens a step or thought in the right sidebar; on marks the one shown there now.
const Detail = createContext<{
  on: (key: string) => boolean;
  show: (item: DetailItem) => void;
} | null>(null);

// DetailButton is the hover-only "在右侧栏看详情" at the end of a step, thought or sub-agent row.
function DetailButton(props: { on: boolean; onClick: () => void }) {
  return (
    <button
      className={`topen${props.on ? ' on' : ''}`}
      aria-label="查看详情"
      aria-pressed={props.on}
      onClick={(e) => {
        // It sits inside a <summary> or a clickable row; a click must not fold or open that.
        e.preventDefault();
        e.stopPropagation();
        props.onClick();
      }}
    >
      <Icon name="panel" />
      <span className="tip">在右侧栏看详情</span>
    </button>
  );
}

function ItemDetailButton({ item }: { item: DetailItem }) {
  const d = useContext(Detail);
  if (!d || !detailOf(item)) return null;
  return <DetailButton on={d.on(item.key)} onClick={() => d.show(item)} />;
}

// An image the agent delivered is known only by its id until riftd sends it.
const deliveredImage = (id: string, alt: string): AttachmentRef => ({
  id,
  name: alt || '图片',
  mime: '',
  size: 0,
  kind: 'image',
});

// useTaskImages loads what a conversation shows: images of the project and those its agent delivered.
export function useTaskImages(
  task: DeviceTask,
  events: Event[],
  onOpen: (att: AttachmentRef) => void,
) {
  const loaders = useMemo(
    () => ({
      loader: imageLoader((rel) =>
        window.rift.readFile(task.device, task.id, rel),
      ),
      attachments: cachedLoader((aid) =>
        fetchAttachment(task.device, task.id, deliveredImage(aid, '')).then(
          (r) => {
            if (r.error) throw new Error(r.error);
            return r.data?.kind === 'image' ? r.data.src : null;
          },
        ),
      ),
    }),
    [task.device, task.id],
  );
  const gen = useMemo(() => fileGeneration(events), [events]);
  return useMemo(
    () => ({
      workdir: task.workdir,
      ...loaders,
      gen,
      openAttachment: (aid: string, alt: string) =>
        onOpen(deliveredImage(aid, alt)),
    }),
    [task.workdir, loaders, gen, onOpen],
  );
}

// Only commands and sub-agents can be stopped or moved to the background on their own.
const controllable = (tool: string) =>
  tool === 'Bash' || tool === 'Agent' || tool === 'Task';

// StepActions are the stop and background buttons of a running command or sub-agent.
function StepActions(props: {
  id: string;
  tool: string;
  state: RunState;
  onStep: OnStep;
}) {
  const { onStep } = props;
  if (!onStep || !props.id || !controllable(props.tool) || !isLive(props.state))
    return null;
  const act = (action: StepAction) => (e: React.MouseEvent) => {
    // The buttons sit inside a <summary>; a click must not fold the row.
    e.preventDefault();
    e.stopPropagation();
    onStep(props.id, action);
  };
  return (
    <span className="step-acts">
      <button className="iact" aria-label="终止" onClick={act('stop')}>
        <Icon name="square" />
        <span className="tip">终止</span>
      </button>
      {props.state === 'running' && (
        <button
          className="iact"
          aria-label="转到后台"
          onClick={act('background')}
        >
          <Icon name="layers-down" />
          <span className="tip">转到后台</span>
        </button>
      )}
    </span>
  );
}

// useFoldOnEnd closes a <details> once the turn or sub-agent behind its steps is over; what the
// reader opens after that stays open.
function useFoldOnEnd(ended?: boolean) {
  const ref = useRef<HTMLDetailsElement>(null);
  useLayoutEffect(() => {
    if (ended) ref.current?.removeAttribute('open');
  }, [ended]);
  return ref;
}

function StepRow({
  step,
  ended,
  lined,
  onOpen,
  workdir,
  onStep,
}: {
  step: Step;
  ended?: boolean;
  // lined rows have a circle in front that says they are over.
  lined?: boolean;
  onOpen?: (open: boolean) => void;
  workdir: string;
  onStep: OnStep;
}) {
  const ref = useFoldOnEnd(ended);
  const media = useContext(StepMedia);
  const command = step.tool === 'Bash' ? String(step.input.command ?? '') : '';
  const waits = isWaited(step.state, useContext(StepWait));
  if (step.tool === askTool || step.tool === planTool)
    return (
      <details className="tool" ref={ref}>
        <summary>
          <Icon name="tool" />
          <span className="n grow">
            {toolLabel(step.tool, step.input, workdir)}
          </span>
          <span className="st">{userStepStatus(step)}</span>
          <Icon name="chevron" />
        </summary>
        {step.tool === askTool ? (
          <AskStepBody step={step} />
        ) : (
          <PlanStepBody step={step} />
        )}
      </details>
    );
  return (
    <details
      className="tool"
      ref={ref}
      onToggle={(e) => onOpen?.(e.currentTarget.open)}
    >
      <summary>
        <Icon name={toolIcon(step.tool)} />
        <span
          className={`n grow${lined && isLive(step.state) && !waits ? ' on' : ''}`}
        >
          {toolLabel(step.tool, step.input, workdir)}
        </span>
        {step.denied ? (
          <span className="denied" title={step.denied}>
            {step.denied}
          </span>
        ) : (
          !(lined && step.state === 'done') && <RunStatus state={step.state} />
        )}
        <StepActions
          id={step.id}
          tool={step.tool}
          state={step.state}
          onStep={onStep}
        />
        <ItemDetailButton item={step} />
        <Icon name="chevron" />
      </summary>
      {command && <pre className="full">{command}</pre>}
      {!!step.attachments?.length && media && (
        <div className="step-imgs">
          <MessageAttachments
            device={media.device}
            taskId={media.taskId}
            attachments={step.attachments}
            onOpen={media.onOpen}
          />
        </div>
      )}
      {step.result !== undefined && (
        <pre className={step.isError ? 'err' : ''}>
          {step.result || '（没有输出）'}
        </pre>
      )}
    </details>
  );
}

// StepDot is the circle in front of a step in sight while the agent works: a turning ring until it is over, then solid.
function StepDot({ state }: { state: ReturnType<typeof rowState> | 'waits' }) {
  return (
    <span
      className={`sdot ${state}`}
      {...(state === 'over'
        ? { role: 'img', 'aria-label': '已完成' }
        : { 'aria-hidden': true })}
    />
  );
}

const noRows: ReadonlySet<string> = new Set();

// StepsRow is the steps between two replies and the thinking around them. While the agent works its newest rows stay in
// sight under a line that sums the group up, and so do those the reader opened; once the turn is over only the line is
// left.
function StepsRow({
  group,
  ended,
  recent,
  working,
  workdir,
  onStep,
}: {
  group: StepGroup;
  ended?: boolean;
  recent?: ReadonlySet<string>;
  // The agent is at this very group.
  working: boolean;
  workdir: string;
  onStep: OnStep;
}) {
  const [held, setHeld] = useState(noRows);
  const [all, setAll] = useState(false);
  const wait = useContext(StepWait);
  const waits = (r: StepGroup['rows'][number]) =>
    r.kind !== 'think' && isWaited(r.state, wait);
  useLayoutEffect(() => {
    if (!ended) return;
    setHeld(noRows);
    setAll(false);
  }, [ended]);
  const { rows } = group;
  const near = (key: string) => !!recent?.has(key) || held.has(key);
  const lined = !ended && rows.some((r) => near(r.key));
  if (!lined && rows.length > 1)
    return (
      <FoldedSteps
        group={group}
        ended={ended}
        workdir={workdir}
        onStep={onStep}
      />
    );
  const hold = (key: string) => (open: boolean) =>
    setHeld((h) => {
      if (h.has(key) === open) return h;
      const next = new Set(h);
      if (open) next.add(key);
      else next.delete(key);
      return next;
    });
  // A row alone stays where it is when the turn ends, so a thought being read stays open (decision 0131).
  const shown = lined && !all ? rows.filter((r) => near(r.key)) : rows;
  const hidden = lined ? rows.filter((r) => !near(r.key)).length : 0;
  return (
    <div className="step-rows" data-key={group.key}>
      {lined && (
        <button
          key="head"
          type="button"
          className="tl-head"
          aria-expanded={hidden ? all : undefined}
          disabled={!hidden}
          onClick={() => setAll(!all)}
        >
          <Icon name={groupIcon(group)} />
          <span
            className={`n grow${working && !group.rows.some(waits) ? ' on' : ''}`}
          >
            {stepsSummary(group.steps, rows.length - group.steps.length)}
          </span>
          {hidden > 0 && (
            <>
              <span className="cnt tnum">
                {all ? '收起' : '展开'}前 {hidden} 步
              </span>
              <Icon name="chevron" />
            </>
          )}
        </button>
      )}
      {shown.map((r) => (
        <div
          key={r.key}
          className={lined ? `tl-row ${rowState(r)}` : undefined}
        >
          {lined && <StepDot state={waits(r) ? 'waits' : rowState(r)} />}
          {r.kind === 'think' ? (
            <ThinkRow key="row" block={r} lined={lined} onOpen={hold(r.key)} />
          ) : (
            <StepRow
              key="row"
              step={r}
              ended={ended}
              lined={lined}
              onOpen={hold(r.key)}
              workdir={workdir}
              onStep={onStep}
            />
          )}
        </div>
      ))}
    </div>
  );
}

function groupIcon({ steps }: StepGroup): IconName {
  if (!steps.length) return 'brain';
  return new Set(steps.map((s) => s.tool)).size === 1
    ? toolIcon(steps[0].tool)
    : 'tool';
}

// FoldedSteps is a whole group folded into one line.
function FoldedSteps({
  group,
  ended,
  workdir,
  onStep,
}: {
  group: StepGroup;
  ended?: boolean;
  workdir: string;
  onStep: OnStep;
}) {
  const ref = useFoldOnEnd(ended);
  const { steps, rows } = group;
  const live = steps.filter((s) => isLive(s.state)).length;
  const wait = useContext(StepWait);
  const waits = steps.some((s) => isWaited(s.state, wait));
  const lone = loneStep(group);
  return (
    <details className="tool tool-group" ref={ref} data-key={group.key}>
      <summary>
        <Icon name={thinkingIn(group) ? 'brain' : groupIcon(group)} />
        <span className={`n grow${thinkingIn(group) ? ' on' : ''}`}>
          {groupLine(group, workdir)}
        </span>
        {lone && (
          <>
            <span className="cnt tnum">思考 {rows.length - 1} 次</span>
            {lone.denied ? (
              <span className="denied" title={lone.denied}>
                {lone.denied}
              </span>
            ) : (
              <RunStatus state={lone.state} />
            )}
          </>
        )}
        {!lone && waits && (
          <RunStatus state={wait?.background ? 'background' : 'running'} />
        )}
        {!lone && live > 0 && !waits && (
          <>
            <span className="cnt tnum">{live} 个运行中</span>
            <span className="spin" aria-label="进行中" />
          </>
        )}
        <Icon name="chevron" />
      </summary>
      <div className="sub">
        {rows.map((r) =>
          r.kind === 'think' ? (
            <ThinkRow key={r.key} block={r} />
          ) : (
            <StepRow
              key={r.key}
              step={r}
              ended={ended}
              workdir={workdir}
              onStep={onStep}
            />
          ),
        )}
      </div>
    </details>
  );
}

// AgentRow is a sub-agent call; clicking it opens the sub-agent's conversation in the sub-agent panel.
function AgentRow({
  card,
  onOpen,
  onStep,
}: {
  card: AgentCard;
  onOpen: (key: string) => void;
  onStep: OnStep;
}) {
  const d = useContext(Detail);
  return (
    <div className="agent" data-key={card.key}>
      <button className="open" onClick={() => onOpen(card.key)}>
        <Icon name="tool" />
        <span className="n grow">
          子 agent{card.description ? ` · ${card.description}` : ''}
        </span>
        <span className="st tnum">
          {runText(card.state)} · {card.steps} 步
        </span>
        {isLive(card.state) && <span className="spin" />}
        <Icon name="chevron" />
      </button>
      <StepActions
        id={card.id}
        tool={card.tool}
        state={card.state}
        onStep={onStep}
      />
      {d && (
        <DetailButton on={d.on(card.key)} onClick={() => onOpen(card.key)} />
      )}
    </div>
  );
}

// ThinkRow is one stretch of thinking, folded to one line; it opens to a few lines of it, which follow the newest words
// while the agent is still thinking. All of a long one is in the right sidebar only (decision 0146).
function ThinkRow({
  block,
  lined,
  onOpen,
}: {
  block: ThinkBlock;
  lined?: boolean;
  onOpen?: (open: boolean) => void;
}) {
  const [open, setOpen] = useState(false);
  // Opened while the agent thought, it stays at the end it was read at.
  const [atEnd, setAtEnd] = useState(false);
  const [long, setLong] = useState(false);
  const detail = useContext(Detail);
  const toggle = () => {
    setOpen(!open);
    setAtEnd(block.streaming);
    setLong(false);
    onOpen?.(!open);
  };
  const textRef = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = textRef.current;
    if (!el) return;
    if (atEnd) el.scrollTop = el.scrollHeight;
    setLong(el.scrollHeight > el.clientHeight + 1);
  }, [block.text, atEnd, open]);
  return (
    <div className={`tb${open ? ' open' : ''}`} data-key={block.key}>
      <div
        className={`think${block.streaming ? ' on' : ''}`}
        role="button"
        tabIndex={0}
        aria-expanded={open}
        onClick={toggle}
        onKeyDown={(e) => {
          if (e.key !== 'Enter' && e.key !== ' ') return;
          e.preventDefault();
          toggle();
        }}
      >
        <Icon name="brain" />
        <span className="n">{block.streaming ? '思考中' : '思考过程'}</span>
        <span className="pv grow">
          {lined && !open && block.text && `· ${thoughtLine(block.text)}`}
        </span>
        {open && long && detail && (
          <button
            className="twhole"
            onClick={(e) => {
              e.stopPropagation();
              detail.show(block);
            }}
            onKeyDown={(e) => e.stopPropagation()}
          >
            看全文
          </button>
        )}
        <ItemDetailButton item={block} />
        <Icon name="chevron" />
      </div>
      {open && (
        <div
          ref={textRef}
          className={`thought${long ? (atEnd ? ' tail' : ' start') : ''}`}
          aria-label="思考过程"
        >
          {block.text}
        </div>
      )}
    </div>
  );
}

// Thinking is the last line of a feed while the agent works on its answer and nothing else shows it.
export function Thinking() {
  return (
    <div className="tl-row live">
      <StepDot state="live" />
      <div className="think on" role="status">
        <Icon name="brain" />
        <span className="n">思考中</span>
      </div>
    </div>
  );
}

// DetailView is the right sidebar's detail slot: a command or one stretch of thinking.
function DetailView(props: {
  item: DetailItem | null;
  workdir: string;
  onStep: OnStep;
}) {
  const { item } = props;
  const bodyRef = useRef<HTMLDivElement>(null);
  useFollow(bodyRef, item?.kind === 'think' ? item.text : item, item?.key);
  // One that is over is read from its beginning.
  const over = item?.kind === 'think' && !item.streaming;
  const opened = useRef<string>(undefined);
  useLayoutEffect(() => {
    if (opened.current === item?.key) return;
    opened.current = item?.key;
    if (over) bodyRef.current?.scrollTo({ top: 0, behavior: 'instant' });
  }, [item?.key, over]);
  if (!item)
    return (
      <div className="insp-empty">在对话里点步骤右边的按钮，在这里看详情</div>
    );
  if (item.kind === 'think')
    return (
      <>
        <div className="adhead">
          <Icon name="brain" />
          <span className="dtitle grow">思考过程</span>
          <span className="dstate">{item.streaming ? '思考中' : '已结束'}</span>
        </div>
        <div className="dbody" ref={bodyRef}>
          <div className="dthought">{item.text}</div>
        </div>
      </>
    );
  const command = String(item.input.command ?? '');
  return (
    <>
      <div className="adhead">
        <Icon name="terminal" />
        <span className="dtitle grow">
          {toolLabel(item.tool, item.input, props.workdir)}
        </span>
        <span className="dstate tnum">
          <RunStatus state={item.state} />
        </span>
        <StepActions
          id={item.id}
          tool={item.tool}
          state={item.state}
          onStep={props.onStep}
        />
      </div>
      <div className="dbody" ref={bodyRef}>
        <div className="dsec">命令</div>
        <pre className="dcmd">{command}</pre>
        <div className="dmeta">
          <span>工作目录 {props.workdir}</span>
        </div>
        <div className="dsec">输出</div>
        <pre className={`dout${item.isError ? ' err' : ''}`}>
          {item.result !== undefined
            ? item.result || '（没有输出）'
            : item.denied
              ? item.denied
              : '命令结束后显示输出'}
        </pre>
      </div>
    </>
  );
}

const initState = (b: InitBlock) =>
  b.state === 'running'
    ? ''
    : b.state === 'done'
      ? '已完成'
      : b.state === 'stopped'
        ? '已中断'
        : b.error || '初始化脚本失败';

// InitRow is the project's init script run before the first message; open while running or failed.
function InitRow({ block }: { block: InitBlock }) {
  const [open, setOpen] = useState<boolean | null>(null);
  const shown = open ?? (block.state === 'running' || block.state === 'failed');
  return (
    <details className="tool" open={shown} aria-label="初始化脚本">
      <summary
        onClick={(e) => {
          e.preventDefault();
          setOpen(!shown);
        }}
      >
        <Icon name="terminal" />
        <span className="n grow">初始化脚本</span>
        {block.state === 'running' ? (
          <span className="spin" aria-label="进行中" />
        ) : (
          <span className={block.state === 'failed' ? 'denied' : 'cnt'}>
            {initState(block)}
          </span>
        )}
        <Icon name="chevron" />
      </summary>
      <pre
        className={`init-out${block.state === 'failed' ? ' err' : ''}`}
        aria-label="初始化脚本输出"
      >
        {block.output || (block.state === 'running' ? '' : '（没有输出）')}
      </pre>
    </details>
  );
}

type BlocksProps = {
  items: Block[];
  workdir: string;
  device?: string;
  taskId?: string;
  onOpenAttachment?: (att: AttachmentRef) => void;
  onOpen: (key: string) => void;
  onStep: OnStep;
  // Only the main conversation passes these: when each message was sent and where each turn ended.
  times?: Map<string, string>;
  ends?: Map<string, TurnEnd>;
  // Groups of steps whose turn or sub-agent is over, so that what the reader opened in them folds.
  ended?: Set<string>;
  // Steps and thoughts to keep in sight while the agent works.
  recent?: ReadonlySet<string>;
  // onFork offers a fork at each turn end; forkBlocked says why the whole task cannot fork.
  onFork?: (seq: number) => void;
  forkBlocked?: string;
  // onRewind offers going back to each message in rewindable; rewindBlocked says why the task cannot now.
  onRewind?: (seq: number) => void;
  rewindable?: ReadonlySet<string>;
  rewindBlocked?: string;
  // onEdit offers changing such a message and sending it again; editor stands in for the one being changed.
  onEdit?: (seq: number) => void;
  editor?: { seq: number; el: ReactNode };
  // hidden are the events rewinds went back on, here only because they are shown: no fork or rewind from them.
  hidden?: ReadonlySet<number>;
  // shown are the rewinds whose turns are on view; onToggleRewound shows or folds them again.
  shown?: ReadonlySet<number>;
  onToggleRewound?: (seq: number) => void;
  // onLegacyMemory opens the import of what Claude Code remembered before.
  onLegacyMemory?: () => void;
  // quoting offers to quote each message and answer, and leads from a quote to where it was said.
  quoting?: {
    // Whether a turn, by the event that ended it, has an answer; loading is one whose answer is being loaded.
    has: (endSeq: number) => boolean;
    loading: number | null;
    turn: (endSeq: number) => void;
    block: (key: string, part?: string) => void;
    open: (q: Quote, from: number) => void;
  };
  // opened are the lines of progress the reader opened, and the turns in them.
  opened?: Opened;
  onOpened?: (o: Opened) => void;
  // boss is the one who answers here, when it is a boss.
  boss?: Speaker;
  // The block that what is new to the reader starts with, by its key.
  newFrom?: string;
  // who names the agent that answered a turn, by the event that ended it, where more than one has.
  who?: (endSeq: number) => string;
  // forkFrom is where the turns begin that can be forked: another agent had those before.
  forkFrom?: number;
  // onHandover shows what an agent was told when it went on.
  onHandover?: (of: Switched) => void;
  // failed is the error the task stopped at, and has another agent go on.
  failed?: { key: string; name: string; onSwitch: () => void };
};

export function Blocks(props: BlocksProps) {
  const now = new Date();
  const { items, ends, boss } = props;
  const speaks = !!boss;
  const replies = useMemo(
    () => (speaks ? replyTurns(items, ends ?? new Map()) : undefined),
    [speaks, items, ends],
  );
  const opened = props.opened ?? noneOpened;
  return props.items.map((b) => {
    if (b.kind === 'progress')
      return (
        <Progress
          key={b.key}
          block={b}
          device={props.device ?? ''}
          now={now}
          open={lineOpen(opened, b)}
          onToggle={() => props.onOpened?.(toggleLine(opened, b))}
          list={listed(opened, b, now)}
          onEarlier={() => props.onOpened?.(toggleEarlier(opened, b))}
          whole={opened.turns}
          onWhole={(seq) => props.onOpened?.(toggleTurn(opened, seq))}
          all={(t) => <Blocks {...props} items={t.items} />}
        />
      );
    const block = (
      <BlockView
        key={b.key}
        b={b}
        newest={props.items[props.items.length - 1]}
        now={now}
        heads={replies?.heads}
        asks={replies?.asks.get(b.key)}
        mark={replies?.marks.get(b.key)}
        onRest={
          replies?.marks.has(b.key) &&
          props.onOpened &&
          !opened.replies.has(b.key)
            ? () => props.onOpened?.(openReply(opened, b.key))
            : undefined
        }
        {...props}
      />
    );
    const end = props.ends?.get(b.key);
    const starts = b.key === props.newFrom;
    if (!end && !starts) return block;
    return [
      starts && <NewLine key="new" />,
      block,
      end && (
        <TurnFooter
          key={`end:${b.key}`}
          end={end}
          now={now}
          who={props.who?.(end.endSeq)}
          onFork={end.endSeq < (props.forkFrom ?? 0) ? undefined : props.onFork}
          forkBlocked={
            props.hidden?.has(end.endSeq)
              ? '这一轮已经回退掉了，不能从这里分叉'
              : props.forkBlocked
          }
          quoting={props.quoting}
          boss={replies?.feet.get(end.endSeq)}
          device={props.device}
        />
      ),
    ];
  });
}

// NewLine stands above what is new to the reader.
function NewLine() {
  const says = '以下是新消息';
  return (
    <div className="newline" role="separator" aria-label={says}>
      {says}
    </div>
  );
}

// TurnFooter closes a turn with when it ended, how long it ran and, for a finished turn, a way to fork from it.
function TurnFooter({
  end,
  now,
  who,
  onFork,
  forkBlocked,
  quoting,
  boss,
  device,
}: {
  end: TurnEnd;
  now: Date;
  who?: string;
  onFork?: (seq: number) => void;
  forkBlocked?: string;
  quoting?: BlocksProps['quoting'];
  boss?: Foot;
  device?: string;
}) {
  const at = clockTime(end.end, now);
  const fork = onFork && end.fork;
  const quotes = quoting?.has(end.endSeq);
  if (!at && end.ms === undefined && !fork && !quotes) return null;
  const blocked =
    forkBlocked ??
    (fork && !fork.ok ? '这一轮早于分叉功能，不能从这里分叉' : undefined);
  return (
    <div className={`turn-end${boss ? ' boss' : ''}`}>
      <span title={fullTime(end.end)}>
        {at}
        {at && end.ms !== undefined && ' · '}
        {end.ms !== undefined && `用时 ${duration(end.ms)}`}
        {who && ` · ${who}`}
      </span>
      {boss && (
        <BossFoot
          foot={boss}
          device={device ?? ''}
          quote={
            quotes
              ? {
                  busy: quoting!.loading !== null,
                  go: () => quoting!.turn(end.endSeq),
                }
              : undefined
          }
        />
      )}
      {quotes && !boss && (
        <QuoteButton
          label="引用这次回复"
          disabled={quoting!.loading !== null}
          onClick={() => quoting!.turn(end.endSeq)}
        />
      )}
      {fork && (
        <button
          className="turn-fork"
          aria-label="从这一轮分叉"
          title={blocked ?? '从这一轮分叉出一个新任务'}
          disabled={blocked !== undefined}
          onClick={() => onFork(fork.seq)}
        >
          <Icon name="fork" size={12} />
          分叉
        </button>
      )}
    </div>
  );
}

// QuoteButton quotes all of a message, from the line that says when it was.
export function QuoteButton(props: {
  label: string;
  disabled?: boolean;
  onClick: () => void;
}) {
  return (
    <button
      className="q-act"
      aria-label={props.label}
      title={props.label}
      disabled={props.disabled}
      onClick={props.onClick}
    >
      <Icon name="quote" size={13} />
    </button>
  );
}

// Elapsed counts up from since, once a second, while a turn runs.
function Elapsed({ since }: { since: string }) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, []);
  const ms = now - Date.parse(since);
  if (Number.isNaN(ms)) return null;
  return <span className="elapsed">已运行 {duration(ms)}</span>;
}

function BlockView({
  b,
  now,
  workdir,
  device,
  taskId,
  onOpenAttachment,
  onOpen,
  onStep,
  times,
  ended,
  recent,
  newest,
  onRewind,
  rewindable,
  rewindBlocked,
  onEdit,
  editor,
  hidden,
  shown,
  onToggleRewound,
  onLegacyMemory,
  quoting,
  boss,
  heads,
  asks,
  mark,
  onRest,
  onHandover,
  failed,
}: BlocksProps & {
  b: Block;
  newest?: Block;
  now: Date;
  // The replies of a boss that its face stands above.
  heads?: ReadonlySet<string>;
  // What the user had asked for that a reply is about.
  asks?: SaidFor;
  // Why the user hears of a reply that nobody asked for.
  mark?: Mark;
  onRest?: () => void;
}) {
  switch (b.kind) {
    case 'user': {
      if (b.from)
        return (
          <FromOthers
            key={b.key}
            k={b.key}
            from={b.from}
            text={b.text}
            device={device ?? ''}
            onQuote={quoting && (() => quoting.block(b.key))}
          />
        );
      const ts = times?.get(b.key) ?? '';
      const at = clockTime(ts, now);
      const said = splitMessage(b.text);
      const rewind =
        onRewind && rewindable?.has(b.key) && !hidden?.has(Number(b.key));
      if (rewind && editor?.seq === Number(b.key)) return editor.el;
      const own = ownFiles(b.attachments, said.quotes);
      const bubble = (
        <div
          key={b.key}
          className="me"
          data-key={b.key}
          title={fullTime(ts) || undefined}
        >
          <QuoteCards
            quotes={said.quotes}
            home={{ device: device ?? '', id: taskId ?? '' }}
            onOpen={quoting && ((q) => quoting.open(q, Number(b.key)))}
          />
          {own.length > 0 && taskId && onOpenAttachment && (
            <MessageAttachments
              device={device ?? ''}
              taskId={taskId}
              attachments={own}
              onOpen={onOpenAttachment}
            />
          )}
          <PastedCards pastes={said.pastes} />
          {said.text && (
            <div className="me-text">
              <SaidWords
                text={said.text}
                labels={labelsOf(said.quotes)}
                quotes={said.quotes}
              />
            </div>
          )}
        </div>
      );
      if (!at && !rewind) return bubble;
      return (
        <div key={b.key} className="me-row">
          {bubble}
          <div className="me-foot">
            {at && <span className="me-time">{at}</span>}
            {quoting && (
              <QuoteButton
                label="引用这条消息"
                onClick={() => quoting.block(b.key)}
              />
            )}
            {rewind && onEdit && (
              <button
                className="me-act"
                aria-label="编辑后重试"
                title={rewindBlocked ?? '修改这条消息，从这里重新开始'}
                disabled={rewindBlocked !== undefined}
                onClick={() => onEdit(Number(b.key))}
              >
                <Icon name="pen" size={13} />
                编辑
              </button>
            )}
            {rewind && (
              <button
                className="me-act"
                aria-label="回退到这里"
                title={rewindBlocked ?? '回退到这条消息发出之前'}
                disabled={rewindBlocked !== undefined}
                onClick={() => onRewind(Number(b.key))}
              >
                <Icon name="rewind" size={13} />
                回退
              </button>
            )}
          </div>
        </div>
      );
    }
    case 'answer':
      return (
        <Answer
          key={b.key}
          k={b.key}
          from={b.from}
          text={b.text}
          isError={b.isError}
          device={device ?? ''}
          onQuote={quoting && (() => quoting.block(b.key))}
        />
      );
    case 'work':
      return (
        <WorkMade
          key={b.key}
          k={b.key}
          n={b.note}
          device={device ?? ''}
          here={taskId}
        />
      );
    case 'handed':
      return (
        <Handed key={b.key} ids={b.ids} lined={b.lined} device={device ?? ''} />
      );
    case 'settled':
      return (
        <Took
          key={b.key}
          notes={b.notes}
          device={device ?? ''}
          taskId={taskId ?? ''}
          onOpen={
            quoting &&
            ((q) => quoting.open(q, Number(b.key.replace(/^settled:/, ''))))
          }
        />
      );
    case 'say':
      if (boss)
        return (
          <BossReply
            key={b.key}
            k={b.key}
            text={b.text}
            device={device ?? ''}
            speaker={heads?.has(b.key) ? boss : undefined}
            onQuote={quoting && ((part) => quoting.block(b.key, part))}
            asks={asks}
            mark={mark}
            onRest={onRest}
            taskId={taskId}
            onOpen={quoting && ((q) => quoting.open(q, Number(b.key)))}
          />
        );
      return (
        <div key={b.key} className="say md" data-key={b.key}>
          <Markdown text={b.text} />
        </div>
      );
    case 'switched':
      return (
        <SwitchedLine
          key={b.key}
          of={b}
          onHandover={onHandover && (() => onHandover(b))}
        />
      );
    case 'error':
      if (failed?.key === b.key)
        return (
          <div key={b.key} className="err-card" role="alert" data-key={b.key}>
            <Icon name="alert" size={16} />
            <span className="grow">
              {failed.name} 出错停下了
              <small>它说：{b.text}</small>
            </span>
            <button
              type="button"
              className="btn secondary sm"
              onClick={failed.onSwitch}
            >
              换个 Agent 接着做
            </button>
          </div>
        );
      return (
        <div key={b.key} className="err-line" role="alert" data-key={b.key}>
          <Icon name="alert" />
          {b.text}
        </div>
      );
    case 'note':
      if (b.from?.answer)
        return (
          <Answered key={b.key} answer={b.from.answer} device={device ?? ''} />
        );
      if (b.from)
        return (
          <Aside
            key={b.key}
            k={b.key}
            text={b.text}
            from={b.from}
            device={device ?? ''}
          />
        );
      if (b.limit)
        return (
          <div key={b.key} data-key={b.key}>
            <NotGiven text={b.text} category={b.limit} />
          </div>
        );
      if (b.cleaned)
        return (
          <div key={b.key} data-key={b.key}>
            <CleanedLine text={b.text} />
          </div>
        );
      return (
        <div key={b.key} className="note" data-key={b.key}>
          {b.text}
        </div>
      );
    case 'memory':
      return (
        <MemoryLine
          key={b.key}
          note={b.note}
          undone={b.undone}
          device={device ?? ''}
          taskId={taskId ?? ''}
        />
      );
    case 'legacy':
      return (
        <div key={b.key} className="mm-line wrap" role="note">
          <Icon name="bookmark" size={14} />
          <span>
            {b.text}
            {onLegacyMemory && (
              <button onClick={onLegacyMemory}>选择导入或跳过</button>
            )}
          </span>
        </div>
      );
    case 'rewound': {
      const open = shown?.has(Number(b.key));
      return (
        <div key={b.key} className="note rewound" data-key={b.key}>
          {b.text}
          {b.conversation && onToggleRewound && (
            <button
              className="turn-fork"
              aria-expanded={open}
              onClick={() => onToggleRewound(Number(b.key))}
            >
              {open ? '收起' : '显示'}
            </button>
          )}
        </div>
      );
    }
    // A thought may turn into the first row of a group; as one of its own it keeps its place and stays open.
    case 'think':
    case 'steps':
      return (
        <StepsRow
          key={b.key}
          group={
            b.kind === 'steps'
              ? b
              : { kind: 'steps', key: b.key, steps: [], rows: [b] }
          }
          ended={ended?.has(b.key)}
          recent={recent}
          working={b === newest}
          workdir={workdir}
          onStep={onStep}
        />
      );
    case 'agent':
      return <AgentRow key={b.key} card={b} onOpen={onOpen} onStep={onStep} />;
    case 'init':
      return <InitRow key={b.key} block={b} />;
    case 'progress':
      // Blocks has all it takes to show what is in it.
      return null;
  }
}

// ToLatest floats at the bottom of a feed the reader has scrolled up in.
export function ToLatest(props: { unread: boolean; onClick: () => void }) {
  return (
    <div className="tolatest">
      <button className="tolatest-btn" onClick={props.onClick}>
        <Icon name="down" size={13} />
        回到最新
        {props.unread && <i className="dot" aria-label="有新输出" />}
      </button>
    </div>
  );
}

// AgentDetail shows one sub-agent's whole conversation: its instructions, what it did and said, and
// the result it handed back.
export function AgentDetail(props: {
  card: AgentCard;
  back: string;
  workdir: string;
  onOpen: (key: string) => void;
  onStep: OnStep;
  onBack: () => void;
}) {
  const { card, workdir } = props;
  const ended = useMemo(() => agentStepsEnded(card), [card]);
  const recent = useMemo(() => agentRecentRows(card), [card]);
  const now = isLive(card.state) ? currentStep(card.items) : null;
  const feedRef = useRef<HTMLDivElement>(null);
  const follow = useFollow(feedRef, card, card.key);
  return (
    <>
      <div className="adhead">
        <button className="ibtn" onClick={props.onBack}>
          <Icon name="back" />
          {props.back}
        </button>
        <span className="dtitle grow">
          子 agent{card.description ? ` · ${card.description}` : ''}
        </span>
        <span className="dstate tnum">
          <RunStatus state={card.state} />
        </span>
        <StepActions
          id={card.id}
          tool={card.tool}
          state={card.state}
          onStep={props.onStep}
        />
      </div>
      <div className="dfeed" ref={feedRef}>
        {card.prompt && (
          <div className="me md" aria-label="指令">
            <Markdown text={card.prompt} />
          </div>
        )}
        <Blocks
          items={card.items}
          ended={ended}
          recent={recent}
          workdir={workdir}
          onOpen={props.onOpen}
          onStep={props.onStep}
        />
        {card.denied && <div className="denied">{card.denied}</div>}
        {card.result !== undefined && (
          <div
            className={`result${card.isError ? ' err' : ''}`}
            aria-label="结果"
          >
            <div className="lbl">
              {card.isError ? '出错，交回主 agent' : '交回主 agent 的结果'}
            </div>
            <div className="say md">
              <Markdown text={card.result || '（没有输出）'} />
            </div>
          </div>
        )}
        {follow.away && (
          <ToLatest
            unread={follow.unread}
            onClick={() => follow.toBottom(true)}
          />
        )}
      </div>
      {isLive(card.state) && (
        <div className="dnow" role="status">
          <span className="spin" />
          <span className="n">
            {now
              ? toolLabel(now.tool, now.input, workdir)
              : runText(card.state)}
          </span>
        </div>
      )}
    </>
  );
}

// LoadingHistory shows up only when loading takes a while: most tasks open sooner, and it would just flash.
export function LoadingHistory() {
  const [late, setLate] = useState(false);
  useEffect(() => {
    const id = setTimeout(() => setLate(true), 500);
    return () => clearTimeout(id);
  }, []);
  if (!late) return null;
  return (
    <div className="banner-d" role="status">
      <span className="spin" />
      <span>正在加载对话记录…</span>
    </div>
  );
}

// EarlierRow sits at the top of the feed: loading older pages, why that failed, or that the start is reached.
export function EarlierRow(props: { state: EarlierFeed }) {
  const e = props.state;
  if (e.error)
    return (
      <div className="earlier" role="alert">
        <span className="grow">没能加载更早的消息：{e.error}</span>
        <button className="hbtn" onClick={e.retry}>
          重试
        </button>
      </div>
    );
  if (e.loading)
    return (
      <div className="earlier" role="status">
        <span className="spin" />
        <span>正在加载更早的消息…</span>
      </div>
    );
  if (e.canLoad)
    return (
      <div className="earlier">
        <button className="hbtn" onClick={e.load}>
          加载更早的消息
        </button>
      </div>
    );
  if (e.done) return <div className="earlier meta">已加载全部对话</div>;
  return null;
}

// filesProblem says so when a message would take along more files than one can.
const filesProblem = (n: number) =>
  n > MAX_ATTACHMENTS
    ? `一条消息最多带 ${MAX_ATTACHMENTS} 个附件，引用里的图也算，先去掉一些`
    : null;

// Focus is what a task that is opened is to be read at: the message a search or a quote leads to, by its event, or where
// the reader was before a quote led them away from that message. n changes for every jump, even to the same message.
export type Focus = { seq: number; n: number; spot?: Spot };

// Place is where the reader left a conversation; seq is for when what was there is drawn another way since.
export type Place = { seq: number; spot: Spot };

// Visit is what the user knew of the task when they opened it, how far leading them on from there is, and how far they
// have read by now.
type Visit = {
  key: string;
  until: number;
  read: number;
  state: 'new' | 'looking' | 'over';
  // The event the line above what is new goes before (lineAt).
  line?: number | null;
  // It began when the page went out of sight, with what they had been led to by then, and nothing new has shown yet.
  hid?: { focus?: number; asked?: number };
};

const unreachable = '连不上任务所在的设备';

// How long after the window is back what was missed may still be coming in; the same as on the phone.
const CATCH_UP = 5000;

export function TaskView(props: {
  task: DeviceTask;
  // Name of the device running the task; '本机' for this one.
  deviceName: string;
  // Where the agent runs: the execution device itself, or another device (remote).
  agentHost: { name: string; info: Info | null; remote: boolean };
  events: Event[];
  history: TaskHistory;
  // Whether the earliest stored event is already loaded: no older page is left to ask for.
  complete: boolean;
  // What came along with the latest page from before it.
  carried?: Event[];
  // Whether riftd answers (rift-server on the web), and whether the task's device is reachable through it.
  connected: boolean;
  deviceOnline: boolean;
  everConnected: boolean;
  // The user's own id, '' until known.
  me: string;
  onRename: (title: string) => void;
  onAct: (action: TaskAction) => void;
  // onForked opens the task a fork just made.
  onForked: (t: Task) => void;
  focus?: Focus;
  // Other than 0 when the user comes for what the task asks of them, if anything; another one each time.
  asked?: number;
  // How far the user read, by the task's key, for as long as that is not all of it; the page keeps it.
  read?: Map<string, number>;
  // Where the user is in it, by the task's key, to come back to; the page keeps it.
  places?: Map<string, Place>;
  // Up to when the user knows what happened in it (seenUntil), before they opened it; undefined while not known.
  seenUntil?: number;
  // Shown at the start of the head.
  lead?: React.ReactNode;
  // How wide the left sidebar is.
  leftWidth: number;
  // This window is the task's panel window: only the right-hand panels show.
  panelsOnly?: boolean;
  // The panels are in a window of their own.
  poppedOut?: boolean;
  // hosts are where an agent may run for this task's device, for the model menu (agentHosts).
  hosts: AgentHost[];
  prefs: AgentPrefs[];
  onManageAgent: (agent: AgentKind) => void;
  // onLogin leads to signing an agent in on the task's device.
  onLogin: (agent: AgentKind) => void;
  onLegacyMemory: () => void;
  // For a boss and the talks with it: what it is, and what leads on from there.
  boss?: Boss;
  // The page beside it.
  bossSide?: BossSide;
  // The work whose conversation this is (decision 0296).
  whole?: HereWork;
  // Counts up each time the user is to write here at once.
  attend?: number;
  onArchiveWork?: () => void;
  // The projects a message to a boss can be about.
  offers?: Offer[];
  // A task that what is written here is to be about, by its id; n counts how often that was asked for.
  about?: { task: string; n: number };
  // What of its folder is to be opened beside it; onFolder says that it was.
  folder?: 'files' | 'terminal' | 'review';
  onFolder?: () => void;
  // How wide the columns of the conversation are, in px.
  chatWidth: number;
  // All bosses as the task's device knows them, and what each device is called.
  bosses?: Category[];
  nameOfDevice: (id: string) => string;
  // What the boss asks the user's yes for here, and the devices that keep such things.
  asks: Thing[];
  boardOn: { name: (d: string) => string; online: (d: string) => boolean };
  onTodo: (device: string, t: Todo) => void;
  onBossSettings: (category?: string) => void;
  onClean?: () => void;
  cleaning?: { at: number; of: number };
  onTalkAside: () => void;
  // The user's conversations, to quote from.
  chats: ChatsToQuote;
  // onQuoted leads from a quote in the message at from, read at spot, to where it was said, or says why it cannot.
  onQuoted: (q: Quote, from: number, spot?: Spot) => string;
  // Where the reader was led here from by a quote.
  back?: { label: string; go: () => void };
  // onStopLooking gives up what focus asks for.
  onStopLooking: () => void;
  // onNewTask opens a new task with a model this one cannot switch to, carrying what was typed.
  onNewTask: (pick: ModelPick, prompt: string) => void;
}) {
  const { task, events, complete } = props;
  const online = props.connected && props.deviceOnline;
  const wait = waitNow(task, () => online);
  const historyReady = props.history.ready;
  const models = modelsOf(props.agentHost.info, task.agent);
  const { text: modelText } = listModels(models, task.model || undefined);
  const [providers, setProviders] = useState<ProvidersView | null>(null);
  useEffect(() => {
    let live = true;
    void window.rift.providers(task.device).then((r) => {
      if (live) setProviders(r.ok ? r.data : null);
    });
    return () => {
      live = false;
    };
  }, [task.device]);
  const place: PickPlace = {
    execName: task.device ? props.deviceName : '这台电脑',
    hosts: props.hosts,
    providers,
    web: isWeb(),
  };
  const current = taskPick(task);
  // summoned opens the menu of models at another agent.
  const [summoned, setSummoned] = useState<{ n: number; agent: AgentKind }>();
  const [handover, setHandover] = useState<Switched | null>(null);
  const limits = limitsOn(task, props.bosses);
  const switchable = otherAgents(task, place, limits);
  const stopped = halted(task, limits, place, switchable);
  const [editingTitle, setEditingTitle] = useState(false);
  const [menuAt, setMenuAt] = useState<{ x: number; y: number } | null>(null);
  // forkAt is the turn_done seq the fork dialog asks about.
  const [forkAt, setForkAt] = useState<number | null>(null);
  const [forking, setForking] = useState(false);
  const [forkErr, setForkErr] = useState('');
  // rewindAt is the user_message seq the rewind dialog asks about; shown are the rewinds whose turns are on view.
  const [rewindAt, setRewindAt] = useState<number | null>(null);
  const [rewinding, setRewinding] = useState(false);
  const [rewindErr, setRewindErr] = useState('');
  // editAt is the user_message seq being changed in place, to be sent again.
  const [editAt, setEditAt] = useState<number | null>(null);
  const [unfolded, setUnfolded] = useState<ReadonlySet<number>>(new Set());
  const visible = useMemo(
    () => visibleEvents(events, unfolded),
    [events, unfolded],
  );
  const hidden = useMemo(() => hiddenSeqs(events), [events]);
  const rewindable = useMemo(
    () => rewindTargets(visibleEvents(events), complete),
    [events, complete],
  );
  const items = useMemo(() => conversation(visible), [visible]);
  // What a boss did that asks nothing of the user is one line each time, and no news (decision 0290).
  const rows = useMemo(() => foldProgress(items, visible), [items, visible]);
  const loud = useMemo(() => withoutPassed(visible, rows), [visible, rows]);
  const [openedIn, setOpenedIn] = useState({ task: '', o: noneOpened });
  const openLines = openedIn.task === task.key ? openedIn.o : noneOpened;
  const setOpenLines = (o: Opened) => setOpenedIn({ task: task.key, o });
  const now = useMemo(
    () => withCarried(props.carried, events),
    [props.carried, events],
  );
  const nowItems = useMemo(
    () => (now === events ? items : conversation(visibleEvents(now, unfolded))),
    [now, events, items, unfolded],
  );
  const turns = useMemo(() => turnTimes(visible), [visible]);
  const switchedAt = useMemo(() => lastSwitch(events), [events]);
  const speaker = useMemo(
    () => speakers(visible, agentName[task.agent]),
    [visible, task.agent],
  );
  const who = typeof speaker === 'string' ? undefined : speaker;
  const broke =
    task.status === 'error'
      ? items.findLast((b) => b.kind === 'error')?.key
      : undefined;
  const [next] = switchable;
  const failed =
    broke !== undefined && next
      ? {
          key: broke,
          name: agentName[task.agent],
          onSwitch: () =>
            setSummoned((s) => ({ n: (s?.n ?? 0) + 1, agent: next })),
        }
      : undefined;
  const ends = useMemo(() => turnEnds(items, turns.ended), [items, turns]);
  const ended = useMemo(() => endedSteps(items, turns.ended), [items, turns]);
  const recent = useMemo(() => recentRows(items, turns), [items, turns]);
  const sentAt = useMemo(
    () => new Map(events.map((e) => [String(e.seq), e.ts])),
    [events],
  );
  const runningSince =
    task.status === 'running' || task.status === 'waiting'
      ? turns.running
      : undefined;
  const pending = useMemo(() => pendingRequests(events), [events]);
  const queue = useMemo(() => queueOf(now), [now]);
  const files = useMemo(
    () => (complete ? reviewFiles(events, task.workdir) : []),
    [events, task.workdir, complete],
  );
  const agents = useMemo(() => agentList(nowItems), [nowItems]);
  const background = useMemo(() => backgroundList(nowItems), [nowItems]);
  const { panelsOnly = false, poppedOut = false } = props;
  const isBoss = bossy(task);
  const sideWidth = useSideWidth(props.leftWidth, props.chatWidth);
  const [kept, keepPanels] = usePanels(task.device, task.id, poppedOut, isBoss);
  const beside = useOpenBeside(
    isBoss ? task.category_id || task.id : '',
    task.key,
    sideWidth.room,
  );
  const panels = isBoss ? { ...kept, open: beside.open } : kept;
  const others = useContext(OtherTasks);
  const { bossOf: bossOfIt } = useContext(Works);
  const { online: onlineOf } = others;
  const panelsNow = useRef(panels);
  panelsNow.current = panels;
  const { show: showBeside } = beside;
  const setPanels = useCallback(
    (f: (p: Panels) => Panels) => {
      keepPanels(f);
      if (isBoss) showBeside(f(panelsNow.current).open);
    },
    [keepPanels, isBoss, showBeside],
  );
  const reviewOpen = panels.open && panels.active === 'review';
  useEffect(() => {
    if (!reviewOpen || complete || !historyReady || events.length === 0) return;
    props.history.ensureEarlier(events[0].seq, complete);
  }, [reviewOpen, complete, historyReady, events, props.history]);
  const [full, setFull] = useState(false);
  const panelPlace = panelsOnly
    ? 'window'
    : full && panels.open && !poppedOut
      ? 'full'
      : isBoss && sideWidth.room === 'none'
        ? 'over'
        : 'side';
  const [agentPath, setAgentPath] = useState<string[]>([]);
  const [backgroundKey, setBackgroundKey] = useState('');
  const [detailKey, setDetailKey] = useState<string | null>(null);
  const [reviewFocus, setReviewFocus] = useState<string | null>(null);
  const detailItem = useMemo(
    () => (detailKey === null ? null : findDetail(nowItems, detailKey)),
    [nowItems, detailKey],
  );
  const sendKey = useContext(SendKeys);
  const agent = findAgent(nowItems, agentPath);
  const [text, setText] = useDraft(`text ${task.key}`, '');
  // What was begun here may end when the page is on another task.
  const onPage = useRef(task.key);
  onPage.current = task.key;
  const stillHere = () => onPage.current === task.key;
  const [error, setError] = useDraft(`error ${task.key}`, '');
  const [busy, setBusy] = useDraft(`busy ${task.key}`, false);
  // Kept with the draft: that is still there when the page comes back before the message has gone.
  const [sending, setSending] = useDraft(`sending ${task.key}`, false);
  useEffect(() => {
    if (online) setError((e) => (e === unreachable ? '' : e));
  }, [online, setError]);
  const [previewAtt, setPreviewAtt] = useState<AttachmentRef | null>(null);
  const mdImages = useTaskImages(task, events, setPreviewAtt);
  const git = useTaskGit(task, online, mdImages.gen);
  const [reveal, setReveal] = useState<Reveal | null>(null);
  const [visit, setVisit] = useState<string | null>(null);
  const carryOut = useCallback(
    (c: PanelCommand) => {
      if ('reveal' in c) setReveal(c.reveal);
      if ('visit' in c) setVisit(c.visit);
      if ('path' in c) setAgentPath(c.path);
      if ('focus' in c) setReviewFocus(c.focus);
      if (c.kind === 'background' && 'key' in c) setBackgroundKey(c.key);
      if (c.kind === 'detail') setDetailKey(c.key);
      setPanels((p) => commanded(p, c));
    },
    [setPanels],
  );
  const openPanel = useCallback(
    (c: PanelCommand) => {
      if (poppedOut) void window.rift.panelWindows?.show(task.key, c);
      else carryOut(c);
    },
    [poppedOut, task.key, carryOut],
  );
  const clearReveal = useCallback(() => setReveal(null), []);
  const clearVisit = useCallback(() => setVisit(null), []);
  const clearReviewFocus = useCallback(() => setReviewFocus(null), []);
  const links = useMemo(
    () => ({
      workdir: task.workdir,
      exists: existsLoader((rel) =>
        window.rift
          .listFiles(task.device, task.id, rel)
          .then((r) => (r.ok ? r.data : null)),
      ),
      openPath: (ref: Reveal) => {
        openPanel({
          kind: 'files',
          reveal: { rel: ref.rel, kind: ref.kind, line: ref.line },
        });
      },
      openUrl: (url: string, external?: boolean) => {
        const inPanel = () => openPanel({ kind: 'browser', visit: url });
        if (!isLocalUrl(url)) void window.rift.openExternal(url);
        // On the web the panel opens it in a tab, having said who can see it.
        else if (!external || isWeb()) inPanel();
        else
          void openHere(window.rift.openPort, task.device, url, task.id).then(
            (r) =>
              // The panel says why it cannot be opened.
              r.ok ? window.rift.openExternal(r.url) : inPanel(),
          );
      },
    }),
    [task.device, task.id, task.workdir, openPanel],
  );
  const mdLinks = useMemo(
    () => ({ ...links, gen: mdImages.gen }),
    [links, mdImages.gen],
  );
  const stepMedia = useMemo(
    () => ({ device: task.device, taskId: task.id, onOpen: setPreviewAtt }),
    [task.device, task.id],
  );
  const att = useDraftAttachments(
    task.device,
    task.id,
    setError,
    useDraft<DraftAttachment[]>(`files ${task.key}`, []),
  );
  const pasted = usePastes(
    att.onPaste,
    [],
    useDraft<string[]>(`pastes ${task.key}`, []),
  );
  const setPastes = pasted.set;
  const feedRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const req = pending[0];
  const card =
    req?.tool === askTool
      ? 'ask'
      : req?.tool === planTool
        ? 'plan'
        : req?.tool === enterPlanTool
          ? 'enter'
          : asksForEnvVar(req)
            ? 'env'
            : 'perm';
  const active = task.status === 'running' || task.status === 'waiting';
  // Until the first message reaches the agent only queueing works (decision 0040).
  const firstPending = useMemo(() => initPending(events), [events]);
  const retry = useMemo(
    () => retryNotice(events, task.status),
    [events, task.status],
  );
  const retryInit = firstPending && !active && !task.cut_off;

  useEffect(() => {
    setRewindAt(null);
    setEditAt(null);
    setUnfolded(new Set());
    setAgentPath([]);
    setBackgroundKey('');
    setDetailKey(null);
    setPreviewAtt(null);
    setHandover(null);
    setFull(false);
    inputRef.current?.focus();
    // What goes wrong after they left is there when they are back.
    return () => setError('');
  }, [task.id, setError]);

  useEffect(() => {
    if (agentPath.length > 0 && !agent) setAgentPath([]);
  }, [agentPath, agent]);

  // With the commit, not after the next paint: a task page can first show with a whole turn already there, and ⌘D
  // pressed that soon still has to reach it.
  useLayoutEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.isComposing || e.defaultPrevented) return;
      if (e.key === 'd' && e.metaKey && !e.shiftKey && !e.altKey) {
        e.preventDefault();
        openPanel({ kind: 'review' });
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  // Escape stays after the paint on purpose: registered again with every commit, this listener comes last, after
  // whatever opened later, such as a preview, so that answers Escape first. Were this one to redraw the task page
  // in the middle of the same key, the preview would miss it.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (
        e.isComposing ||
        e.defaultPrevented ||
        e.key !== 'Escape' ||
        e.target instanceof HTMLTextAreaElement ||
        e.target instanceof HTMLInputElement
      )
        return;
      if (panelsOnly || poppedOut) return;
      if (panelPlace === 'full') setFull(false);
      // The page of a boss is there to stay, not opened to look something up.
      else if (panelPlace === 'side' && isBoss && panels.active === 'boss')
        return;
      else setPanels((p) => (p.open ? { ...p, open: false } : p));
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  const { folder, onFolder } = props;
  useEffect(() => {
    if (!folder) return;
    openPanel({ kind: folder });
    onFolder?.();
  }, [folder, onFolder, openPanel]);

  const openAgent = (path: string[]) => openPanel({ kind: 'agents', path });

  const openBackground = (key: string) =>
    openPanel({ kind: 'background', key });

  const shown = panels.open && !poppedOut ? panels.active : null;
  const detail = {
    on: (key: string) =>
      (shown === 'detail' && key === detailKey) ||
      (shown === 'agents' && key === agentPath[agentPath.length - 1]),
    show: (item: DetailItem) => {
      if (detailOf(item) === 'review' && item.kind === 'tool') {
        const input = item.input;
        openPanel({
          kind: 'review',
          focus: relative(
            String(input.file_path ?? input.notebook_path ?? ''),
            task.workdir,
          ),
        });
        return;
      }
      openPanel({ kind: 'detail', key: item.key });
    },
  };
  const last = items[items.length - 1];
  const waitingReply = awaitingReply(items, task.status, !!wait);
  const thinking = waitingReply || thinkingIn(last);

  // What is asked at the end is to be seen as well.
  const shownNow = useMemo(() => [items, props.asks], [items, props.asks]);
  const follow = useFollow(feedRef, shownNow, task.id, items[0]?.key);
  const { away, stay, lead, led, toBottom } = follow;
  const earlier = useEarlierFeed({
    history: props.history,
    events,
    complete,
    feed: feedRef,
    reset: task.key,
  });
  // What is behind a line of a reply was not before the user, so the whole of it was not either.
  const seenWhole = useMemo(() => {
    const cut = cutShort(items, replyTurns(items, ends).marks, openLines);
    return cut.size ? items.filter((b) => !cut.has(b.key)) : items;
  }, [items, ends, openLines]);
  useShown({ task, items: seenWhole, events, feed: feedRef, online });
  const jumped = useRef(0);
  const quoting = useQuoting({
    kept: useDraft<Quote[]>(`quotes ${task.key}`, []),
    reset: task.key,
    items,
    away: useMemo(() => hiddenIn(rows, openLines), [rows, openLines]),
    ends,
    times: sentAt,
    complete,
    loadEarlier: () => {
      if (historyReady && events.length > 0)
        props.history.ensureEarlier(events[0].seq, complete);
    },
    stuck: online ? props.history.earlier.error : '现在连不上那台设备',
    agent: (isBoss && (props.boss?.name ?? task.title)) || speaker,
    feed: feedRef,
    input: inputRef,
    stay,
  });
  // What the message being written can be about, and how it stands (decision 0263).
  const { bossSide, whole, attend } = props;
  const facts: About | undefined = bossSide && {
    boss: bossSide.all.boss,
    online: onlineOf,
    deviceName: others.deviceName,
    doing: (id) => others.doing?.(id) ?? '',
    asks: bossSide.asks,
    now: bossSide.now,
  };
  const showChat = () => {
    setFull(false);
    if (panelPlace === 'over') showBeside(false);
  };
  // A project goes along for as long as the sentence names it.
  const { quotes: quotesNow, set: setQuotes } = quoting;
  useEffect(() => {
    const left = inSentence(quotesNow, text);
    if (left !== quotesNow) setQuotes(left);
  }, [quotesNow, setQuotes, text]);
  const quoteWork = (r: BossRow) =>
    !!facts && quoting.add([workQuote(r, facts)]);
  const handled = useRef(0);
  const { about } = props;
  useEffect(() => {
    const r = about && bossSide && rowOf(bossSide.all.work, about.task);
    if (!r || handled.current === about.n) return;
    handled.current = about.n;
    quoteWork(r);
  });
  const [picking, setPicking] = useState(false);
  // What is still wrong with a work is said to its boss.
  const write = () => {
    showChat();
    inputRef.current?.focus();
  };
  useEffect(() => {
    if (attend) inputRef.current?.focus();
  }, [attend, task.key]);
  const [quoted, setQuoted] = useState<{ q: Quote; why?: string } | null>(null);
  const closeQuoted = useCallback(() => setQuoted(null), []);
  const openQuote = (q: Quote, from: number) => {
    if (q.kind === 'approval' || (q.kind !== 'work' && q.seq === undefined))
      return setQuoted({ q });
    const why = props.onQuoted(q, from, spotOf(feedRef.current, away));
    if (why) setQuoted({ q, why });
  };
  // What they come for is at the end.
  const toAsk = !!props.asked && task.status === 'waiting';
  const asked = useRef(0);
  useEffect(() => {
    if (toAsk && asked.current !== props.asked) toBottom();
    // Once: a task that asks later on moves nobody.
    asked.current = props.asked ?? 0;
  }, [props.asked, toAsk, toBottom]);

  // A waiting task whose approval request is on an older page keeps loading until it is found.
  useEffect(() => {
    if (!historyReady || complete || task.status !== 'waiting') return;
    if (pending.length > 0 || events.length === 0) return;
    props.history.ensureEarlier(events[0].seq, complete);
  }, [
    historyReady,
    complete,
    task.status,
    pending.length,
    events,
    props.history,
  ]);

  // So does a line of progress that begins before what is there.
  const further = goesFurther(rows, complete);
  useEffect(() => {
    if (further && historyReady && events.length > 0)
      props.history.ensureEarlier(events[0].seq, complete);
  }, [further, historyReady, events, complete, props.history]);

  // A search hit on an older page loads pages until the message it names is in view.
  useEffect(() => {
    const f = props.focus;
    if (!f || !historyReady || complete || events.length === 0) return;
    if (f.spot !== 'end' && events[0].seq > f.seq)
      props.history.ensureEarlier(events[0].seq, complete);
  }, [props.focus, historyReady, complete, events, props.history]);

  // What was gone back on is folded away: a quote of it unfolds it first.
  const focusSeq = props.focus?.spot === 'end' ? undefined : props.focus?.seq;
  useEffect(() => {
    if (focusSeq === undefined || !hidden.has(focusSeq)) return;
    const over = events.find(
      (e) =>
        e.type === 'rewound' &&
        e.rewind?.conversation &&
        e.rewind.to_seq <= focusSeq &&
        focusSeq < e.seq,
    );
    if (over)
      setUnfolded((s) => (s.has(over.seq) ? s : new Set(s).add(over.seq)));
  }, [focusSeq, props.focus?.n, hidden, events]);

  // The same goes for what is in a line of progress, once for each time they are led there.
  const openedFor = useRef(0);
  useEffect(() => {
    const f = props.focus;
    if (!f || focusSeq === undefined || openedFor.current === f.n) return;
    if (!visible.some((e) => e.seq === focusSeq)) return;
    openedFor.current = f.n;
    setOpenedIn((was) => ({
      task: task.key,
      o: openReply(
        openAt(was.task === task.key ? was.o : noneOpened, rows, focusSeq),
        jumpTarget(items, focusSeq) ?? '',
      ),
    }));
  }, [props.focus, focusSeq, visible, rows, items, task.key]);

  // Only once the conversation is there: an agent or a step it should open is looked up in it.
  const canOpen = panelsOnly && historyReady && events.length > 0;
  useEffect(() => {
    if (canOpen) return window.rift.panelWindows?.onCommand(task.key, carryOut);
  }, [canOpen, task.key, carryOut]);
  // With the commit, so that the end does not show for a moment first.
  useLayoutEffect(() => {
    const f = props.focus;
    if (!f || jumped.current === f.n || !historyReady) return;
    if (f.spot === 'end') {
      jumped.current = f.n;
      return toBottom();
    }
    if (f.spot && backTo(feedRef.current, f.spot)) {
      jumped.current = f.n;
      return stay();
    }
    // It is being unfolded.
    if (hidden.has(f.seq) && !visible.some((e) => e.seq === f.seq)) return;
    const key = jumpTarget(items, f.seq);
    const el = key === null ? null : blockEl(feedRef.current, key);
    if (!el) return;
    jumped.current = f.n;
    stay();
    showBlock(el);
  }, [props.focus, items, stay, toBottom, historyReady, hidden, visible]);

  // Opened with something in it the user has not seen, it starts there, and nothing that comes in moves it on.
  const opened = useRef<Visit>({
    key: '',
    until: 0,
    read: 0,
    state: 'over',
  });
  if (opened.current.key !== task.key && props.seenUntil !== undefined)
    opened.current = {
      key: task.key,
      until: props.seenUntil,
      read: props.seenUntil,
      state: 'new',
    };
  // Once it is known it stays there, whatever comes in.
  const view = opened.current;
  if (view.line === undefined && view.key === task.key && historyReady) {
    const at = lineAt(loud, view.until, complete, task.created_at);
    if (at !== null || !view.hid) view.line = at;
  }
  const { line } = view;
  const newFrom =
    typeof line === 'number' && loud.some((e) => e.seq === line)
      ? rows[unseenIndex(rows, line)]?.key
      : undefined;
  // What came in before the history shows only once it is known where to start.
  const unplaced =
    opened.current.state !== 'over' &&
    online &&
    !historyReady &&
    !props.history.error &&
    !watched(events, opened.current.until, task.created_at);
  useLayoutEffect(() => {
    const v = opened.current;
    const feed = feedRef.current;
    if (!feed || v.key !== task.key || v.state === 'over' || !historyReady)
      return;
    const over = () => {
      v.state = 'over';
      if (v.hid) v.line ??= null;
    };
    // Where they were led, or went by themselves meanwhile, goes before it.
    // One who only put the window away was led there before.
    if (props.focus && props.focus.n !== v.hid?.focus) return over();
    if (toAsk && props.asked !== v.hid?.asked) return over();
    if (v.state === 'looking' ? !led() : v.hid && away) return over();
    const first = firstUnseen(loud, v.until, complete, task.created_at);
    if (!first) return v.hid ? undefined : over();
    if (first.more) {
      // It says up there that older messages are loading, or why they could not.
      v.state = 'looking';
      lead(0);
      props.history.ensureEarlier(events[0].seq, complete);
      return;
    }
    over();
    const el =
      feed.querySelector<HTMLElement>('.newline') ??
      rows
        .slice(unseenIndex(rows, first.seq))
        .map((b) => blockEl(feed, b.key))
        .find((e) => e !== null);
    if (el) lead(topOf(feed, el), el);
    else toBottom();
  });
  const asksBelow = useAsksBelow(feedRef, props.asks);
  const toAsks = () => {
    opened.current.state = 'over';
    asksBelow.go(follow);
  };
  const { read } = props;
  const noteRead = () => {
    const v = opened.current;
    const feed = feedRef.current;
    if (!read || !feed?.clientHeight || v.key !== task.key) return;
    if (v.state === 'over' && document.visibilityState !== 'hidden') {
      const { bottom } = feed.getBoundingClientRect();
      v.read = readOn(loud, rows, v.read, atBottom(feed), (key) => {
        const el = blockEl(feed, key);
        return !el || el.getBoundingClientRect().bottom <= bottom + 1;
      });
    }
    const last = Date.parse(loud[loud.length - 1]?.ts ?? '');
    if (v.read === Infinity || v.read >= last) read.delete(task.key);
    else read.set(task.key, v.read);
  };
  const { places } = props;
  const notePlace = () => {
    const { key, state } = opened.current;
    const feed = feedRef.current;
    if (!places || !feed?.clientHeight || !historyReady) return;
    // Not before they are where they came for.
    if (key !== task.key || state !== 'over') return;
    if (props.focus && jumped.current !== props.focus.n) return;
    const spot = spotOf(feed, away);
    if (!spot) return;
    const seq = spot === 'end' ? 0 : Number(/\d+$/.exec(spot.key)?.[0] ?? 0);
    places.set(task.key, { seq, spot });
  };
  const noteReadNow = useRef(noteRead);
  noteReadNow.current = () => {
    noteRead();
    notePlace();
  };
  useLayoutEffect(() => noteReadNow.current());
  useEffect(() => {
    const feed = feedRef.current;
    if (!feed) return;
    const onScroll = () => noteReadNow.current();
    feed.addEventListener('scroll', onScroll, { passive: true });
    return () => feed.removeEventListener('scroll', onScroll);
  }, []);
  // A window put away at the end of it is as good as left: what comes in meanwhile is new to them once they are back
  // (decision 0231). Further up, they are left where they were.
  const onShown = useRef(() => {});
  onShown.current = () => {
    const v = opened.current;
    const feed = feedRef.current;
    if (document.visibilityState !== 'hidden') {
      // What they missed may still be on its way.
      if (v.state === 'new')
        setTimeout(() => {
          if (opened.current !== v || v.state !== 'new') return;
          if (document.visibilityState === 'hidden') return;
          v.state = 'over';
          v.line = null;
          noteReadNow.current();
        }, CATCH_UP);
      return noteReadNow.current();
    }
    if (v.key !== task.key || v.state !== 'over' || !historyReady) return;
    if (!feed || !atBottom(feed)) return;
    // What others began has nothing new for them.
    if (props.seenUntil === undefined || props.seenUntil === Infinity) return;
    const last = Date.parse(visible[visible.length - 1]?.ts ?? '') || 0;
    follow.toBottom();
    opened.current = {
      key: task.key,
      until: last,
      read: last,
      state: 'new',
      hid: { focus: props.focus?.n, asked: props.asked },
    };
  };
  useEffect(() => {
    const tell = () => onShown.current();
    document.addEventListener('visibilitychange', tell);
    return () => document.removeEventListener('visibilitychange', tell);
  }, []);

  const run = async (
    fn: () => Promise<{ ok: boolean; error?: string } | null>,
  ) => {
    setBusy(true);
    setError('');
    try {
      const r = await fn();
      if (r && !r.ok) setError(r.error ?? '操作失败');
      return r?.ok ?? false;
    } finally {
      setBusy(false);
    }
  };

  const switchModel = async (p: ModelPick) => {
    if (p.agent !== task.agent)
      return window.rift.setAgent(task.device, task.id, {
        agent: p.agent,
        ...(p.provider_id ? { provider_id: p.provider_id } : {}),
        ...(p.model ? { model: p.model } : {}),
        ...(p.effort ? { effort: p.effort } : {}),
      });
    if (p.provider_id !== (task.provider_id ?? '')) {
      const r = await window.rift.setProvider(
        task.device,
        task.id,
        p.provider_id,
        p.model,
      );
      // Only a riftd from before decision 0137 lacks the route.
      return !r.ok && r.status === 404
        ? {
            ok: false,
            error: '这台设备上的 Rift 版本太旧，更新后才能在对话中换供应商。',
          }
        : r;
    }
    if (p.model === (task.model ?? '')) return null;
    return window.rift.setModel(task.device, task.id, p.model);
  };

  const respond = (
    decision: 'allow' | 'deny',
    extra: {
      always_prefix?: string;
      always_read_dir?: string;
      always_rift_api?: boolean;
      message?: string;
      answers?: Answers;
    } = {},
  ) =>
    req &&
    run(() =>
      window.rift.respond(task.device, task.id, req.request_id ?? '', {
        decision,
        ...extra,
      }),
    ).then((ok) => {
      if (ok && decision === 'deny') setText(clearSent(extra.message ?? ''));
    });

  // All of a conversation goes as it is when the message is sent, as far as it is known here; so does how a task stands.
  const upToNow = (q: Quote): Quote => {
    if (q.kind === 'work') return workNow(q, bossSide?.all.work, facts);
    if (q.kind === 'project') return asOfNow(q, props.offers ?? []);
    const { chats } = props;
    const t =
      q.kind === 'chat' && !q.file
        ? chats.tasks.find((x) => x.id === q.task)
        : undefined;
    if (!t || !chats.complete(t.key)) return q;
    return wholeOf(
      chats.events(t.key),
      agentCalled(t, chats.bosses),
      { title: t.title, task: t.id },
      new Date(),
    );
  };
  // What the user wrote; a quote alone says nothing, nor do the names of tasks.
  const namesOnly = onlyNames(text, quoting.quotes);
  const words = joinMessage({
    text: namesOnly ? '' : text,
    pastes: pasted.pastes,
  });
  const send = async (mode?: SendMode) => {
    if (sending || !canSend) return;
    if (!online) return setError(unreachable);
    setSending(true);
    try {
      await deliver(mode);
    } finally {
      setSending(false);
    }
  };
  const deliver = async (mode?: SendMode) => {
    const { quotes } = quoting;
    const own = readyAttachmentIds(att.drafts);
    const files = new Set([...own, ...quotes.flatMap(filesOf)]);
    const tooMany = filesProblem(
      files.size + quotes.filter((q) => q.raw).length,
    );
    if (tooMany) return setError(tooMany);
    const now = quotes.map(upToNow);
    const problem =
      wholeProblem(now) ??
      messageProblem(joinMessage({ text, pastes: pasted.pastes, quotes: now }));
    if (problem) return setError(problem);
    const said: Quote[] = [];
    setBusy(true);
    for (const q of now) {
      const r = await sealed(q, task);
      if ('error' in r) {
        setBusy(false);
        return setError(r.error);
      }
      said.push(r.quote);
    }
    const t = joinMessage({ text, pastes: pasted.pastes, quotes: said });
    const ids = [...new Set([...own, ...said.flatMap(filesOf)])];
    const ok = await run(() =>
      window.rift.send(task.device, task.id, {
        text: t,
        client_msg_id: newId(),
        ...(mode ? { mode } : {}),
        ...(ids.length > 0 ? { attachment_ids: ids } : {}),
      }),
    );
    // The reply can come after the next message has been typed or attached: clear only what was sent.
    if (ok) {
      setText(clearSent(text.trim()));
      pasted.sent(pasted.pastes);
      quoting.sent(quotes);
      att.removeSent(ids);
      if (!stillHere()) return;
      if (props.back) props.onStopLooking();
      Object.assign(opened.current, { state: 'over', hid: undefined });
      opened.current.line ??= null;
      follow.toBottom();
    }
  };

  const slash = useSlash(
    { device: task.device, agent: task.agent, workdir: task.workdir },
    text,
    setText,
  );

  const mention = useMention({
    work: online && !req ? bossSide?.all.work : undefined,
    offers: online && !req && bossSide ? props.offers : undefined,
    onRefer: quoting.refer,
    text,
    setText,
    input: inputRef,
    onPick: quoteWork,
  });

  const interrupt = () =>
    run(() => window.rift.interrupt(task.device, task.id));

  const queueActions = {
    edit: (qid: string, t: string) =>
      run(() => window.rift.editQueued(task.device, task.id, qid, t.trim())),
    withdraw: (qid: string) =>
      void run(() => window.rift.withdrawQueued(task.device, task.id, qid)),
    steer: (qid: string) =>
      void run(() => window.rift.steerQueued(task.device, task.id, qid)),
    resume: () => void run(() => window.rift.resumeQueue(task.device, task.id)),
  };

  // While a permission waits, typed text is the reason for denying it, not a new message.
  const readyIds = readyAttachmentIds(att.drafts);
  const uploading = hasUploading(att.drafts);
  const hasInput = words !== '' || readyIds.length > 0;
  const canSend = canSendMessage(words, att.drafts);
  const mode =
    req && text.trim()
      ? 'send'
      : composerMode(active || (firstPending && hasInput), hasInput);

  const onStep: OnStep = async (id, action) => {
    setError('');
    const r = await window.rift.stepAction(task.device, task.id, id, action);
    if (!r.ok)
      setError(
        `${action === 'stop' ? '没能终止' : '没能转到后台'}：${r.error ?? '操作失败'}`,
      );
  };
  // The request the user no longer wants to be asked about, for that direction between two bosses.
  const [free, setFree] = useState('');
  const letter =
    req &&
    letterOf(req, props.boss?.category, props.bosses, props.nameOfDevice);
  const agree = async () => {
    if (
      letter &&
      free === req?.request_id &&
      !(await run(() =>
        window.rift.updateCategory(task.device, letter.from.id, {
          reach: { [letter.to.id]: 'free' },
        }),
      ))
    )
      return;
    await respond('allow');
  };
  const goOn = () =>
    run(() =>
      window.rift.continueTask(task.device, task.id, task.cut_off?.id ?? ''),
    );
  // goOnWith is for a task whose model was taken away from its boss.
  const goOnWith = (p: ModelPick) =>
    run(async () => {
      const r = await switchModel(p);
      return r && !r.ok
        ? r
        : window.rift.send(task.device, task.id, {
            text: GO_ON,
            client_msg_id: newId(),
          });
    });
  const rerunInit = () =>
    run(() => window.rift.retryInitScript(task.device, task.id));

  const onKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing || slash.onKeyDown(e)) return;
    if (mention.onKeyDown(e)) return;
    if (!req && quoting.onKeyDown(e)) return;
    const does = enterDoes(e.nativeEvent, sendKey);
    if (does === null) return;
    if (req && e.metaKey) {
      e.preventDefault();
      // The question card submits itself once every question is answered.
      if (card !== 'ask') void agree();
    } else if (req || does === 'newline') breakLine(e);
    else {
      e.preventDefault();
      if (does === 'send') void send(mode === 'queue' ? 'queue' : undefined);
      else if (mode === 'queue' && !firstPending) void send('steer');
    }
  };

  // With the commit as well: a permission card can be on the task page the moment it first shows.
  useLayoutEffect(() => {
    if (!req || card === 'ask' || card === 'env') return;
    const onKey = (e: KeyboardEvent) => {
      if (
        e.key === 'Enter' &&
        e.metaKey &&
        document.activeElement !== inputRef.current
      ) {
        e.preventDefault();
        void agree();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  const disabled = busy || sending || !online;
  const looking =
    focusSeq !== undefined &&
    !complete &&
    historyReady &&
    !!events[0] &&
    events[0].seq > focusSeq;
  const quoteNote =
    quoting.problem ||
    (quoting.quotes.some((q) => q.kind === 'approval')
      ? '引用不算批准。要批准，请点卡片里的「批准」'
      : namesOnly && !hasInput
        ? ONLY_NAMES
        : '');
  // Another conversation has not what is quoted here to look back at, so it goes along as text.
  const elsewhere = () =>
    joinMessage({
      text,
      pastes: [
        ...quoting.quotes.map(
          (q) => `${quoteFrom(q)}：\n${q.raw ?? quoteText(q)}`,
        ),
        ...pasted.pastes,
      ],
    });
  const call =
    isBoss && !panels.open && whole
      ? workCall(whole, onlineOf)
      : isBoss && !panels.open && props.bossSide
        ? bossCall(props.bossSide, task.key, onlineOf)
        : null;
  // The buttons that unfold the sidebar take some of it.
  const headWidth =
    sideWidth.beside -
    (panels.open && panelPlace === 'side' && !poppedOut ? sideWidth.width : 0) -
    (props.lead ? (isWeb() ? 114 : 184) : 0);
  const tight = isBoss && tightHead(headWidth, !!call || poppedOut);
  const forkBlocked =
    task.agent !== 'claude-code' || task.agent_device_id
      ? '只有在这台设备上运行的 Claude Code 任务能分叉'
      : !online
        ? '连不上任务所在的设备'
        : undefined;
  const lastFork = turns.ended.findLast(
    (t) => t.fork && t.endSeq > switchedAt,
  )?.fork;
  // A chat's fork shares its folder, as /branch does, so there is nothing to ask.
  const askFork = (seq: number) =>
    task.chat ? void fork(seq) : setForkAt(seq);
  const rewindBlocked =
    task.agent !== 'claude-code' || task.agent_device_id
      ? '只有在这台设备上运行的 Claude Code 任务能回退'
      : !online
        ? '连不上任务所在的设备'
        : active || firstPending
          ? '任务正在运行，等这一轮结束再回退'
          : undefined;
  const toggleRewound = (seq: number) =>
    setUnfolded((s) => {
      const next = new Set(s);
      if (!next.delete(seq)) next.add(seq);
      return next;
    });
  const intoComposer = (message: string, refs?: AttachmentRef[]) => {
    const said = splitMessage(message);
    setText(said.text);
    setPastes(said.pastes);
    quoting.set(said.quotes ?? []);
    const own = ownFiles(refs, said.quotes);
    if (own.length) att.addRefs(own);
    inputRef.current?.focus();
  };
  const rewind = async (seq: number, kind: RewindKind) => {
    setRewinding(true);
    setRewindErr('');
    const talk = kind !== 'code';
    const r = await window.rift.rewind(task.device, task.id, {
      at_seq: seq,
      conversation: talk,
      code: kind !== 'conversation',
    });
    setRewinding(false);
    if (!r.ok) return setRewindErr(r.error);
    setRewindAt(null);
    if (!talk) return;
    // The message goes back into the composer, to be changed and sent again.
    const msg = events.find((e) => e.seq === seq);
    intoComposer(msg?.text ?? '', msg?.attachments);
  };
  const editing = events.find((e) => e.seq === editAt);
  const resend = async (seq: number, message: string, code: boolean) => {
    const refs = editing?.attachments ?? [];
    setRewinding(true);
    setRewindErr('');
    const { went, error: why } = await retryFrom(
      async () => {
        const r = await window.rift.rewind(task.device, task.id, {
          at_seq: seq,
          conversation: true,
          code,
        });
        return r.ok ? null : r.error;
      },
      async () => {
        const r = await window.rift.send(task.device, task.id, {
          text: message,
          client_msg_id: newId(),
          ...(refs.length > 0 ? { attachment_ids: refs.map((r) => r.id) } : {}),
        });
        return r.ok ? null : (r.error ?? '操作失败');
      },
    );
    setRewinding(false);
    if (!went)
      return stillHere() ? setRewindErr(why ?? '') : setError(why ?? '');
    if (stillHere()) setEditAt(null);
    setError(why ?? '');
    if (why === null) return stillHere() ? follow.toBottom() : undefined;
    // The message is gone from the conversation by now, so what was written must not be lost with it.
    intoComposer(message, refs);
  };
  const fork = async (seq: number, worktree?: ForkWorktree) => {
    setForking(true);
    setForkErr('');
    const r = await window.rift.fork(task.device, task.id, {
      at_seq: seq,
      worktree,
      client_msg_id: newId(),
    });
    setForking(false);
    setForkAt(null);
    if (r.ok) props.onForked(r.data);
    else setForkErr(r.error);
  };

  return (
    <StepWait.Provider value={wait}>
      {!panelsOnly && (
        <MdLinks.Provider value={mdLinks}>
          <MdImages.Provider value={mdImages}>
            <StepMedia.Provider value={stepMedia}>
              <main className="main">
                <div className={`head${tight ? ' tight' : ''}`}>
                  {props.lead}
                  {isBoss && props.boss && !whole && (
                    <Face
                      name={props.boss.name}
                      avatar={props.boss.avatar}
                      size={24}
                    />
                  )}
                  {editingTitle ? (
                    <TitleEditor
                      className="title-input"
                      value={whole?.title ?? task.title}
                      onSave={props.onRename}
                      onClose={() => setEditingTitle(false)}
                    />
                  ) : (
                    <span
                      className="title"
                      title="双击改名"
                      onDoubleClick={() =>
                        (whole
                          ? !whole.away && !whole.archived_at
                          : props.deviceOnline) && setEditingTitle(true)
                      }
                    >
                      {whole?.title ?? task.title}
                    </span>
                  )}
                  {whole ? (
                    <>
                      {props.boss && (
                        <Face
                          name={props.boss.name}
                          avatar={props.boss.avatar}
                          size={20}
                        />
                      )}
                      <WorkHead
                        w={whole}
                        onBoss={
                          props.boss && (() => others.open(props.boss!.key))
                        }
                      />
                      <span className="grow" />
                    </>
                  ) : isBoss ? (
                    <BossHead
                      task={task}
                      boss={props.boss}
                      disabled={disabled}
                      onClean={props.onClean}
                      cleaning={props.cleaning}
                      onSettings={() => props.onBossSettings()}
                    />
                  ) : (
                    <>
                      <span className="chip">{agentShort[task.agent]}</span>
                      <InWork task={task} />
                      <Workplace
                        task={task}
                        git={git}
                        onOpen={(kind) => openPanel({ kind })}
                      />
                    </>
                  )}
                  {lastFork && !isBoss && (
                    <button
                      className="hbtn icon"
                      aria-label="从最新一轮分叉"
                      title={
                        forkBlocked ??
                        (lastFork.ok
                          ? task.chat
                            ? '从最新一轮分叉出一个新对话'
                            : '从最新一轮分叉出一个新任务'
                          : '这一轮早于分叉功能，不能从这里分叉')
                      }
                      disabled={
                        forkBlocked !== undefined || !lastFork.ok || forking
                      }
                      onClick={() => askFork(lastFork.seq)}
                    >
                      <Icon name="fork" />
                    </button>
                  )}
                  <button
                    className={`hbtn icon${menuAt ? ' on' : ''}`}
                    aria-label="更多操作"
                    aria-haspopup="menu"
                    aria-expanded={menuAt !== null}
                    title="更多操作"
                    onClick={(e) => {
                      const r = e.currentTarget.getBoundingClientRect();
                      setMenuAt(
                        menuAt ? null : { x: r.right - 168, y: r.bottom + 4 },
                      );
                    }}
                  >
                    <Icon name="more" />
                  </button>
                  {poppedOut ? (
                    <button
                      className="hbtn"
                      title="把独立窗口里的面板放回右侧"
                      onClick={() =>
                        void window.rift.panelWindows?.close(task.key)
                      }
                    >
                      <Icon name="panel" />
                      放回右侧
                    </button>
                  ) : (
                    <button
                      className={`hbtn ${call ? 'calls' : 'icon'}${panels.open ? ' on' : ''}`}
                      aria-label={call ? `右侧栏，${call.text}` : '右侧栏'}
                      aria-pressed={panels.open}
                      title={panels.open ? '收起右侧栏' : '打开右侧栏'}
                      onClick={() => {
                        if (!isBoss) return setPanels(togglePanels);
                        // What it says is on that page.
                        if (call) keepPanels((p) => ({ ...p, active: 'boss' }));
                        beside.choose();
                      }}
                    >
                      <Icon name="panel" />
                      {call && (
                        <>
                          <i className={call.waits ? 'aw' : 'unseen'} />
                          <span className="calls-long">{call.text}</span>
                          {call.waits > 0 && (
                            <span className="calls-short">{call.waits}</span>
                          )}
                        </>
                      )}
                    </button>
                  )}
                </div>
                {props.connected && !props.deviceOnline && (
                  <div className="banner-d" role="status">
                    <Icon name="alert" />
                    <span>
                      <b>{props.deviceName} 离线</b>
                      {events.length > 0
                        ? '，等它上线后才能继续。'
                        : '。对话记录存在那台设备上，等它上线后就能看。'}
                    </span>
                  </div>
                )}
                {!props.connected && props.everConnected && (
                  <div className="banner-d" role="status">
                    <span className="spin" />
                    {isWeb() ? (
                      <span>
                        <b>连不上 Rift 服务端</b>，正在重连…
                        任务记录不会丢，恢复后自动补齐这段时间的输出。
                      </span>
                    ) : (
                      <span>
                        <b>本机后台服务 riftd 没有响应</b>，正在重连…
                        任务记录不会丢，恢复后自动补齐这段时间的输出。一直连不上的话，退出
                        Rift 再打开，它会重新启动后台服务。
                      </span>
                    )}
                  </div>
                )}
                {retry && (
                  <div className="banner-d" role="status">
                    <span className="spin" />
                    <span>{retry}</span>
                  </div>
                )}
                {forkErr && (
                  <div className="banner-d" role="alert">
                    <span className="grow">没能分叉：{forkErr}</span>
                    <button className="hbtn" onClick={() => setForkErr('')}>
                      知道了
                    </button>
                  </div>
                )}
                {props.history.loading && <LoadingHistory key={task.key} />}
                {props.history.error && (
                  <div className="banner-d" role="alert">
                    <span className="grow">
                      没能加载对话记录：{props.history.error}
                    </span>
                    <button className="hbtn" onClick={props.history.retry}>
                      重试
                    </button>
                  </div>
                )}
                <div
                  className={`feed${online ? '' : ' dim'}`}
                  ref={feedRef}
                  style={unplaced ? { visibility: 'hidden' } : undefined}
                >
                  <div className="col">
                    <EarlierRow state={earlier} />
                    <Detail.Provider value={detail}>
                      <Blocks
                        items={rows}
                        opened={openLines}
                        onOpened={setOpenLines}
                        workdir={task.workdir}
                        device={task.device}
                        taskId={task.id}
                        onOpenAttachment={setPreviewAtt}
                        onOpen={(key) => openAgent([key])}
                        onStep={onStep}
                        times={sentAt}
                        ends={ends}
                        ended={ended}
                        recent={recent}
                        onFork={isBoss ? undefined : askFork}
                        forkBlocked={forkBlocked}
                        // The work it gave away would not come back.
                        onRewind={
                          isBoss
                            ? undefined
                            : (seq) => {
                                setRewindErr('');
                                setRewindAt(seq);
                              }
                        }
                        rewindable={rewindable}
                        rewindBlocked={rewindBlocked}
                        onEdit={(seq) => {
                          setRewindErr('');
                          setEditAt(seq);
                        }}
                        editor={
                          editing && {
                            seq: editing.seq,
                            el: (
                              <EditMessage
                                key={`edit:${editing.seq}`}
                                device={task.device}
                                taskId={task.id}
                                seq={editing.seq}
                                message={editing.text ?? ''}
                                attachments={editing.attachments ?? []}
                                blocked={rewinding ? undefined : rewindBlocked}
                                busy={rewinding}
                                error={rewindErr}
                                onOpenAttachment={setPreviewAtt}
                                onSend={(message, code) =>
                                  void resend(editing.seq, message, code)
                                }
                                onCancel={() => setEditAt(null)}
                              />
                            ),
                          }
                        }
                        hidden={hidden}
                        shown={unfolded}
                        onToggleRewound={toggleRewound}
                        onLegacyMemory={props.onLegacyMemory}
                        quoting={{
                          has: (seq) => quoting.replies.has(seq),
                          loading: quoting.loading,
                          turn: quoting.quoteTurn,
                          block: quoting.quoteBlock,
                          open: openQuote,
                        }}
                        boss={
                          isBoss
                            ? {
                                name: props.boss?.name ?? task.title,
                                avatar: props.boss?.avatar,
                              }
                            : undefined
                        }
                        newFrom={newFrom}
                        who={who}
                        forkFrom={switchedAt}
                        onHandover={setHandover}
                        failed={failed}
                      />
                    </Detail.Provider>
                    {waitingReply && <Thinking />}
                    <Asks
                      list={props.asks}
                      passed={(t) => passedOver(t, events)}
                      online={(d) => props.connected && props.boardOn.online(d)}
                      deviceName={props.boardOn.name}
                      onTodo={props.onTodo}
                      onQuote={(t) => quoting.add([thingQuote(t)])}
                    />
                  </div>
                  {follow.away &&
                    (asksBelow.count > 0 ? (
                      <AsksBelow count={asksBelow.count} onClick={toAsks} />
                    ) : (
                      <ToLatest
                        unread={follow.unread}
                        onClick={() => follow.toBottom(true)}
                      />
                    ))}
                </div>
                <div className="composer">
                  {(looking || props.back) && (
                    <div className={`wayback${follow.away ? ' up' : ''}`}>
                      {looking ? (
                        <button
                          className="tolatest-btn"
                          onClick={props.onStopLooking}
                        >
                          <span className="spin" aria-hidden />
                          正在往前找那条消息，点一下取消
                        </button>
                      ) : (
                        <button
                          className="tolatest-btn back"
                          onClick={props.back!.go}
                        >
                          <Icon name="back" size={13} />
                          {props.back!.label}
                        </button>
                      )}
                    </div>
                  )}
                  {/* Its conversation may be on another device, which hears of it a little later. */}
                  {chatReadOnly(task) || whole?.archived_at ? (
                    <div className="chat-ro meta">
                      {whole ? workReadOnly : chatReadOnlyNote}
                    </div>
                  ) : (
                    <>
                      {thinking && (
                        <div className="cthink" aria-label="Agent 正在思考">
                          <span className="dots">
                            <i />
                            <i />
                            <i />
                          </span>
                          思考中
                          {runningSince && (
                            <>
                              <span aria-hidden>·</span>
                              <Elapsed since={runningSince} />
                            </>
                          )}
                        </div>
                      )}
                      {!thinking && runningSince && (
                        <div className="crun">
                          <Elapsed since={runningSince} />
                        </div>
                      )}
                      {error && (
                        <div className="form-err" role="alert">
                          {error}
                        </div>
                      )}
                      {retryInit && (
                        <div className="init-retry">
                          <span className="meta grow">
                            第一条消息还没交给
                            Agent，改好项目的初始化脚本后可以重新运行。
                          </span>
                          <button
                            className="btn primary"
                            onClick={rerunInit}
                            disabled={disabled}
                          >
                            重新运行初始化脚本
                          </button>
                        </div>
                      )}
                      <HaltedDock
                        halted={stopped}
                        disabled={disabled}
                        onGoOn={() => void goOnWith(stopped!.next!)}
                      />
                      <CutOffDock
                        task={task}
                        disabled={disabled}
                        onContinue={() => void goOn()}
                      />
                      <BackgroundBar
                        entries={background}
                        wait={wait?.background ? wait : undefined}
                        disabled={!online}
                        onOpen={(e) =>
                          e.kind === 'agent'
                            ? openAgent(e.path)
                            : openBackground(e.key)
                        }
                        onOpenAll={() => openBackground('')}
                        onStop={(id) => void onStep(id, 'stop')}
                      />
                      <HeldDock
                        tasks={
                          whole
                            ? whole.pieces.flatMap((p) => p.task ?? [])
                            : [task]
                        }
                        own={!whole}
                        disabled={disabled}
                      />
                      <WaitsForFolder task={task} />
                      <QueueList
                        queue={queue}
                        home={task}
                        wait={wait}
                        held={!!task.waits_for}
                        disabled={disabled}
                        actions={queueActions}
                      />
                      {req && card === 'ask' && (
                        <AskCard
                          key={req.request_id}
                          on={`${task.key} ${req.request_id}`}
                          input={req.input ?? {}}
                          more={pending.length - 1}
                          disabled={disabled}
                          onSubmit={(answers) =>
                            void respond('allow', { answers })
                          }
                          onSkip={() =>
                            void respond('deny', {
                              message: text.trim()
                                ? `${skipMessage}用户补充：${text.trim()}`
                                : skipMessage,
                            })
                          }
                        />
                      )}
                      {req && card === 'plan' && (
                        <PlanCard
                          input={req.input ?? {}}
                          more={pending.length - 1}
                          disabled={disabled}
                          onApprove={() => void respond('allow')}
                          onRevise={() =>
                            void respond('deny', {
                              message: text.trim() || reviseMessage,
                            })
                          }
                        />
                      )}
                      {req && card === 'enter' && (
                        <EnterPlanCard
                          more={pending.length - 1}
                          disabled={disabled}
                          onApprove={() => void respond('allow')}
                          onDecline={() =>
                            void respond('deny', {
                              message: text.trim() || directMessage,
                            })
                          }
                        />
                      )}
                      {req && card === 'env' && (
                        <EnvRequestCard
                          key={req.request_id}
                          ev={req}
                          device={task.device}
                          more={pending.length - 1}
                          disabled={disabled}
                          onReady={() => void respond('allow')}
                          onDecline={() =>
                            void respond(
                              'deny',
                              text.trim() ? { message: text.trim() } : {},
                            )
                          }
                        />
                      )}
                      {req && card === 'perm' && (
                        <div
                          className="dock-perm"
                          role="region"
                          aria-label="权限确认"
                        >
                          <span className="ic" style={{ height: 20 }}>
                            <i className="aw" />
                          </span>
                          <div style={{ minWidth: 0 }}>
                            <div className="h">
                              {req.suggested_read_dir
                                ? '想读取项目以外的文件'
                                : permissionTitle(req.tool ?? '', req.input)}
                              <small>
                                任务暂停中，等你决定
                                {pending.length > 1
                                  ? `（还有 ${pending.length - 1} 个）`
                                  : ''}
                              </small>
                            </div>
                            {req.new_project ? (
                              <NewProjectPlan plan={req.new_project} />
                            ) : inMarkdown(req.tool) ? (
                              <div className="perm-md md">
                                <Markdown
                                  text={requestDetail(req, task.workdir)}
                                />
                              </div>
                            ) : (
                              <div
                                className={
                                  isHubTool(req.tool ?? '')
                                    ? 'perm-say'
                                    : 'code'
                                }
                              >
                                {requestDetail(req, task.workdir)}
                              </div>
                            )}
                            {req.limit_of && req.text && (
                              <div className="letter">
                                <p className="warn">{req.text}</p>
                              </div>
                            )}
                            {letter && (
                              <div className="letter">
                                <p className={letter.warn ? 'warn' : ''}>
                                  {letter.note}
                                </p>
                                <label>
                                  <input
                                    type="checkbox"
                                    checked={free === req.request_id}
                                    onChange={(e) =>
                                      setFree(
                                        e.target.checked ? req.request_id! : '',
                                      )
                                    }
                                  />
                                  以后{letter.from.ways.name}找
                                  {letter.to.ways.name}都不用问我
                                </label>
                              </div>
                            )}
                            <EnvOnCard ev={req} />
                            <div className="acts">
                              <button
                                className="btn primary"
                                onClick={() => void agree()}
                                disabled={disabled}
                              >
                                {agreeText(req.tool)}
                                <span className="kbd">⌘↵</span>
                              </button>
                              {req.suggested_prefix && (
                                <button
                                  className="btn secondary"
                                  onClick={() =>
                                    respond('allow', {
                                      always_prefix: req.suggested_prefix,
                                    })
                                  }
                                  disabled={disabled}
                                >
                                  本任务内总是允许 {req.suggested_prefix}
                                </button>
                              )}
                              {req.suggested_read_dir && (
                                <button
                                  className="btn secondary"
                                  title={req.suggested_read_dir}
                                  onClick={() =>
                                    respond('allow', {
                                      always_read_dir: req.suggested_read_dir,
                                    })
                                  }
                                  disabled={disabled}
                                >
                                  以后都允许读{' '}
                                  {baseName(req.suggested_read_dir)}
                                </button>
                              )}
                              {req.tool === riftApiTool && (
                                <button
                                  className="btn secondary"
                                  onClick={() =>
                                    respond('allow', { always_rift_api: true })
                                  }
                                  disabled={disabled}
                                >
                                  这个任务以后都允许
                                </button>
                              )}
                              <span style={{ flex: 1 }} />
                              <button
                                className="btn ghost"
                                onClick={() =>
                                  respond(
                                    'deny',
                                    text.trim() ? { message: text.trim() } : {},
                                  )
                                }
                                disabled={disabled}
                              >
                                {declineText(req.tool)}
                              </button>
                            </div>
                          </div>
                        </div>
                      )}
                      {quoting.aiming && (
                        <div className="q-keys" role="status">
                          <span>
                            <kbd>↑</kbd> <kbd>↓</kbd> 换一条
                          </span>
                          <span>
                            <kbd>回车</kbd> 引用
                          </span>
                          <span>
                            <kbd>Esc</kbd> 取消
                          </span>
                        </div>
                      )}
                      <div
                        className={`box${req ? ' attached' : ''}${att.dragging ? ' dropping' : ''}`}
                        {...att.dragProps}
                      >
                        <SlashMenu
                          items={slash.items}
                          selected={slash.selected}
                          onPick={slash.pick}
                        />
                        {facts && (
                          <MentionMenu
                            mention={mention}
                            facts={facts}
                            away={bossSide!.away}
                          />
                        )}
                        {bossSide && (
                          <ProjectMenu
                            mention={mention}
                            whose={{
                              boss: bossSide.boss.name,
                              home: bossSide.boss.device,
                              devices: bossSide.boss.category?.devices,
                              away: bossSide.away,
                            }}
                          />
                        )}
                        <DraftStrip
                          drafts={att.drafts}
                          disabled={disabled}
                          onRemove={att.remove}
                        />
                        <QuoteStrip
                          quotes={quoting.quotes}
                          home={task}
                          disabled={disabled}
                          onRemove={quoting.remove}
                        />
                        {quoteNote && (
                          <div className="q-warn" role="status">
                            <Icon name="info" size={13} />
                            {quoteNote}
                          </div>
                        )}
                        <PastedStrip
                          pastes={pasted.pastes}
                          disabled={disabled}
                          onChange={setPastes}
                          onType={(p) => setText(typed(p))}
                        />
                        <Tagged
                          text={text}
                          labels={labelsOf(quoting.quotes)}
                          input={inputRef}
                        >
                          <textarea
                            ref={inputRef}
                            value={text}
                            rows={req ? 1 : 2}
                            placeholder={
                              card === 'ask'
                                ? '跳过时可以在这里补充说明'
                                : card === 'plan'
                                  ? '想怎么改计划写在这里，再点「继续完善」'
                                  : card === 'enter'
                                    ? '不用计划时可以在这里补充说明'
                                    : req?.new_project
                                      ? '哪里要改写在这里，再点「再改改」'
                                      : req
                                        ? '拒绝时可以在这里说明原因'
                                        : whole
                                          ? talkHint(whole, bossOfIt(whole))
                                          : isBoss
                                            ? bossHint(task, props.boss)
                                            : `追加指令，可粘贴或拖入图片和文件，${sendHint(sendKey)}`
                            }
                            aria-label="消息"
                            {...mention.input}
                            onPaste={req ? undefined : pasted.onPaste}
                            onKeyDown={onKeyDown}
                          />
                        </Tagged>
                        <div className="bar">
                          <div className="opts">
                            <button
                              type="button"
                              className="pick"
                              aria-label="添加附件"
                              title="添加图片或文件"
                              disabled={disabled || !!req}
                              onClick={() => void att.pick()}
                            >
                              <Icon name="paperclip" size={14} />
                            </button>
                            <button
                              type="button"
                              className="pick"
                              aria-label="引用"
                              title="引用这段或以前的对话"
                              disabled={disabled || !!req}
                              onClick={() => setPicking(true)}
                            >
                              <Icon name="quote" size={14} />
                            </button>
                            <span
                              className="pick mono shrink"
                              title={props.deviceName}
                            >
                              <Icon name="laptop" size={13} />
                              <span className="ell hide-narrow">
                                {props.deviceName}
                              </span>
                            </span>
                            <AgentModelPicker
                              className="first"
                              place={place}
                              prefs={props.prefs}
                              current={current}
                              fallback={`${agentName[task.agent]} · ${modelText}`}
                              title={pickLabel(current, place)}
                              disabled={disabled}
                              way={(p) => wayTo(task, p, place, limits)}
                              only={
                                isBoss
                                  ? {
                                      agent: task.agent,
                                      note: `总管目前只能用 ${agentName[task.agent]}。它派出去的任务可以换。`,
                                    }
                                  : undefined
                              }
                              summoned={summoned}
                              onAct={(act, agent) => {
                                if (act === 'stop') void interrupt();
                                else if (act === 'answer')
                                  follow.toBottom(true);
                                else if (act === 'background')
                                  openPanel({ kind: 'background' });
                                else props.onLogin(agent);
                              }}
                              onLimit={props.onBossSettings}
                              onPick={(p) => void run(() => switchModel(p))}
                              onEffort={(e) =>
                                takesEffort(task.agent) &&
                                void run(() =>
                                  window.rift.setEffort(
                                    task.device,
                                    task.id,
                                    e,
                                  ),
                                )
                              }
                              onManage={props.onManageAgent}
                              onNewTask={(p) => {
                                props.onNewTask(p, elsewhere());
                                // It is written on there.
                                setText('');
                                setPastes([]);
                                quoting.set([]);
                              }}
                            />
                            {!isBoss && (
                              <PickMenu
                                label="权限模式"
                                className={task.plan_mode ? 'on' : ''}
                                title={`权限：${modeName[task.permission_mode]}${task.plan_mode ? '；计划中：先写计划，你确认后再动手' : ''}`}
                                disabled={disabled}
                                items={[
                                  { kind: 'heading', label: '权限' },
                                  ...(
                                    Object.keys(modeName) as PermissionMode[]
                                  ).map(
                                    (m): PickItem => ({
                                      kind: 'radio',
                                      label: modeName[m],
                                      icon: modeIcon[m],
                                      checked: task.permission_mode === m,
                                      onPick: () =>
                                        run(() =>
                                          window.rift.setPermissionMode(
                                            task.device,
                                            task.id,
                                            m,
                                          ),
                                        ),
                                    }),
                                  ),
                                  { kind: 'divider' },
                                  {
                                    kind: 'check',
                                    label: '先出计划',
                                    hint: '先写计划，你确认后再动手',
                                    icon: 'plan',
                                    checked: !!task.plan_mode,
                                    onPick: () =>
                                      run(() =>
                                        window.rift.setPlanMode(
                                          task.device,
                                          task.id,
                                          !task.plan_mode,
                                        ),
                                      ),
                                  },
                                ]}
                              >
                                <Icon
                                  name={modeIcon[task.permission_mode]}
                                  size={14}
                                />
                                {task.plan_mode && (
                                  <Icon name="plan" size={14} />
                                )}
                              </PickMenu>
                            )}
                            <ContextMeter task={task} />
                          </div>
                          {mode === 'interrupt' ? (
                            <button
                              className="send"
                              aria-label="中断"
                              onClick={interrupt}
                              disabled={disabled}
                            >
                              <i />
                            </button>
                          ) : mode === 'queue' ? (
                            <>
                              {!firstPending && (
                                <button
                                  className="btn secondary sm"
                                  title="立刻交给正在进行的这一轮"
                                  onClick={() => send('steer')}
                                  disabled={
                                    disabled || !!req || uploading || !canSend
                                  }
                                >
                                  插话
                                  <span className="kbd">
                                    {sendKey === 'enter' ? '⌘↵' : '⌘⇧↵'}
                                  </span>
                                </button>
                              )}
                              <button
                                className="btn primary sm"
                                title="这一轮结束后再发"
                                onClick={() => send('queue')}
                                disabled={disabled || uploading || !canSend}
                              >
                                排队<span className="kbd">↵</span>
                              </button>
                            </>
                          ) : (
                            <button
                              className="send"
                              aria-label="发送"
                              onClick={() => send()}
                              disabled={disabled || !!req || !canSend}
                            >
                              <Icon name="up" size={16} />
                            </button>
                          )}
                        </div>
                      </div>
                    </>
                  )}
                </div>
              </main>
            </StepMedia.Provider>
          </MdImages.Provider>
        </MdLinks.Provider>
      )}
      {panelPlace === 'over' && panels.open && !poppedOut && (
        <button
          className="insp-shade"
          aria-label="收起右侧栏"
          onClick={() => showBeside(false)}
        />
      )}
      {(panelsOnly || (panels.open && !poppedOut)) && (
        <SidePanels
          key={task.key}
          panels={panels}
          onChange={setPanels}
          bossName={whole && '这个工作'}
          boss={
            isBoss &&
            (whole ? (
              <WorkPanel
                key={whole.key}
                w={whole}
                onWrite={write}
                onLeave={showChat}
              />
            ) : props.bossSide ? (
              <BossPanel
                side={props.bossSide}
                onTodo={props.onTodo}
                on={task.key}
                blocked={disabled ? '设备离线' : ''}
                onTalkAside={props.onTalkAside}
                quoting={{
                  has: (t) => workAt(quoting.quotes, t.id) >= 0,
                  toggle: (r) => {
                    // A window of panels stays without what is written in the other.
                    if (panelsOnly)
                      return void window.rift.panelWindows?.openTask(
                        task.key,
                        r.task.id,
                      );
                    const i = workAt(quoting.quotes, r.task.id);
                    if (i >= 0) return quoting.remove(i);
                    showChat();
                    quoteWork(r);
                  },
                  why: !online
                    ? '设备离线'
                    : req
                      ? '有一步在等你批准，处理完再引用'
                      : '',
                }}
                onLeave={showChat}
              />
            ) : (
              <div className="insp-empty">正在读取…</div>
            ))
          }
          files={files}
          reviewLoading={
            reviewOpen &&
            historyReady &&
            !complete &&
            !props.history.earlier.error
          }
          reviewError={
            reviewOpen && !complete ? props.history.earlier.error : ''
          }
          onRetryReview={props.history.retryEarlier}
          agents={agents}
          agentDetail={
            agent && (
              <MdLinks.Provider value={mdLinks}>
                <MdImages.Provider value={mdImages}>
                  <StepMedia.Provider value={stepMedia}>
                    <Detail.Provider value={detail}>
                      {/* What it does itself is not what the task waits for. */}
                      <StepWait.Provider value={undefined}>
                        <AgentDetail
                          key={agentPath.join('/')}
                          card={agent}
                          back={
                            agentPath.length > 1 ? '返回上一层' : '返回列表'
                          }
                          workdir={task.workdir}
                          onOpen={(key) => setAgentPath((p) => [...p, key])}
                          onStep={onStep}
                          onBack={() => setAgentPath((p) => p.slice(0, -1))}
                        />
                      </StepWait.Provider>
                    </Detail.Provider>
                  </StepMedia.Provider>
                </MdImages.Provider>
              </MdLinks.Provider>
            )
          }
          onOpenAgent={setAgentPath}
          background={background}
          backgroundKey={backgroundKey}
          onBackgroundKey={setBackgroundKey}
          onStop={(id) => void onStep(id, 'stop')}
          onShowAgent={openAgent}
          detail={
            <DetailView
              key={detailKey ?? ''}
              item={detailItem}
              workdir={task.workdir}
              onStep={onStep}
            />
          }
          detailName={detailName(detailItem)}
          reviewFocus={reviewFocus}
          onReviewFocused={clearReviewFocus}
          device={task.device}
          deviceName={props.deviceName}
          taskId={task.id}
          place={panelPlace}
          title={task.title}
          onFull={setFull}
          onPopOut={
            window.rift.panelWindows &&
            (() => {
              setFull(false);
              void window.rift.panelWindows?.show(
                task.key,
                carried(panels, { agentPath, backgroundKey, detailKey }),
              );
            })
          }
          onDock={() => void window.rift.panelWindows?.close(task.key)}
          width={panelPlace === 'over' ? sideWidth.over : sideWidth.width}
          handle={sideWidth.handle}
          reveal={reveal}
          onRevealed={clearReveal}
          visit={visit}
          onVisited={clearVisit}
        />
      )}
      {handover && !previewAtt && (
        <HandoverDialog
          device={task.device}
          taskId={task.id}
          of={handover}
          onWhole={setPreviewAtt}
          onClose={() => setHandover(null)}
        />
      )}
      {previewAtt && (
        <AttachmentLightbox
          device={task.device}
          taskId={task.id}
          att={previewAtt}
          onClose={() => setPreviewAtt(null)}
        />
      )}
      {!panelsOnly && !picking && (
        <SelectionBar
          root={feedRef}
          within={quotableBlocks}
          onQuote={(key, text) => quoting.quoteBlock(key, text)}
        />
      )}
      {picking && (
        <QuotePicker
          here={task}
          chats={props.chats}
          had={quoting.quotes.length}
          onQuote={(list) => {
            setPicking(false);
            quoting.add(list);
          }}
          onClose={() => {
            setPicking(false);
            inputRef.current?.focus();
          }}
        />
      )}
      {quoted && (
        <QuotedText
          q={quoted.q}
          why={quoted.why}
          onFile={() => {
            closeQuoted();
            setPreviewAtt({
              id: quoted.q.file ?? '',
              name: fileOf(quoted.q.chat ?? ''),
              mime: 'text/markdown',
              size: 0,
              kind: 'file',
            });
          }}
          onClose={closeQuoted}
        />
      )}
      {menuAt && (
        <Menu
          x={menuAt.x}
          y={menuAt.y}
          label="任务操作"
          items={
            whole
              ? workMenu(whole, {
                  onRename: () => setEditingTitle(true),
                  onArchive: () => props.onArchiveWork?.(),
                })
              : taskMenu(task, {
                  me: props.me,
                  online: props.deviceOnline,
                  onRename: () => setEditingTitle(true),
                  onAct: props.onAct,
                })
          }
          onClose={() => setMenuAt(null)}
        />
      )}
      {rewindAt !== null && (
        <RewindDialog
          device={task.device}
          taskId={task.id}
          seq={rewindAt}
          busy={rewinding}
          error={rewindErr}
          onConfirm={(kind) => void rewind(rewindAt, kind)}
          onCancel={() => !rewinding && setRewindAt(null)}
        />
      )}
      {forkAt !== null && (
        <ForkDialog
          device={task.device}
          taskId={task.id}
          busy={forking}
          onConfirm={(wt) => void fork(forkAt, wt)}
          onCancel={() => !forking && setForkAt(null)}
        />
      )}
    </StepWait.Provider>
  );
}
