import { type ReactNode, useEffect, useMemo, useRef, useState } from 'react';
import { agentName, agentShort, modeName } from '../../shared/format';
import { Icon, type IconName } from './Icon';
import {
  back,
  currentStep,
  enterAgent,
  findAgent,
  openAgent,
  type Side,
  toggleChanges,
} from './drawer';
import { useFollow } from './follow';
import { Markdown } from './Markdown';
import { composerMode, QueueList } from './Queue';
import { useSideWidth } from './SideHandle';
import { SlashMenu, useSlash } from './SlashMenu';
import { TitleEditor } from './TitleEditor';
import {
  type AgentCard,
  type Block,
  changes,
  conversation,
  type DeviceTask,
  isLive,
  pendingRequests,
  permissionTitle,
  queueOf,
  requestDetail,
  type RunState,
  runText,
  type Step,
  stepsSummary,
  toolLabel,
} from '../../shared/state';
import type { Event, PermissionMode, SendMode } from '../../shared/types';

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

// Only commands and sub-agents can be stopped or moved to the background on their own.
const controllable = (tool: string) =>
  tool === 'Bash' || tool === 'Agent' || tool === 'Task';

function RunStatus({ state }: { state: RunState }) {
  return (
    <span className={`run ${state}`}>
      {isLive(state) ? (
        <span className="spin" aria-hidden />
      ) : (
        state === 'done' && <Icon name="check" size={12} />
      )}
      {runText(state)}
    </span>
  );
}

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
  const command = step.tool === 'Bash' ? String(step.input.command ?? '') : '';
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

// AgentRow is a sub-agent call; clicking it opens the sub-agent's conversation in the side drawer.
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

type BlocksProps = {
  items: Block[];
  workdir: string;
  onOpen: (key: string) => void;
  onStep: OnStep;
};

function Blocks({ items, workdir, onOpen, onStep }: BlocksProps) {
  return items.map((b) => {
    switch (b.kind) {
      case 'user':
        return (
          <div key={b.key} className="me">
            {b.text}
          </div>
        );
      case 'say':
        return (
          <div key={b.key} className="say md">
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

// AgentDrawer shows one sub-agent's whole conversation: its instructions, what it did and said, and
// the result it handed back.
function AgentDrawer(props: {
  card: AgentCard;
  nested: boolean;
  workdir: string;
  onOpen: (key: string) => void;
  onStep: OnStep;
  onBack: () => void;
  onClose: () => void;
  width: number;
  handle: ReactNode;
}) {
  const { card, workdir } = props;
  const now = isLive(card.state) ? currentStep(card.items) : null;
  const feedRef = useRef<HTMLDivElement>(null);
  const follow = useFollow(feedRef, card, card.key);
  return (
    <aside
      className="insp"
      aria-label="子 agent"
      style={{ width: props.width }}
    >
      {props.handle}
      <div className="itabs">
        {props.nested && (
          <button className="ibtn" onClick={props.onBack}>
            <Icon name="back" />
            返回上一层
          </button>
        )}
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
        <button className="ibtn icon" aria-label="关闭" onClick={props.onClose}>
          <Icon name="close" />
        </button>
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
    </aside>
  );
}

export function TaskView(props: {
  task: DeviceTask;
  // Name of the device running the task; '本机' for this one.
  deviceName: string;
  events: Event[];
  online: boolean;
  everConnected: boolean;
  onRename: (title: string) => void;
}) {
  const { task, events, online } = props;
  const [editingTitle, setEditingTitle] = useState(false);
  const items = useMemo(() => conversation(events), [events]);
  const pending = useMemo(() => pendingRequests(events), [events]);
  const queue = useMemo(() => queueOf(events), [events]);
  const changed = useMemo(
    () => changes(events, task.workdir),
    [events, task.workdir],
  );
  const [side, setSide] = useState<Side>(null);
  const sideWidth = useSideWidth();
  const agent = side?.kind === 'agent' ? findAgent(items, side.path) : null;
  const [file, setFile] = useState(0);
  const [text, setText] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const feedRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const req = pending[0];
  const active = task.status === 'running' || task.status === 'waiting';

  useEffect(() => {
    setText('');
    setError('');
    setFile(0);
    setSide((s) => (s?.kind === 'agent' ? null : s));
    inputRef.current?.focus();
  }, [task.id]);

  useEffect(() => {
    if (side?.kind === 'agent' && !agent) setSide(null);
  }, [side, agent]);

  useEffect(() => {
    if (side?.kind !== 'agent') return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !e.isComposing) setSide(null);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [side?.kind]);

  const follow = useFollow(feedRef, items, task.id);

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
    extra: { always_prefix?: string; message?: string } = {},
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
    if (!t) return;
    const ok = await run(() =>
      window.rift.send(task.device, task.id, {
        text: t,
        client_msg_id: crypto.randomUUID(),
        ...(mode ? { mode } : {}),
      }),
    );
    if (ok) {
      setText('');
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
  const mode =
    req && text.trim() ? 'send' : composerMode(active, !!text.trim());

  const onStep: OnStep = async (id, action) => {
    setError('');
    const r = await window.rift.stepAction(task.device, task.id, id, action);
    if (!r.ok)
      setError(
        `${action === 'stop' ? '没能终止' : '没能转到后台'}：${r.error ?? '操作失败'}`,
      );
  };

  const onKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing || slash.onKeyDown(e)) return;
    if (e.key === 'Enter' && e.metaKey && req) {
      e.preventDefault();
      void respond('allow');
    } else if (e.key === 'Enter' && (e.metaKey || e.ctrlKey) && !req) {
      e.preventDefault();
      if (mode === 'queue') void send('steer');
    } else if (e.key === 'Enter' && !e.shiftKey && !req) {
      e.preventDefault();
      void send(mode === 'queue' ? 'queue' : undefined);
    }
  };

  useEffect(() => {
    if (!req) return;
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
  const current = changed[Math.min(file, changed.length - 1)];

  return (
    <>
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
            className={`hbtn${side?.kind === 'changes' ? ' on' : ''}`}
            onClick={() => setSide(toggleChanges)}
          >
            <Icon name="panel" />
            改动 <span className="tnum">{changed.length}</span>
          </button>
          {active && (
            <button className="hbtn" onClick={interrupt} disabled={disabled}>
              <Icon name="square" size={12} />
              中断
            </button>
          )}
        </div>
        {!online && props.everConnected && (
          <div className="banner-d" role="status">
            <span className="spin" />
            <span>
              <b>本机后台服务 riftd 没有响应</b>，正在重连…
              任务记录不会丢，恢复后自动补齐这段时间的输出。一直连不上的话，退出
              Rift 再打开，它会重新启动后台服务。
            </span>
          </div>
        )}
        <div className={`feed${online ? '' : ' dim'}`} ref={feedRef}>
          <div className="col">
            <Blocks
              items={items}
              workdir={task.workdir}
              onOpen={(key) => setSide(openAgent(key))}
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
          {error && (
            <div className="form-err" role="alert">
              {error}
            </div>
          )}
          <QueueList queue={queue} disabled={disabled} actions={queueActions} />
          {req && (
            <div className="dock-perm" role="region" aria-label="权限确认">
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
                <div className="code">{requestDetail(req, task.workdir)}</div>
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
          <div className={`box${req ? ' attached' : ''}`}>
            <SlashMenu
              items={slash.items}
              selected={slash.selected}
              onPick={slash.pick}
            />
            <textarea
              ref={inputRef}
              value={text}
              rows={req ? 1 : 2}
              placeholder={req ? '拒绝时可以在这里说明原因' : '追加指令…'}
              aria-label="消息"
              onChange={(e) => setText(e.target.value)}
              onKeyDown={onKeyDown}
            />
            <div className="bar">
              <span className="pick mono">
                <Icon name="laptop" size={13} />
                {props.deviceName}
              </span>
              <span className="pick">{agentName[task.agent]}</span>
              <label className="pick">
                <Icon name="shield" size={13} />
                <select
                  className="pick"
                  style={{ padding: 0 }}
                  aria-label="权限"
                  value={task.permission_mode}
                  disabled={disabled}
                  onChange={(e) =>
                    run(() =>
                      window.rift.setPermissionMode(
                        task.device,
                        task.id,
                        e.target.value as PermissionMode,
                      ),
                    )
                  }
                >
                  {(Object.keys(modeName) as PermissionMode[]).map((m) => (
                    <option key={m} value={m}>
                      {modeName[m]}
                    </option>
                  ))}
                </select>
              </label>
              <span className="grow" />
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
                  <button
                    className="btn secondary sm"
                    title="立刻交给正在进行的这一轮"
                    onClick={() => send('steer')}
                    disabled={disabled || !!req}
                  >
                    插话<span className="kbd">⌘↵</span>
                  </button>
                  <button
                    className="btn primary sm"
                    title="这一轮结束后再发"
                    onClick={() => send('queue')}
                    disabled={disabled}
                  >
                    排队<span className="kbd">↵</span>
                  </button>
                </>
              ) : (
                <button
                  className="send"
                  aria-label="发送"
                  onClick={() => send()}
                  disabled={disabled || !!req || !text.trim()}
                >
                  <Icon name="up" size={16} />
                </button>
              )}
            </div>
          </div>
        </div>
      </main>
      {agent && side?.kind === 'agent' && (
        <AgentDrawer
          card={agent}
          nested={side.path.length > 1}
          workdir={task.workdir}
          onOpen={(key) => setSide((s) => enterAgent(s, key))}
          onStep={onStep}
          onBack={() => setSide(back)}
          onClose={() => setSide(null)}
          width={sideWidth.width}
          handle={sideWidth.handle}
        />
      )}
      {side?.kind === 'changes' && (
        <aside
          className="insp"
          aria-label="改动"
          style={{ width: sideWidth.width }}
        >
          {sideWidth.handle}
          <div className="itabs">
            <span className="itab">
              改动 <span className="tnum">{changed.length}</span>
            </span>
          </div>
          {changed.length === 0 ? (
            <div className="insp-empty">这个任务还没有改动文件</div>
          ) : (
            <>
              <div className="files">
                {changed.map((c, i) => (
                  <button
                    key={c.path}
                    className={`f${c === current ? ' on' : ''}`}
                    onClick={() => setFile(i)}
                  >
                    <Icon name="pen" size={13} />
                    <span className="p">{c.path}</span>
                    <span className="add tnum">+{c.added}</span>
                    {c.removed > 0 && (
                      <span className="del tnum">−{c.removed}</span>
                    )}
                  </button>
                ))}
              </div>
              <div className="diff">
                {current?.lines.map((l, i) => (
                  <div
                    key={i}
                    className={l.sign === '+' ? 'p' : l.sign === '-' ? 'm' : ''}
                  >
                    <span className={l.sign === '+' ? 'add' : 'del'}>
                      {l.sign === '-' ? '−' : l.sign}
                    </span>
                    <span>{l.text}</span>
                  </div>
                ))}
              </div>
            </>
          )}
        </aside>
      )}
    </>
  );
}
