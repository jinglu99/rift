import { useEffect, useRef, useState } from 'react';
import {
  agentHosts,
  engines,
  modelLabel,
  modelsOf,
} from '../../shared/agentchoice';
import { sortDevices } from '../../shared/devices';
import {
  pickQuota,
  providerTaskFields,
  quotaChoices,
  quotaProblem,
} from '../../shared/providers';
import { agentName, modeName } from '../../shared/format';
import { DraftStrip, useDraftAttachments } from './AttachmentViews';
import {
  canSendMessage,
  hasUploading,
  readyAttachmentIds,
} from './attachments';
import { Icon } from './Icon';
import { isWeb, noDeviceOnline } from './platform';
import { ProjectIcon } from './ProjectIcon';
import { SlashMenu, useSlash } from './SlashMenu';
import { projectLabels, sortProjects } from '../../shared/projects';
import { CHAT, defaultPick } from '../../shared/chat';
import type { DeviceTask } from '../../shared/state';
import type {
  AgentKind,
  Device,
  Info,
  PermissionMode,
  Project,
  ProvidersView,
  Task,
} from '../../shared/types';

// '' is this device; others are addressed by device ID through the local riftd.
// mine is false for devices shared by someone else, where riftd refuses chats.
type Choice = { id: string; name: string; info: Info | null; mine: boolean };

export function choices(
  info: Info | null,
  devices: Device[],
  local = !isWeb(),
): Choice[] {
  const remote = sortDevices(devices)
    .filter((d) => d.online && !d.local)
    .map((d) => ({
      id: d.info.device_id,
      name: d.info.name,
      info: d.info,
      mine: d.mine !== false,
    }));
  // Without a device of its own, the web app opens on the user's own devices before shared ones.
  if (!local)
    return [...remote.filter((c) => c.mine), ...remote.filter((c) => !c.mine)];
  return [{ id: '', name: info?.name ?? '本机', info, mine: true }, ...remote];
}

const NONE: Project[] = [];

// ProjectPicker is a drawn dropdown so each option can show the project's icon.
function ProjectPicker(props: {
  projects: Project[];
  // Offers "对话" first; its value is CHAT.
  chat: boolean;
  value: string;
  empty: string;
  onPick: (path: string) => void;
  onAdd?: () => void;
  onManage: () => void;
}) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const labels = projectLabels(props.projects);
  const current = props.projects.find((p) => p.path === props.value);

  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    const esc = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false);
    document.addEventListener('mousedown', close);
    document.addEventListener('keydown', esc);
    return () => {
      document.removeEventListener('mousedown', close);
      document.removeEventListener('keydown', esc);
    };
  }, [open]);

  const pick = (fn: () => void) => {
    setOpen(false);
    fn();
  };

  return (
    <div className="fld ppick" ref={ref}>
      <span className="fl">项目</span>
      <button
        type="button"
        className="fv"
        aria-label="项目"
        aria-haspopup="listbox"
        aria-expanded={open}
        title={current?.path}
        onClick={() => setOpen((o) => !o)}
      >
        {props.value === CHAT ? (
          <>
            <Icon name="message" size={16} />
            <span className="fv">对话</span>
          </>
        ) : current ? (
          <>
            <ProjectIcon name={current.name} size={16} />
            <span className="fv">{labels.get(current.path)}</span>
          </>
        ) : (
          <span className="fv">{props.empty}</span>
        )}
      </button>
      {open && (
        <div className="slash" role="listbox" aria-label="选择项目">
          {props.chat && (
            <div
              role="option"
              aria-selected={props.value === CHAT}
              className={`slash-row${props.value === CHAT ? ' on' : ''}`}
              title="不用选项目，Rift 为这个对话新建一个文件夹"
              onClick={() => pick(() => props.onPick(CHAT))}
            >
              <Icon name="message" size={16} />
              <span className="slash-name">对话</span>
            </div>
          )}
          {sortProjects(props.projects).map((p) => (
            <div
              key={p.path}
              role="option"
              aria-selected={p.path === props.value}
              className={`slash-row${p.path === props.value ? ' on' : ''}`}
              title={p.path}
              onClick={() => pick(() => props.onPick(p.path))}
            >
              <ProjectIcon name={p.name} size={16} />
              <span className="slash-name">{labels.get(p.path)}</span>
            </div>
          ))}
          {props.onAdd && (
            <div
              role="option"
              aria-selected={false}
              className="slash-row"
              onClick={() => pick(props.onAdd!)}
            >
              <span className="slash-hint">添加项目…</span>
            </div>
          )}
          <div
            role="option"
            aria-selected={false}
            className="slash-row"
            onClick={() => pick(props.onManage)}
          >
            <span className="slash-hint">管理项目…</span>
          </div>
        </div>
      )}
    </div>
  );
}

export function NewTask(props: {
  info: Info | null;
  devices: Device[];
  online: boolean;
  // False while settings covers it; providers are read again when it comes back, as they may have changed there.
  shown: boolean;
  // Projects per device ('' is this one), loaded by App; onProjects reloads one device.
  projects: Record<string, Project[] | undefined>;
  // All known tasks, for defaulting to "对话" when the device's latest new task was one.
  tasks: DeviceTask[];
  onProjects: (device: string) => Promise<Project[] | null>;
  onCreated: (t: Task, device: string) => void;
  // Device and project chosen up front, e.g. from a sidebar group's new task button.
  initial?: { device: string; workdir?: string };
  onManageProjects: () => void;
}) {
  const [prompt, setPrompt] = useState('');
  const [device, setDevice] = useState(props.initial?.device ?? '');
  const [workdir, setWorkdir] = useState(props.initial?.workdir ?? '');
  // Once set (by the user or the opener), the choice is kept instead of following the default.
  const [picked, setPicked] = useState(!!props.initial?.workdir);
  const [runInit, setRunInit] = useState(true);
  const [plan, setPlan] = useState(false);
  const [mode, setMode] = useState<PermissionMode>('auto');
  const [agent, setAgent] = useState<AgentKind>('claude-code');
  const [agentHostId, setAgentHostId] = useState('');
  const [model, setModel] = useState('');
  const [quotaId, setQuotaId] = useState('');
  const [providers, setProviders] = useState<ProvidersView | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const ref = useRef<HTMLTextAreaElement>(null);

  useEffect(() => {
    ref.current?.focus();
  }, []);

  const options = choices(props.info, props.devices);
  const none = options.length === 0;
  const chosen = options.find((o) => o.id === device) ??
    options[0] ?? { id: '', name: '', info: null, mine: false };
  const hosts = agentHosts(chosen.id, props.info, props.devices);
  // An agent device that went offline falls back to the execution device.
  const host = hosts.find((h) => h.id === agentHostId) ?? hosts[0];
  const engineList = engines(host);
  const engine = engineList.find((e) => e.kind === agent && e.enabled)
    ? agent
    : 'claude-code';
  const att = useDraftAttachments(chosen.id, '', setError);

  // A device that went offline falls back to this one.
  const target = chosen.id;
  // Providers as the execution device sees them: its keys and routes decide what it can use.
  useEffect(() => {
    let live = true;
    setProviders(null);
    if (props.online && props.shown)
      void window.rift.providers(target).then((r) => {
        if (live) setProviders(r.ok ? r.data : null);
      });
    return () => {
      live = false;
    };
  }, [props.online, props.shown, target]);
  const quotas = quotaChoices(providers);
  const quota = pickQuota(quotas, quotaId);
  const models = quota.id ? quota.models : modelsOf(host.info, engine);
  const pickedModel = models.some((m) => m.id === model)
    ? model
    : quota.id
      ? (models[0]?.id ?? '')
      : '';

  const projects = props.projects[target] ?? NONE;
  const { onProjects } = props;
  useEffect(() => {
    if (props.online) void onProjects(target);
  }, [props.online, target, onProjects]);

  // Default to "对话" or the most recently used project, and redo it as the list arrives.
  const canChat = chosen.mine;
  const { tasks } = props;
  useEffect(() => {
    const fallback = () => {
      const d = defaultPick(tasks, target, projects);
      return d === CHAT && !canChat
        ? (sortProjects(projects)[0]?.path ?? '')
        : d;
    };
    setWorkdir((w) => {
      if (!picked) return fallback();
      if (w === CHAT) return canChat ? w : fallback();
      return w && projects.some((p) => p.path === w) ? w : fallback();
    });
  }, [projects, tasks, target, canChat, picked]);

  const chat = workdir === CHAT;
  const project = projects.find((p) => p.path === workdir);
  const hasScript = !chat && !!project?.init_script?.trim();

  const pickProject = (path: string) => {
    setWorkdir(path);
    setPicked(true);
    setRunInit(true);
  };

  const pickDevice = (id: string) => {
    setDevice(id);
    setWorkdir('');
    setPicked(false);
    setAgentHostId('');
    setModel('');
    setQuotaId('');
  };

  const addProject = async () => {
    const r = await window.rift.addWorkdir();
    if (!r) return;
    if (!r.ok) {
      setError(r.error);
      return;
    }
    const added = r.data.find((d) => !projects.some((p) => p.path === d));
    await onProjects('');
    if (added) pickProject(added);
  };

  const slash = useSlash(
    { device: chosen.id, agent: engine, workdir: chat ? '' : workdir },
    prompt,
    setPrompt,
  );

  const start = async () => {
    const p = prompt.trim();
    const ids = readyAttachmentIds(att.drafts);
    if (busy || hasUploading(att.drafts) || (!p && ids.length === 0)) return;
    if (none) {
      setError(noDeviceOnline);
      return;
    }
    if (!workdir) {
      setError('先选一个项目');
      return;
    }
    const problem = quotaProblem(quota);
    if (problem) {
      setError(problem);
      return;
    }
    setBusy(true);
    setError('');
    const r = await window.rift.createTask(chosen.id, {
      workdir: chat ? '' : workdir,
      ...(chat ? { chat: true } : {}),
      permission_mode: mode,
      ...(quota.id
        ? providerTaskFields(quota, pickedModel)
        : {
            agent: engine,
            ...(host.id ? { agent_device_id: host.id } : {}),
            ...(pickedModel ? { model: pickedModel } : {}),
          }),
      prompt: p,
      client_msg_id: crypto.randomUUID(),
      ...(hasScript && !runInit ? { skip_init_script: true } : {}),
      ...(plan ? { plan: true } : {}),
      ...(ids.length > 0 ? { attachment_ids: ids } : {}),
    });
    setBusy(false);
    if (r.ok) {
      att.reset();
      props.onCreated(r.data, chosen.id);
    } else setError(r.error);
  };

  return (
    <main className="main">
      <div className="head">
        <span className="title">新建任务</span>
      </div>
      <div className="center">
        <div className="hello">
          要做什么？
          <small>
            {none
              ? noDeviceOnline
              : quota.id
                ? `文件和命令都在 ${chosen.id ? chosen.name : '这台电脑'} 上运行，Agent 使用模型供应商「${quota.name}」。`
                : host.id
                  ? `文件和命令都在 ${chosen.id ? chosen.name : '这台电脑'} 上运行，Agent 在 ${host.name} 上运行，用那台设备上登录的账号。`
                  : chosen.id
                    ? `文件和命令都在 ${chosen.name} 上运行，Agent 使用那台设备上登录的账号。`
                    : '文件和命令都在这台电脑上运行，Agent 使用这台电脑上登录的账号。'}
          </small>
        </div>
        <div className="big">
          {error && (
            <div className="form-err" role="alert">
              {error}
            </div>
          )}
          <div
            className={`box${att.dragging ? ' dropping' : ''}`}
            {...att.dragProps}
          >
            <SlashMenu
              items={slash.items}
              selected={slash.selected}
              onPick={slash.pick}
            />
            <DraftStrip
              drafts={att.drafts}
              disabled={busy || !props.online}
              onRemove={att.remove}
            />
            <textarea
              ref={ref}
              value={prompt}
              aria-label="要做的事"
              placeholder="描述要做的事，可粘贴或拖入图片和文件，回车开始"
              onChange={(e) => setPrompt(e.target.value)}
              onPaste={att.onPaste}
              onKeyDown={(e) => {
                if (slash.onKeyDown(e)) return;
                if (
                  e.key === 'Enter' &&
                  !e.shiftKey &&
                  !e.nativeEvent.isComposing
                ) {
                  e.preventDefault();
                  void start();
                }
              }}
            />
            <div className="fields">
              <label className="fld">
                <span className="fl">执行设备</span>
                <select
                  className="fv mono"
                  aria-label="执行设备"
                  value={chosen.id}
                  onChange={(e) => pickDevice(e.target.value)}
                >
                  {options.map((o) => (
                    <option key={o.id} value={o.id}>
                      {o.name}
                      {o.id ? '' : '（本机）'}
                    </option>
                  ))}
                </select>
              </label>
              {(quotas.length > 1 || quota.id !== '') && (
                <label className="fld">
                  <span className="fl">额度</span>
                  <select
                    className="fv"
                    aria-label="额度"
                    value={quota.id}
                    onChange={(e) => {
                      setQuotaId(e.target.value);
                      setModel('');
                    }}
                  >
                    {!quotas.includes(quota) && (
                      <option value={quota.id} disabled>
                        {quota.name}（{quota.note}）
                      </option>
                    )}
                    {quotas.map((q) => (
                      <option key={q.id} value={q.id} disabled={!q.enabled}>
                        {q.name}
                        {q.note ? `（${q.note}）` : ''}
                      </option>
                    ))}
                  </select>
                </label>
              )}
              {!quota.id && (
                <>
                  <label className="fld">
                    <span className="fl">Agent 设备</span>
                    <select
                      className="fv mono"
                      aria-label="Agent 设备"
                      value={host.id}
                      onChange={(e) => {
                        setAgentHostId(e.target.value);
                        setModel('');
                      }}
                    >
                      {hosts.map((h) => (
                        <option key={h.id} value={h.id}>
                          {h.name}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="fld">
                    <span className="fl">引擎</span>
                    <select
                      className="fv"
                      aria-label="引擎"
                      value={engine}
                      onChange={(e) => {
                        setAgent(e.target.value as AgentKind);
                        setModel('');
                      }}
                    >
                      {engineList.map((e) => (
                        <option
                          key={e.kind}
                          value={e.kind}
                          disabled={!e.enabled}
                        >
                          {agentName[e.kind]}
                          {e.note ? `（${e.note}）` : ''}
                        </option>
                      ))}
                    </select>
                  </label>
                </>
              )}
              {models.length > 0 && (
                <label className="fld">
                  <span className="fl">模型</span>
                  <select
                    className="fv"
                    aria-label="模型"
                    value={pickedModel}
                    onChange={(e) => setModel(e.target.value)}
                  >
                    {!quota.id && <option value="">默认</option>}
                    {models.map((m) => (
                      <option key={m.id} value={m.id}>
                        {modelLabel(m)}
                      </option>
                    ))}
                  </select>
                </label>
              )}
              <ProjectPicker
                projects={projects}
                chat={canChat}
                value={workdir}
                empty={
                  chosen.id
                    ? '这台设备还没有项目，请在它上面添加'
                    : '还没有项目'
                }
                onPick={pickProject}
                onAdd={chosen.id || none ? undefined : () => void addProject()}
                onManage={props.onManageProjects}
              />
              <label className="fld">
                <span className="fl">权限</span>
                <select
                  className="fv"
                  aria-label="权限"
                  value={mode}
                  onChange={(e) => setMode(e.target.value as PermissionMode)}
                >
                  {(Object.keys(modeName) as PermissionMode[]).map((m) => (
                    <option key={m} value={m}>
                      {modeName[m]}
                    </option>
                  ))}
                </select>
              </label>
              <button
                type="button"
                className="pick"
                aria-label="添加附件"
                title="添加图片或文件"
                disabled={busy || !props.online}
                onClick={() => void att.pick()}
              >
                <Icon name="paperclip" size={14} />
              </button>
              <button
                className="send"
                aria-label="开始"
                onClick={start}
                disabled={
                  busy || !props.online || !canSendMessage(prompt, att.drafts)
                }
              >
                <Icon name="up" size={16} />
              </button>
            </div>
          </div>
          <label className="init-opt">
            <input
              type="checkbox"
              checked={plan}
              onChange={(e) => setPlan(e.target.checked)}
            />
            先出计划，确认后再动手
          </label>
          {hasScript && (
            <label className="init-opt">
              <input
                type="checkbox"
                checked={runInit}
                onChange={(e) => setRunInit(e.target.checked)}
              />
              运行初始化脚本
            </label>
          )}
        </div>
      </div>
    </main>
  );
}
