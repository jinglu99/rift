import {
  createContext,
  useCallback,
  useContext,
  useEffect,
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
import { agentName, agentShort, modeName } from '../../shared/format';
import { AskCard, AskStepBody } from './AskCard';
import {
  AttachmentLightbox,
  fetchAttachment,
  DraftStrip,
  MessageAttachments,
  useDraftAttachments,
} from './AttachmentViews';
import {
  canSendMessage,
  hasUploading,
  readyAttachmentIds,
} from './attachments';
import { EnterPlanCard } from './EnterPlanCard';
import { Icon, type IconName } from './Icon';
import { useFollow } from './follow';
import { jumpTarget } from './search';
import { Markdown, MdImages, MdLinks } from './Markdown';
import { cachedLoader, imageLoader } from './mdimage';
import { existsLoader } from './pathlinks';
import { isLocalUrl } from './panels/browser';
import { isWeb } from './platform';
import type { Reveal } from './panels/files';
import { agentList, currentStep, findAgent } from './panels/agents';
import { backgroundList } from './panels/background';
import { SidePanels } from './panels/SidePanels';
import { showPanel, togglePanels } from './panels/state';
import { usePanels } from './panels/usePanels';
import { PickMenu, type PickItem } from './PickMenu';
import { PlanCard, PlanStepBody } from './PlanCard';
import { composerMode, QueueList } from './Queue';
import { RunStatus } from './RunStatus';
import { useSideWidth } from './SideHandle';
import { SlashMenu, useSlash } from './SlashMenu';
import { TitleEditor } from './TitleEditor';
import { reviewFiles } from '../../shared/review';
import {
  type AgentCard,
  type Block,
  conversation,
  type DeviceTask,
  isLive,
  type InitBlock,
  initPending,
  pendingRequests,
  permissionTitle,
  queueOf,
  requestDetail,
  retryNotice,
  type RunState,
  runText,
  type Step,
  stepsSummary,
  toolLabel,
} from '../../shared/state';
import type {
  Answers,
  AttachmentRef,
  Event,
  Info,
  PermissionMode,
  SendMode,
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
type OnStep = (id: string, action: StepAction) => void;

// StepMedia lets steps anywhere in a task, sub-agents included, show the images a tool returned.
const StepMedia = createContext<{
  device: string;
  taskId: string;
  onOpen: (att: AttachmentRef) => void;
} | null>(null);

// Only commands and sub-agents can be stopped or moved to the background on their own.
// An image the agent delivered is known only by its id until riftd sends it.
const deliveredImage = (id: string, alt: string): AttachmentRef => ({
  id,
  name: alt || '图片',
  mime: '',
  size: 0,
  kind: 'image',
});

const controllable = (tool: string) =>
  tool === 'Bash' || tool === 'Agent' || tool === 'Task';

// StepActions are the stop and background buttons of a running command or sub-agent.
function StepActions(props: {
  id: string;
  tool: string;
  state: RunState;
  onStep: OnStep;
}) {
  if (!props.id || !controllable(props.tool) || !isLive(props.state))
    return null;
  const act = (action: StepAction) => (e: React.MouseEvent) => {
    // The buttons sit inside a <summary>; a click must not fold the row.
    e.preventDefault();
    e.stopPropagation();
    props.onStep(props.id, action);
  };
  return (
    <span className="step-acts">
      <button className="sbtn" onClick={act('stop')}>
        终止
      </button>
      {props.state === 'running' && (
        <button className="sbtn" onClick={act('background')}>
          转到后台
        </button>
      )}
    </span>
  );
}

function StepRow({
  step,
  workdir,
  onStep,
}: {
  step: Step;
  workdir: string;
  onStep: OnStep;
}) {
  const media = useContext(StepMedia);
  const command = step.tool === 'Bash' ? String(step.input.command ?? '') : '';
  if (step.tool === askTool || step.tool === planTool)
    return (
      <details className="tool">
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
    <details className="tool">
      <summary>
        <Icon name={toolIcon(step.tool)} />
        <span className="n grow">
          {toolLabel(step.tool, step.input, workdir)}
        </span>
        {step.denied ? (
          <span className="denied">{step.denied}</span>
        ) : (
          <RunStatus state={step.state} />
        )}
        <StepActions
          id={step.id}
          tool={step.tool}
          state={step.state}
          onStep={onStep}
        />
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

// StepsRow folds consecutive tool calls into one line; a lone step is shown as itself.
function StepsRow({
  steps,
  workdir,
  onStep,
}: {
  steps: Step[];
  workdir: string;
  onStep: OnStep;
}) {
  if (steps.length === 1)
    return <StepRow step={steps[0]} workdir={workdir} onStep={onStep} />;
  const current = steps[steps.length - 1];
  const tools = new Set(steps.map((s) => s.tool));
  const live = steps.filter((s) => isLive(s.state)).length;
  return (
    <details className="tool tool-group">
      <summary>
        <Icon name={tools.size === 1 ? toolIcon(current.tool) : 'tool'} />
        <span className="n grow">
          {current.state === 'running'
            ? toolLabel(current.tool, current.input, workdir)
            : stepsSummary(steps)}
        </span>
        {live > 0 && (
          <>
            <span className="cnt tnum">{live} 个运行中</span>
            <span className="spin" aria-label="进行中" />
          </>
        )}
        <Icon name="chevron" />
      </summary>
      <div className="sub">
        {steps.map((s) => (
          <StepRow key={s.key} step={s} workdir={workdir} onStep={onStep} />
        ))}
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
  return (
    <div className="agent">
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
    </div>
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
};

function Blocks({
  items,
  workdir,
  device,
  taskId,
  onOpenAttachment,
  onOpen,
  onStep,
}: BlocksProps) {
  return items.map((b) => {
    switch (b.kind) {
      case 'user':
        return (
          <div key={b.key} className="me" data-key={b.key}>
            {b.attachments &&
              b.attachments.length > 0 &&
              taskId &&
              onOpenAttachment && (
                <MessageAttachments
                  device={device ?? ''}
                  taskId={taskId}
                  attachments={b.attachments}
                  onOpen={onOpenAttachment}
                />
              )}
            {b.text && <div className="me-text">{b.text}</div>}
          </div>
        );
      case 'say':
        return (
          <div key={b.key} className="say md" data-key={b.key}>
            <Markdown text={b.text} />
          </div>
        );
      case 'error':
        return (
          <div key={b.key} className="err-line" role="alert">
            <Icon name="alert" />
            {b.text}
          </div>
        );
      case 'note':
        return (
          <div key={b.key} className="note">
            {b.text}
          </div>
        );
      case 'steps':
        return (
          <StepsRow
            key={b.key}
            steps={b.steps}
            workdir={workdir}
            onStep={onStep}
          />
        );
      case 'agent':
        return (
          <AgentRow key={b.key} card={b} onOpen={onOpen} onStep={onStep} />
        );
      case 'init':
        return <InitRow key={b.key} block={b} />;
    }
  });
}

// ToLatest floats at the bottom of a feed the reader has scrolled up in.
function ToLatest(props: { unread: boolean; onClick: () => void }) {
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
function AgentDetail(props: {
  card: AgentCard;
  nested: boolean;
  workdir: string;
  onOpen: (key: string) => void;
  onStep: OnStep;
  onBack: () => void;
}) {
  const { card, workdir } = props;
  const now = isLive(card.state) ? currentStep(card.items) : null;
  const feedRef = useRef<HTMLDivElement>(null);
  const follow = useFollow(feedRef, card, card.key);
  return (
    <>
      <div className="adhead">
        <button className="ibtn" onClick={props.onBack}>
          <Icon name="back" />
          {props.nested ? '返回上一层' : '返回列表'}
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

export function TaskView(props: {
  task: DeviceTask;
  // Name of the device running the task; '本机' for this one.
  deviceName: string;
  // Where the agent runs: the execution device itself, or another device (remote).
  agentHost: { name: string; info: Info | null; remote: boolean };
  events: Event[];
  online: boolean;
  everConnected: boolean;
  onRename: (title: string) => void;
  // A search hit to scroll to; n changes for every jump, even to the same message.
  focus?: { seq: number; n: number };
}) {
  const { task, events, online } = props;
  const models = modelsOf(props.agentHost.info, task.agent);
  const { choices: modelChoices, text: modelText } = listModels(
    models,
    task.model || undefined,
  );
  const [editingTitle, setEditingTitle] = useState(false);
  const items = useMemo(() => conversation(events), [events]);
  const pending = useMemo(() => pendingRequests(events), [events]);
  const queue = useMemo(() => queueOf(events), [events]);
  const files = useMemo(
    () => reviewFiles(events, task.workdir),
    [events, task.workdir],
  );
  const agents = useMemo(() => agentList(items), [items]);
  const background = useMemo(() => backgroundList(items), [items]);
  const [panels, setPanels] = usePanels(task.device, task.id);
  const [agentPath, setAgentPath] = useState<string[]>([]);
  const sideWidth = useSideWidth();
  const agent = findAgent(items, agentPath);
  const [text, setText] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [previewAtt, setPreviewAtt] = useState<AttachmentRef | null>(null);
  const mdImages = useMemo(
    () => ({
      workdir: task.workdir,
      loader: imageLoader((rel) =>
        window.rift.readFile(task.device, task.id, rel),
      ),
      attachments: cachedLoader((aid) =>
        fetchAttachment(task.device, task.id, deliveredImage(aid, '')).then(
          (r) => (r.data?.kind === 'image' ? r.data.src : null),
        ),
      ),
      openAttachment: (aid: string, alt: string) =>
        setPreviewAtt(deliveredImage(aid, alt)),
    }),
    [task.device, task.id, task.workdir],
  );
  const [reveal, setReveal] = useState<Reveal | null>(null);
  const [visit, setVisit] = useState<string | null>(null);
  const clearReveal = useCallback(() => setReveal(null), []);
  const clearVisit = useCallback(() => setVisit(null), []);
  const mdLinks = useMemo(
    () => ({
      workdir: task.workdir,
      exists: existsLoader((rel) =>
        window.rift
          .listFiles(task.device, task.id, rel)
          .then((r) => (r.ok ? r.data : null)),
      ),
      openPath: (ref: Reveal) => {
        setReveal({ rel: ref.rel, kind: ref.kind, line: ref.line });
        setPanels((p) => showPanel(p, 'files'));
      },
      openUrl: (url: string, external?: boolean) => {
        if (!external && task.device === '' && isLocalUrl(url)) {
          setVisit(url);
          setPanels((p) => showPanel(p, 'browser'));
        } else void window.rift.openExternal(url);
      },
    }),
    [task.device, task.id, task.workdir, setPanels],
  );
  const stepMedia = useMemo(
    () => ({ device: task.device, taskId: task.id, onOpen: setPreviewAtt }),
    [task.device, task.id],
  );
  const att = useDraftAttachments(task.device, task.id, setError);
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
          : 'perm';
  const active = task.status === 'running' || task.status === 'waiting';
  // Until the first message reaches the agent only queueing works (decision 0040).
  const firstPending = useMemo(() => initPending(events), [events]);
  const retry = useMemo(
    () => retryNotice(events, task.status),
    [events, task.status],
  );
  const retryInit = firstPending && !active;

  useEffect(() => {
    setText('');
    setError('');
    setAgentPath([]);
    setPreviewAtt(null);
    inputRef.current?.focus();
  }, [task.id]);

  useEffect(() => {
    if (agentPath.length > 0 && !agent) setAgentPath([]);
  }, [agentPath, agent]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.isComposing || e.defaultPrevented) return;
      if (e.key === 'd' && e.metaKey && !e.shiftKey && !e.altKey) {
        e.preventDefault();
        setPanels((p) => showPanel(p, 'review'));
      } else if (
        e.key === 'Escape' &&
        !(e.target instanceof HTMLTextAreaElement) &&
        !(e.target instanceof HTMLInputElement)
      ) {
        setPanels((p) => (p.open ? { ...p, open: false } : p));
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  const openAgent = (path: string[]) => {
    setAgentPath(path);
    setPanels((p) => showPanel(p, 'agents'));
  };

  const follow = useFollow(feedRef, items, task.id);
  const { stay } = follow;
  const jumped = useRef(0);

  useEffect(() => {
    const f = props.focus;
    if (!f || jumped.current === f.n) return;
    const key = jumpTarget(items, f.seq);
    const el =
      key === null
        ? null
        : feedRef.current?.querySelector<HTMLElement>(
            `[data-key="${CSS.escape(key)}"]`,
          );
    if (!el) return;
    jumped.current = f.n;
    stay();
    el.scrollIntoView({ block: 'center' });
    el.classList.add('msg-flash');
    setTimeout(() => el.classList.remove('msg-flash'), 1600);
  }, [props.focus, items, stay]);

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

  const respond = (
    decision: 'allow' | 'deny',
    extra: { always_prefix?: string; message?: string; answers?: Answers } = {},
  ) =>
    req &&
    run(() =>
      window.rift.respond(task.device, task.id, req.request_id ?? '', {
        decision,
        ...extra,
      }),
    ).then((ok) => {
      if (ok && decision === 'deny') setText('');
    });

  const send = async (mode?: SendMode) => {
    const t = text.trim();
    const ids = readyAttachmentIds(att.drafts);
    if (hasUploading(att.drafts) || (!t && ids.length === 0)) return;
    const ok = await run(() =>
      window.rift.send(task.device, task.id, {
        text: t,
        client_msg_id: crypto.randomUUID(),
        ...(mode ? { mode } : {}),
        ...(ids.length > 0 ? { attachment_ids: ids } : {}),
      }),
    );
    if (ok) {
      setText('');
      att.reset();
      follow.toBottom();
    }
  };

  const slash = useSlash(
    { device: task.device, agent: task.agent, workdir: task.workdir },
    text,
    setText,
  );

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
  const hasInput = text.trim() !== '' || readyIds.length > 0;
  const canSend = canSendMessage(text, att.drafts);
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
  const rerunInit = () =>
    run(() => window.rift.retryInitScript(task.device, task.id));

  const onKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing || slash.onKeyDown(e)) return;
    if (e.key === 'Enter' && e.metaKey && req) {
      e.preventDefault();
      // The question card submits itself once every question is answered.
      if (card !== 'ask') void respond('allow');
    } else if (e.key === 'Enter' && (e.metaKey || e.ctrlKey) && !req) {
      e.preventDefault();
      if (mode === 'queue' && !firstPending) void send('steer');
    } else if (e.key === 'Enter' && !e.shiftKey && !req) {
      e.preventDefault();
      void send(mode === 'queue' ? 'queue' : undefined);
    }
  };

  useEffect(() => {
    if (!req || card === 'ask') return;
    const onKey = (e: KeyboardEvent) => {
      if (
        e.key === 'Enter' &&
        e.metaKey &&
        document.activeElement !== inputRef.current
      ) {
        e.preventDefault();
        void respond('allow');
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  const disabled = busy || !online;

  return (
    <>
      <MdLinks.Provider value={mdLinks}>
        <MdImages.Provider value={mdImages}>
          <StepMedia.Provider value={stepMedia}>
            <main className="main">
              <div className="head">
                {editingTitle ? (
                  <TitleEditor
                    className="title-input"
                    value={task.title}
                    onSave={props.onRename}
                    onClose={() => setEditingTitle(false)}
                  />
                ) : (
                  <span
                    className="title"
                    title="双击改名"
                    onDoubleClick={() => setEditingTitle(true)}
                  >
                    {task.title}
                  </span>
                )}
                <span className="chip">{agentShort[task.agent]}</span>
                <span className="route grow">
                  <Icon name="laptop" size={12} />
                  {props.deviceName} · {task.workdir}
                </span>
                <button
                  className={`hbtn icon${panels.open ? ' on' : ''}`}
                  aria-label="右侧栏"
                  aria-pressed={panels.open}
                  title={panels.open ? '收起右侧栏' : '打开右侧栏'}
                  onClick={() => setPanels(togglePanels)}
                >
                  <Icon name="panel" />
                </button>
                {active && (
                  <button
                    className="hbtn"
                    onClick={interrupt}
                    disabled={disabled}
                  >
                    <Icon name="square" size={12} />
                    中断
                  </button>
                )}
              </div>
              {!online && props.everConnected && (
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
              <div className={`feed${online ? '' : ' dim'}`} ref={feedRef}>
                <div className="col">
                  <Blocks
                    items={items}
                    workdir={task.workdir}
                    device={task.device}
                    taskId={task.id}
                    onOpenAttachment={setPreviewAtt}
                    onOpen={(key) => openAgent([key])}
                    onStep={onStep}
                  />
                </div>
                {follow.away && (
                  <ToLatest
                    unread={follow.unread}
                    onClick={() => follow.toBottom(true)}
                  />
                )}
              </div>
              <div className="composer">
                {chatReadOnly(task) ? (
                  <div className="chat-ro meta">{chatReadOnlyNote}</div>
                ) : (
                  <>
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
                    <QueueList
                      queue={queue}
                      disabled={disabled}
                      actions={queueActions}
                    />
                    {req && card === 'ask' && (
                      <AskCard
                        key={req.request_id}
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
                            {permissionTitle(req.tool ?? '')}
                            <small>
                              任务暂停中，等你决定
                              {pending.length > 1
                                ? `（还有 ${pending.length - 1} 个）`
                                : ''}
                            </small>
                          </div>
                          <div className="code">
                            {requestDetail(req, task.workdir)}
                          </div>
                          <div className="acts">
                            <button
                              className="btn primary"
                              onClick={() => respond('allow')}
                              disabled={disabled}
                            >
                              批准<span className="kbd">⌘↵</span>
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
                              拒绝并说明…
                            </button>
                          </div>
                        </div>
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
                      <DraftStrip
                        drafts={att.drafts}
                        disabled={disabled}
                        onRemove={att.remove}
                      />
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
                                : req
                                  ? '拒绝时可以在这里说明原因'
                                  : '追加指令，可粘贴或拖入图片和文件…'
                        }
                        aria-label="消息"
                        onChange={(e) => setText(e.target.value)}
                        onPaste={req ? undefined : att.onPaste}
                        onKeyDown={onKeyDown}
                      />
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
                          <span
                            className="pick mono shrink"
                            title={props.deviceName}
                          >
                            <Icon name="laptop" size={13} />
                            <span className="ell hide-narrow">
                              {props.deviceName}
                            </span>
                          </span>
                          {props.agentHost.remote && (
                            <span
                              className="pick mono shrink"
                              title="Agent 在这台设备上运行，文件和命令仍在执行设备上"
                            >
                              <span className="ell">
                                Agent：{props.agentHost.name}
                              </span>
                            </span>
                          )}
                          {models.length > 0 ? (
                            <PickMenu
                              label="Agent 和模型"
                              className="shrink first"
                              title={`${agentName[task.agent]} · ${modelText}`}
                              disabled={disabled}
                              items={[
                                {
                                  kind: 'heading',
                                  label: agentName[task.agent],
                                },
                                ...modelChoices.map(
                                  (m): PickItem => ({
                                    kind: 'radio',
                                    label: m.label,
                                    checked: (task.model ?? '') === m.id,
                                    onPick: () =>
                                      run(() =>
                                        window.rift.setModel(
                                          task.device,
                                          task.id,
                                          m.id,
                                        ),
                                      ),
                                  }),
                                ),
                              ]}
                            >
                              <span className="ell">
                                <span className="hide-tiny">
                                  <span className="long">
                                    {agentName[task.agent]}
                                  </span>
                                  <span className="short">
                                    {agentShort[task.agent]}
                                  </span>
                                  {' · '}
                                </span>
                                {modelText}
                              </span>
                              <span className="hide-tiny">
                                <Icon name="down" size={11} />
                              </span>
                            </PickMenu>
                          ) : (
                            <span
                              className="pick shrink"
                              title={`${agentName[task.agent]} · ${modelText}`}
                            >
                              <span className="ell">
                                {agentName[task.agent]}
                                {task.model && ` · ${task.model}`}
                              </span>
                            </span>
                          )}
                          <PickMenu
                            label="权限模式"
                            className={task.plan_mode ? 'on' : ''}
                            title={`权限：${modeName[task.permission_mode]}${task.plan_mode ? '；计划中：Claude 先写计划，你确认后再动手' : ''}`}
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
                              ...(task.agent === 'claude-code'
                                ? ([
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
                                  ] satisfies PickItem[])
                                : []),
                            ]}
                          >
                            <Icon
                              name={modeIcon[task.permission_mode]}
                              size={14}
                            />
                            {task.plan_mode && <Icon name="plan" size={14} />}
                          </PickMenu>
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
                                插话<span className="kbd">⌘↵</span>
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
      {panels.open && (
        <SidePanels
          key={task.key}
          panels={panels}
          onChange={setPanels}
          files={files}
          agents={agents}
          agentDetail={
            agent && (
              <MdLinks.Provider value={mdLinks}>
                <MdImages.Provider value={mdImages}>
                  <StepMedia.Provider value={stepMedia}>
                    <AgentDetail
                      key={agentPath.join('/')}
                      card={agent}
                      nested={agentPath.length > 1}
                      workdir={task.workdir}
                      onOpen={(key) => setAgentPath((p) => [...p, key])}
                      onStep={onStep}
                      onBack={() => setAgentPath((p) => p.slice(0, -1))}
                    />
                  </StepMedia.Provider>
                </MdImages.Provider>
              </MdLinks.Provider>
            )
          }
          onOpenAgent={setAgentPath}
          background={background}
          onStop={(id) => void onStep(id, 'stop')}
          onShowAgent={openAgent}
          device={task.device}
          taskId={task.id}
          width={sideWidth.width}
          handle={sideWidth.handle}
          reveal={reveal}
          onRevealed={clearReveal}
          visit={visit}
          onVisited={clearVisit}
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
    </>
  );
}
