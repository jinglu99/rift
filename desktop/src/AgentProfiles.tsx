import { useCallback, useEffect, useState } from 'react';
import { PageHead } from './PageHead';
import { categoryDesc } from './settingsnav';
import { ConfirmDialog } from './ConfirmDialog';
import { Icon } from './Icon';
import { isWeb } from './platform';
import {
  deleteProfile,
  loadProfiles,
  type ProfilesState,
  saveProfile,
} from './profilestore';
import { agentHosts, modelLabel, modelsOf } from '../../shared/agentchoice';
import { agentName } from '../../shared/format';
import {
  availability,
  profileSetup,
  effortLabel,
  efforts,
  emptyProfileForm,
  loginQuotaName,
  modelText,
  profileForm,
  profileLabel,
  providerName,
  takesEffort,
  withAgent,
  withQuota,
} from '../../shared/profiles';
import type {
  AgentKind,
  AgentProfile,
  Device,
  Info,
  ModelInfo,
  ProvidersView,
  SaveAgentProfileRequest,
} from '../../shared/types';

// useProfiles reads the account's agent profiles; user keys the copy kept for when the server cannot be reached.
export function useProfiles(user: string) {
  const [state, setState] = useState<ProfilesState | null>(null);
  const reload = useCallback(async () => {
    const s = await loadProfiles(window.rift.server, window.localStorage, user);
    setState(s);
    return s;
  }, [user]);
  useEffect(() => {
    void reload();
  }, [reload]);
  return { state, reload };
}

// useLocalProviders is this device's providers. The web has no device of its own: it reads through one of the
// account's own computers or servers when one is online, and sees none while they are all offline (decision 0110).
export function useLocalProviders(): ProvidersView | null {
  const [providers, setProviders] = useState<ProvidersView | null>(null);
  useEffect(() => {
    void window.rift.providers('').then((r) => {
      if (r.ok) setProviders(r.data);
    });
  }, []);
  return providers;
}

function Err({ text }: { text: string }) {
  if (!text) return null;
  return (
    <div className="form-err" role="alert">
      {text}
    </div>
  );
}

const staleNote = (
  <div className="gh-note pv-note">
    暂时连不上服务端，显示的是上次读到的配置，现在不能修改。
  </div>
);

function ProfileRow(props: {
  p: AgentProfile;
  providers: ProvidersView | null;
  note: string;
  // setup is the button beside the note; absent on the web, which has no device of its own to install on.
  setup?: { label: string; go: () => void };
  onEdit: () => void;
}) {
  const { p } = props;
  return (
    <div className="gr ap-row" aria-label={`Agent 配置 ${profileLabel(p)}`}>
      <span className="tile">
        <Icon name="sparkles" size={20} />
      </span>
      <div className="ap-main">
        <div className="ap-name">{profileLabel(p)}</div>
        <div className="ap-meta">
          <span>{agentName[p.agent]}</span>
          <span>{providerName(p, props.providers)}</span>
          <span>{modelText(p.model)}</span>
          {takesEffort(p.agent) && <span>推理强度{effortLabel[p.effort]}</span>}
        </div>
        {props.note && (
          <div className="ap-off">
            {props.note}
            {props.setup && (
              <button className="sbtn" onClick={props.setup.go}>
                {props.setup.label}
              </button>
            )}
          </div>
        )}
      </div>
      <button className="btn ghost" onClick={props.onEdit}>
        编辑
      </button>
    </div>
  );
}

// AgentProfilesSection lists the account's profiles; adding and editing open their own page.
export function AgentProfilesSection(props: {
  user: string;
  info: Info | null;
  devices: Device[];
  onOpen: (id: string) => void;
  onSetup: (setup: { agent: AgentKind; need: 'install' | 'login' }) => void;
}) {
  const { state } = useProfiles(props.user);
  const providers = useLocalProviders();
  const web = isWeb();
  const host = agentHosts('', props.info, props.devices)[0];
  const stale = state?.ok && state.stale;
  return (
    <section aria-label="Agent 配置">
      <PageHead title="Agent 配置" desc={categoryDesc('profiles', web)}>
        <button
          className="btn primary"
          disabled={!!stale}
          onClick={() => props.onOpen('new')}
        >
          <Icon name="plus" size={14} />
          添加配置
        </button>
      </PageHead>
      {stale && staleNote}
      {state && !state.ok && <Err text={state.error} />}
      {state?.ok && state.profiles.length === 0 && (
        <div className="gh-note ap-empty">
          还没有 Agent
          配置。添加一条后，新建任务时就能选用它；没有配置时不能开始任务。
        </div>
      )}
      {state?.ok && state.profiles.length > 0 && (
        <div className="grp">
          {state.profiles.map((p) => {
            const place = { host, providers, web };
            const need = profileSetup(p, place);
            return (
              <ProfileRow
                key={p.id}
                p={p}
                providers={providers}
                note={need?.note || availability(p, place).note}
                setup={
                  need && !web
                    ? {
                        label: need.need === 'install' ? '安装' : '登录',
                        go: () =>
                          props.onSetup({ agent: p.agent, need: need.need }),
                      }
                    : undefined
                }
                onEdit={() => props.onOpen(p.id)}
              />
            );
          })}
        </div>
      )}
    </section>
  );
}

// AgentProfileEditorPage adds a profile (id 'new') or edits one.
export function AgentProfileEditorPage(props: {
  id: string;
  user: string;
  info: Info | null;
  onDone: () => void;
  onTitle: (title: string) => void;
}) {
  const { state, reload } = useProfiles(props.user);
  const providers = useLocalProviders();
  // Kept here: the reload after a conflict remounts the editor with the newer profile.
  const [conflict, setConflict] = useState('');
  const { onTitle } = props;
  const creating = props.id === 'new';
  const editing =
    creating || !state?.ok
      ? null
      : (state.profiles.find((p) => p.id === props.id) ?? null);
  useEffect(() => {
    onTitle(
      creating
        ? '添加配置'
        : editing
          ? `编辑 ${profileLabel(editing)}`
          : '编辑配置',
    );
  }, [creating, editing, onTitle]);
  if (!state) return null;
  if (!state.ok) return <Err text={state.error} />;
  if (state.stale) return staleNote;
  if (!creating && !editing) return <Err text="找不到这条 Agent 配置" />;
  return (
    <ProfileEditor
      key={`${props.id}:${editing?.revision ?? 0}`}
      editing={editing}
      info={props.info}
      providers={providers}
      notice={conflict}
      onDone={props.onDone}
      onConflict={() => {
        setConflict(
          '这条配置刚在别处改过，下面已换成最新的内容，请重新修改后保存。',
        );
        void reload();
      }}
    />
  );
}

function modelOptions(
  models: ModelInfo[],
  current: string,
): { id: string; label: string }[] {
  const out = [{ id: '', label: '默认模型' }];
  for (const m of models) out.push({ id: m.id, label: modelLabel(m) });
  if (current && !models.some((m) => m.id === current))
    out.push({ id: current, label: current });
  return out;
}

function ProfileEditor(props: {
  editing: AgentProfile | null;
  info: Info | null;
  providers: ProvidersView | null;
  notice: string;
  onDone: () => void;
  onConflict: () => void;
}) {
  const { editing, providers } = props;
  const [f, setF] = useState<SaveAgentProfileRequest>(
    editing ? profileForm(editing) : emptyProfileForm(),
  );
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [typing, setTyping] = useState(false);
  const web = isWeb();

  const provider = providers?.providers.find(
    (v) => v.provider.id === f.provider_id,
  );
  const models = f.provider_id
    ? (provider?.provider.models ?? [])
    : modelsOf(props.info, f.agent);
  const options = modelOptions(models, f.model);

  const save = async () => {
    setBusy(true);
    setError('');
    const r = await saveProfile(window.rift.server, editing?.id ?? null, {
      ...f,
      name: f.name.trim(),
      model: f.model.trim(),
    });
    setBusy(false);
    if (r.ok) {
      props.onDone();
      return;
    }
    if (r.status === 409) props.onConflict();
    else setError(r.error);
  };

  const remove = async () => {
    if (!editing) return;
    const r = await deleteProfile(
      window.rift.server,
      editing.id,
      editing.revision,
    );
    setDeleting(false);
    if (!r.ok) {
      if (r.status === 409) props.onConflict();
      else setError(r.error);
      return;
    }
    props.onDone();
  };

  return (
    <form
      className="grp"
      aria-label={editing ? '编辑配置' : '添加配置'}
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <div className="pv-form">
        <div className="pv-f">
          <label htmlFor="ap-name">名称</label>
          <input
            id="ap-name"
            className="pv-fi"
            value={f.name}
            maxLength={40}
            placeholder="可不填，例如：日常、省额度"
            onChange={(e) => setF({ ...f, name: e.target.value })}
          />
        </div>
        <div className="pv-f">
          <span className="pv-lb" id="ap-agent">
            Agent
          </span>
          <div className="pv-seg" role="radiogroup" aria-labelledby="ap-agent">
            {(['claude-code', 'agy'] as AgentKind[]).map((k) => (
              <button
                key={k}
                type="button"
                role="radio"
                aria-checked={f.agent === k}
                className={f.agent === k ? 'on' : ''}
                onClick={() => {
                  setTyping(false);
                  setF(withAgent(f, k));
                }}
              >
                {agentName[k]}
              </button>
            ))}
          </div>
        </div>
        <div className="pv-f">
          <label htmlFor="ap-quota">额度</label>
          <select
            id="ap-quota"
            className="pv-sel ap-sel"
            value={f.provider_id}
            disabled={f.agent !== 'claude-code'}
            onChange={(e) => {
              setTyping(false);
              setF(withQuota(f, e.target.value));
            }}
          >
            <option value="">{loginQuotaName}</option>
            {providers?.providers.map((v) => (
              <option key={v.provider.id} value={v.provider.id}>
                {v.provider.name}
              </option>
            ))}
            {f.provider_id && !provider && (
              <option value={f.provider_id}>
                {providers ? '供应商已删除' : '模型供应商'}
              </option>
            )}
          </select>
          <div className="pv-help">
            {f.agent !== 'claude-code'
              ? '模型供应商目前只支持 Claude Code。'
              : web && !providers
                ? '你的设备都不在线，暂时选不了模型供应商；已经配好的配置不受影响。'
                : '用 Agent 所在设备上登录的账号，或者设置里添加的模型供应商。'}
          </div>
        </div>
        <div className="pv-f">
          <label htmlFor="ap-model">模型</label>
          {typing ? (
            <input
              id="ap-model"
              className="pv-fi mono"
              value={f.model}
              spellCheck={false}
              maxLength={200}
              placeholder="留空用默认模型"
              onChange={(e) => setF({ ...f, model: e.target.value })}
            />
          ) : (
            <select
              id="ap-model"
              className="pv-sel ap-sel"
              value={f.model}
              onChange={(e) => setF({ ...f, model: e.target.value })}
            >
              {options.map((o) => (
                <option key={o.id} value={o.id}>
                  {o.label}
                </option>
              ))}
            </select>
          )}
          <button
            type="button"
            className="pv-lnk ap-type"
            onClick={() => setTyping((t) => !t)}
          >
            {typing ? '从列表里选' : '列表里没有？手动填写'}
          </button>
        </div>
        <div className="pv-f">
          <span className="pv-lb" id="ap-effort">
            默认推理强度
          </span>
          <div className="pv-seg" role="radiogroup" aria-labelledby="ap-effort">
            {efforts.map((e) => (
              <button
                key={e || 'default'}
                type="button"
                role="radio"
                aria-checked={f.effort === e}
                className={f.effort === e ? 'on' : ''}
                disabled={!takesEffort(f.agent)}
                onClick={() => setF({ ...f, effort: e })}
              >
                {effortLabel[e]}
              </button>
            ))}
          </div>
          <div className="pv-help">
            {takesEffort(f.agent)
              ? '越高想得越久、用的额度越多；“默认”交给 Agent 自己决定。会话里还能临时改。'
              : 'agy 暂不支持设置推理强度。'}
          </div>
        </div>
        <Err text={error || props.notice} />
      </div>
      <div className="pv-foot">
        <button type="submit" className="btn primary" disabled={busy}>
          保存
        </button>
        <button
          type="button"
          className="btn secondary"
          disabled={busy}
          onClick={props.onDone}
        >
          取消
        </button>
        {editing && (
          <button
            type="button"
            className="btn ghost danger pv-push"
            onClick={() => setDeleting(true)}
          >
            删除配置
          </button>
        )}
      </div>
      {deleting && editing && (
        <ConfirmDialog
          title={`删除「${profileLabel(editing)}」？`}
          body="你所有的设备上都不能再选它；已经开始的任务不受影响。"
          confirmLabel="删除"
          onConfirm={() => void remove()}
          onCancel={() => setDeleting(false)}
        />
      )}
    </form>
  );
}
