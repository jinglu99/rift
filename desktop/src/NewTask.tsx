import { useEffect, useRef, useState } from 'react';
import { agentHosts } from '../../shared/agentchoice';
import { sortDevices } from '../../shared/devices';
import {
  availability,
  pickProfile,
  unusableProfile,
  profileSummary,
  profileTaskFields,
  providerName,
  takesEffort,
} from '../../shared/profiles';
import { modeName } from '../../shared/format';
import { DraftStrip, useDraftAttachments } from './AttachmentViews';
import {
  canSendMessage,
  hasUploading,
  readyAttachmentIds,
} from './attachments';
import { Icon } from './Icon';
import { PickMenu, type PickItem } from './PickMenu';
import { ProfilePicker } from './ProfilePicker';
import type { ProfilesState } from './profilestore';
import { FolderPicker } from './FolderPicker';
import { isWeb, noDeviceOnline } from './platform';
import { ProjectIcon } from './ProjectIcon';
import { SlashMenu, useSlash } from './SlashMenu';
import { newId } from './uuid';
import { projectLabels, sortProjects } from '../../shared/projects';
import { CHAT, defaultPick } from '../../shared/chat';
import { canCarry, worktreeHint, worktreeRequest } from './newworktree';
import type { DeviceTask } from '../../shared/state';
import type {
  AgentProfile,
  Device,
  Effort,
  Info,
  PermissionMode,
  Project,
  ProvidersView,
  Task,
  WorktreeOptions,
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

// The profile the last new task started with, kept on this desktop so the next one starts the same way.
export const LAST_PROFILE_KEY = 'rift.newTask.profile';

function lastProfile(): string {
  try {
    return window.localStorage.getItem(LAST_PROFILE_KEY) ?? '';
  } catch {
    return '';
  }
}

function rememberProfile(id: string) {
  try {
    window.localStorage.setItem(LAST_PROFILE_KEY, id);
  } catch {
    // Without storage the first usable profile is picked next time.
  }
}

const modeIcon = {
  ask: 'shield-ask',
  auto: 'shield-check',
  all: 'shield-open',
} as const;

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
  // Where the list opens: fixed to the window, since the toolbar clips what overflows it.
  const [at, setAt] = useState<{ left: number; bottom: number } | null>(null);
  const open = !!at;
  const setOpen = (o: boolean) => {
    if (!o) return setAt(null);
    const r = ref.current!.getBoundingClientRect();
    setAt({
      left: Math.max(8, Math.min(r.left, window.innerWidth - 268)),
      bottom: window.innerHeight - r.top + 6,
    });
  };
  const ref = useRef<HTMLDivElement>(null);
  const labels = projectLabels(props.projects);
  const current = props.projects.find((p) => p.path === props.value);

  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    const esc = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false);
    const gone = () => setOpen(false);
    document.addEventListener('mousedown', close);
    document.addEventListener('keydown', esc);
    window.addEventListener('resize', gone);
    return () => {
      document.removeEventListener('mousedown', close);
      document.removeEventListener('keydown', esc);
      window.removeEventListener('resize', gone);
    };
  }, [open]);

  const pick = (fn: () => void) => {
    setOpen(false);
    fn();
  };

  return (
    <div className="ppick" ref={ref}>
      <button
        type="button"
        className="pick shrink"
        aria-label="项目"
        aria-haspopup="listbox"
        aria-expanded={open}
        title={current?.path}
        onClick={() => setOpen(!open)}
      >
        {props.value === CHAT ? (
          <>
            <Icon name="message" size={13} />
            <span className="ell">对话</span>
          </>
        ) : current ? (
          <>
            <ProjectIcon name={current.name} size={14} />
            <span className="ell">{labels.get(current.path)}</span>
          </>
        ) : (
          <>
            <Icon name="folder" size={13} />
            <span className="ell">{props.empty}</span>
          </>
        )}
      </button>
      {open && (
        <div
          className="slash"
          role="listbox"
          aria-label="选择项目"
          style={{ position: 'fixed', right: 'auto', ...at }}
        >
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
  profiles: ProfilesState | null;
  onManageProfiles: () => void;
}) {
  const [prompt, setPrompt] = useState('');
  const [device, setDevice] = useState(props.initial?.device ?? '');
  const [workdir, setWorkdir] = useState(props.initial?.workdir ?? '');
  // Once set (by the user or the opener), the choice is kept instead of following the default.
  const [picked, setPicked] = useState(!!props.initial?.workdir);
  const [runInit, setRunInit] = useState(true);
  const [wtOn, setWtOn] = useState(false);
  const [wtBranch, setWtBranch] = useState('');
  const [wtBase, setWtBase] = useState('');
  const [wtCarry, setWtCarry] = useState(false);
  const [wtOpts, setWtOpts] = useState<WorktreeOptions | null>(null);
  const [wtErr, setWtErr] = useState('');
  const [plan, setPlan] = useState(false);
  const [mode, setMode] = useState<PermissionMode>('auto');
  const [agentHostId, setAgentHostId] = useState('');
  const [profileId, setProfileId] = useState(lastProfile);
  // null follows the profile's default effort until the user picks one for this task.
  const [effortPick, setEffortPick] = useState<Effort | '' | null>(null);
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
  const web = isWeb();
  const profileList = props.profiles?.ok ? props.profiles.profiles : [];
  // A provider profile runs where its provider's route says, so only the execution device's view counts for it.
  const availableAt = (p: AgentProfile) =>
    availability(p, {
      host: p.provider_id ? hosts[0] : host,
      providers,
      web,
    });
  const profile = pickProfile(profileList, (p) => availableAt(p).ok, profileId);
  const engine = profile?.agent ?? 'claude-code';
  const viaProvider = !!profile?.provider_id;
  const effort =
    profile && takesEffort(profile.agent)
      ? (effortPick ?? profile.effort)
      : null;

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

  // Only the owner may make worktrees, so a shared device never offers one.
  const offersWorktree = !chat && !!workdir && chosen.mine;
  useEffect(() => {
    setWtOpts(null);
    setWtErr('');
    setWtOn(false);
    if (!offersWorktree || !props.online) return;
    let live = true;
    void window.rift.worktreeOptions(chosen.id, workdir).then((r) => {
      if (!live) return;
      if (!r.ok) return setWtErr(r.error);
      setWtOpts(r.data);
      setWtBranch(r.data.default_branch ?? '');
      setWtBase(r.data.current ?? '');
      setWtCarry(false);
    });
    return () => {
      live = false;
    };
  }, [offersWorktree, chosen.id, workdir, props.online]);
  const wt = worktreeRequest(wtOpts, {
    on: wtOn,
    branch: wtBranch,
    base: wtBase,
    carry: wtCarry,
  });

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
  // Another device of the owner gets its project picked from its own folders (decision 0105).
  const [browsing, setBrowsing] = useState(false);
  const addRemoteProject = async (path: string) => {
    const r = await window.rift.addWorkdirAt(target, path);
    if (!r.ok) return r.error;
    const added = r.data.find((d) => !projects.some((p) => p.path === d));
    setBrowsing(false);
    await onProjects(target);
    if (added) pickProject(added);
    return '';
  };

  const slash = useSlash(
    { device: chosen.id, agent: engine, workdir: chat ? '' : workdir, chat },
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
    if (!profile) {
      setError(
        profileList.length === 0
          ? '还没有 Agent 配置，请先在设置里添加一条'
          : '这台设备上没有能用的 Agent 配置，请换一条或去设置里修改',
      );
      return;
    }
    if (wt && !wt.branch) {
      setError('先填写 worktree 的分支名');
      return;
    }
    const usable = availableAt(profile);
    if (!usable.ok) {
      setError(unusableProfile(profile, usable.note));
      return;
    }
    setBusy(true);
    setError('');
    const r = await window.rift.createTask(chosen.id, {
      workdir: chat ? '' : workdir,
      ...(chat ? { chat: true } : {}),
      permission_mode: mode,
      ...profileTaskFields(profile, providers, effort ?? ''),
      ...(!viaProvider && host.id ? { agent_device_id: host.id } : {}),
      prompt: p,
      client_msg_id: newId(),
      ...(hasScript && !runInit ? { skip_init_script: true } : {}),
      ...(plan ? { plan: true } : {}),
      ...(ids.length > 0 ? { attachment_ids: ids } : {}),
      ...(wt ? { worktree: wt } : {}),
    });
    setBusy(false);
    if (r.ok) {
      rememberProfile(profile.id);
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
              : profile && viaProvider
                ? `文件和命令都在 ${chosen.id ? chosen.name : '这台电脑'} 上运行，Agent 使用模型供应商「${providerName(profile, providers)}」。`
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
            <div className="bar">
              <div className="opts">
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
                <PickMenu
                  label="执行设备"
                  className="mono shrink"
                  title={`执行设备：${chosen.name}，文件和命令在这台设备上运行`}
                  items={[
                    { kind: 'heading', label: '执行设备' },
                    ...options.map(
                      (o): PickItem => ({
                        kind: 'radio',
                        label: o.name,
                        hint: o.id ? undefined : '本机',
                        checked: o.id === chosen.id,
                        onPick: () => pickDevice(o.id),
                      }),
                    ),
                  ]}
                >
                  <Icon name="laptop" size={13} />
                  <span className="ell hide-narrow">{chosen.name}</span>
                </PickMenu>
                {!viaProvider && hosts.length > 1 && (
                  <PickMenu
                    label="Agent 设备"
                    className="mono shrink first"
                    title="Agent 在哪台设备上运行；文件和命令仍在执行设备上"
                    items={[
                      { kind: 'heading', label: 'Agent 在哪台设备上运行' },
                      ...hosts.map(
                        (h): PickItem => ({
                          kind: 'radio',
                          label: h.name,
                          checked: h.id === host.id,
                          onPick: () => setAgentHostId(h.id),
                        }),
                      ),
                    ]}
                  >
                    <span className="ell">Agent：{host.name}</span>
                  </PickMenu>
                )}
                <ProfilePicker
                  state={props.profiles}
                  current={profile}
                  fallback="选一条 Agent 配置"
                  title={
                    profile
                      ? `Agent 配置：${profileSummary(profile, providers)}`
                      : 'Agent 配置'
                  }
                  availability={availableAt}
                  onPick={(p) => {
                    setProfileId(p.id);
                    setEffortPick(null);
                  }}
                  effort={effort}
                  onEffort={setEffortPick}
                  onManage={props.onManageProfiles}
                  addWhenEmpty
                />
                <ProjectPicker
                  projects={projects}
                  chat={canChat}
                  value={workdir}
                  empty={
                    chosen.id && !chosen.mine
                      ? '这台设备还没有项目，请在它上面添加'
                      : chosen.id
                        ? '这台设备还没有项目'
                        : '还没有项目'
                  }
                  onPick={pickProject}
                  onAdd={
                    none
                      ? undefined
                      : !chosen.id
                        ? () => void addProject()
                        : chosen.mine
                          ? () => setBrowsing(true)
                          : undefined
                  }
                  onManage={props.onManageProjects}
                />
                <PickMenu
                  label="权限模式"
                  className={plan ? 'on' : ''}
                  title={`权限：${modeName[mode]}${plan ? '；先出计划：Agent 先写计划，你确认后再动手' : ''}`}
                  items={[
                    { kind: 'heading', label: '权限' },
                    ...(Object.keys(modeName) as PermissionMode[]).map(
                      (m): PickItem => ({
                        kind: 'radio',
                        label: modeName[m],
                        icon: modeIcon[m],
                        checked: mode === m,
                        onPick: () => setMode(m),
                      }),
                    ),
                    { kind: 'divider' },
                    {
                      kind: 'check',
                      label: '先出计划',
                      hint: '先写计划，你确认后再动手',
                      icon: 'plan',
                      checked: plan,
                      onPick: () => setPlan((v) => !v),
                    },
                  ]}
                >
                  <Icon name={modeIcon[mode]} size={14} />
                  {plan && <Icon name="plan" size={14} />}
                </PickMenu>
              </div>
              <button
                className="send"
                aria-label="开始"
                onClick={start}
                disabled={
                  busy ||
                  !props.online ||
                  !profile ||
                  !canSendMessage(prompt, att.drafts)
                }
              >
                <Icon name="up" size={16} />
              </button>
            </div>
          </div>
          {offersWorktree && (
            <div className="nt-wt">
              <label className={`init-opt${wtOpts?.ok ? '' : ' off'}`}>
                <input
                  type="checkbox"
                  checked={wtOn}
                  disabled={!wtOpts?.ok}
                  onChange={(e) => setWtOn(e.target.checked)}
                />
                新建 worktree
                <span className="nt-wt-s">{worktreeHint(wtOpts, wtErr)}</span>
              </label>
              {wtOn && wtOpts?.ok && (
                <div className="nt-wt-f">
                  <div className="pfield">
                    <label htmlFor="nt-branch">新分支名</label>
                    <input
                      id="nt-branch"
                      className="inp mono"
                      value={wtBranch}
                      spellCheck={false}
                      onChange={(e) => setWtBranch(e.target.value)}
                    />
                  </div>
                  <div className="pfield">
                    <label htmlFor="nt-base">基于分支</label>
                    <select
                      id="nt-base"
                      className="pv-sel mono"
                      value={wtBase}
                      onChange={(e) => setWtBase(e.target.value)}
                    >
                      {!wtOpts.current && (
                        <option value="">当前所在的提交</option>
                      )}
                      {(wtOpts.branches ?? []).map((b) => (
                        <option key={b} value={b}>
                          {b === wtOpts.current ? `${b}（当前）` : b}
                        </option>
                      ))}
                    </select>
                  </div>
                  {wtOpts.has_changes && canCarry(wtOpts, wtBase) && (
                    <label className="init-opt">
                      <input
                        type="checkbox"
                        checked={wtCarry}
                        onChange={(e) => setWtCarry(e.target.checked)}
                      />
                      带上项目里未提交的改动
                    </label>
                  )}
                </div>
              )}
            </div>
          )}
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
      {browsing && (
        <FolderPicker
          device={target}
          deviceName={chosen.name}
          onPick={addRemoteProject}
          onCancel={() => setBrowsing(false)}
        />
      )}
    </main>
  );
}
