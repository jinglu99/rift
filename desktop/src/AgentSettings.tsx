import { useEffect, useRef, useState } from 'react';
import { projectsOverriding } from '../../shared/agentenv';
import {
  effortLabel,
  efforts,
  groupShown,
  isHidden,
  prefsForm,
  prefsGroups,
  takesEffort,
  withGroupHidden,
  withHidden,
} from '../../shared/agentpick';
import { agentStatus, ownMachines } from '../../shared/devices';
import { agentName } from '../../shared/format';
import { keptHere } from '../../shared/providers';
import type {
  AgentKind,
  AgentPrefs,
  Device,
  DeviceAgentEnv,
  Info,
  Project,
  ProvidersView,
  SaveAgentPrefsRequest,
} from '../../shared/types';
import {
  DeviceAgentEnvDrawer,
  type DeviceAgentEnvSnapshot,
  createDeviceAgentEnvController,
} from './AgentEnv';
import { type PrefsState, saveAgentPrefs, useAgentPrefs } from './agentprefs';
import { ExtensionsSection } from './Extensions';
import { PageHead } from './PageHead';
import { clientKind } from './platform';
import type { Reply } from './riftd';
import { categoryDesc } from '../../shared/settingsnav';

const agents: AgentKind[] = ['claude-code', 'agy'];

// DeviceChoice is one of the account's own devices the page can show.
type DeviceChoice = { id: string; name: string; d: Device };

export function ownDevices(devices: Device[]): DeviceChoice[] {
  return ownMachines(devices).map((d) => ({
    id: d.local ? '' : d.info.device_id,
    name: d.local ? `${d.info.name}（本机）` : d.info.name,
    d,
  }));
}

function Err({ text }: { text: string }) {
  if (!text) return null;
  return (
    <div className="form-err" role="alert">
      {text}
    </div>
  );
}

// ModelPrefsBlock edits one agent's account-wide model settings (decision 0123).
export function ModelPrefsBlock(props: {
  agent: AgentKind;
  state: PrefsState | null;
  // info is the device the page shows: the login quota's models are read from it.
  info: Info | null;
  providers: ProvidersView | null;
  onSave: (req: SaveAgentPrefsRequest) => Promise<Reply<AgentPrefs>>;
}) {
  const { agent, state } = props;
  const saved = state?.ok
    ? state.prefs.find((p) => p.agent === agent)
    : undefined;
  const [f, setF] = useState(() => prefsForm(saved, agent));
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState(false);
  useEffect(() => {
    setF(prefsForm(saved, agent));
  }, [saved, agent]);
  const groups = prefsGroups(agent, props.info, props.providers);
  const locked = !state?.ok || state.stale;
  const value = `${f.default_provider_id}\n${f.default_model}`;
  const save = async () => {
    setBusy(true);
    setErr('');
    setDone(false);
    const r = await props.onSave(f);
    setBusy(false);
    if (r.ok) setDone(true);
    else
      setErr(
        r.status === 409
          ? '刚在别处改过，已换成最新的设置，请再改一次'
          : r.error,
      );
  };
  return (
    <section className="dblk" aria-label="模型">
      <h2>
        模型
        <span className="dblk-aside">
          {keptHere(props.providers)
            ? '还没有登录，只保存在这台电脑上'
            : '跟着账号走，你所有的设备都一样'}
        </span>
      </h2>
      {!state?.ok && state && <div className="gh-note">{state.error}</div>}
      {state?.ok && state.stale && (
        <div className="gh-note">
          暂时连不上服务端，显示的是上次读到的设置，现在不能修改。
        </div>
      )}
      <div className="grp pv-form">
        <div className="pv-f">
          <label className="pv-lb" htmlFor={`as-model-${agent}`}>
            默认模型
          </label>
          <select
            id={`as-model-${agent}`}
            className="pv-sel"
            disabled={locked}
            value={value}
            onChange={(e) => {
              const [provider_id, model] = e.target.value.split('\n');
              setF({
                ...f,
                default_provider_id: provider_id,
                default_model: model,
              });
            }}
          >
            <option value={'\n'}>Agent 自己的默认模型</option>
            {groups.map((g) => (
              <optgroup key={g.provider_id} label={g.title}>
                {g.models.map((m) => (
                  <option key={m.id} value={`${g.provider_id}\n${m.id}`}>
                    {m.label}
                  </option>
                ))}
              </optgroup>
            ))}
            {!groups.some(
              (g) =>
                g.provider_id === f.default_provider_id &&
                g.models.some((m) => m.id === f.default_model),
            ) &&
              f.default_model && (
                <option value={value}>
                  {f.default_model}
                  {f.default_provider_id &&
                  !groups.some((g) => g.provider_id === f.default_provider_id)
                    ? '（供应商已删除）'
                    : ''}
                </option>
              )}
          </select>
          <div className="pv-help">新建任务没选过模型时用它。</div>
        </div>
        {takesEffort(agent) && (
          <div className="pv-f">
            <span className="pv-lb" id={`as-effort-${agent}`}>
              默认推理强度
            </span>
            <div
              className="pv-seg"
              role="radiogroup"
              aria-labelledby={`as-effort-${agent}`}
            >
              {efforts.map((e) => (
                <button
                  key={e}
                  type="button"
                  role="radio"
                  aria-checked={f.default_effort === e}
                  className={f.default_effort === e ? 'on' : ''}
                  disabled={locked}
                  onClick={() => setF({ ...f, default_effort: e })}
                >
                  {effortLabel[e]}
                </button>
              ))}
            </div>
          </div>
        )}
        <div className="pv-f">
          <span className="pv-lb">菜单里显示</span>
          <div className="pv-help">
            取消勾选的模型不出现在输入框的模型菜单里。
          </div>
          {groups.map((g) => {
            const refs = g.models.map((m) => ({
              provider_id: g.provider_id,
              model: m.id,
            }));
            const shown = groupShown(f.hidden_models, refs);
            return (
              <div
                key={g.provider_id}
                className="as-vis"
                role="group"
                aria-label={g.title}
              >
                <label className="as-vis-h">
                  <input
                    type="checkbox"
                    ref={(el) => {
                      if (el) el.indeterminate = shown === 'some';
                    }}
                    disabled={locked || refs.length === 0}
                    checked={shown === 'all'}
                    onChange={(e) =>
                      setF({
                        ...f,
                        hidden_models: withGroupHidden(
                          f.hidden_models,
                          refs,
                          !e.target.checked,
                        ),
                      })
                    }
                  />
                  {g.title}
                </label>
                {g.models.length === 0 && (
                  <div className="meta">这台设备没有列出模型</div>
                )}
                {g.models.map((m) => {
                  const ref = { provider_id: g.provider_id, model: m.id };
                  return (
                    <label key={m.id} className="as-vis-m">
                      <input
                        type="checkbox"
                        disabled={locked}
                        checked={!isHidden(f.hidden_models, ref)}
                        onChange={(e) =>
                          setF({
                            ...f,
                            hidden_models: withHidden(
                              f.hidden_models,
                              ref,
                              !e.target.checked,
                            ),
                          })
                        }
                      />
                      {m.label}
                    </label>
                  );
                })}
              </div>
            );
          })}
        </div>
        <Err text={err} />
        <div className="as-foot">
          <button
            type="button"
            className="btn primary"
            disabled={locked || busy}
            onClick={() => void save()}
          >
            {busy ? '正在保存…' : '保存'}
          </button>
          {done && <span className="meta">已保存</span>}
        </div>
      </div>
    </section>
  );
}

function StartupEnvBlock(props: {
  device: string;
  agent: AgentKind;
  projects: Project[];
  onProject: (path: string) => void;
}) {
  const { device, agent } = props;
  const [snap, setSnap] = useState<DeviceAgentEnvSnapshot>({
    state: 'loading',
    agents: {},
    error: '',
  });
  const ctrl = useRef<ReturnType<typeof createDeviceAgentEnvController> | null>(
    null,
  );
  const [showProjects, setShowProjects] = useState(false);
  useEffect(() => {
    const c = createDeviceAgentEnvController(setSnap);
    ctrl.current = c;
    void c.load(() => window.rift.deviceAgentEnv(device));
    return () => {
      c.dispose();
      if (ctrl.current === c) ctrl.current = null;
    };
  }, [device]);
  const save = (script: string): Promise<Reply<DeviceAgentEnv>> =>
    ctrl.current
      ? ctrl.current.save(agent, script, (body) =>
          window.rift.setDeviceAgentEnv(device, body),
        )
      : Promise.resolve({
          ok: false,
          status: 0,
          error: '设备离线，无法保存启动环境',
        });
  const own = projectsOverriding(props.projects, agent);
  return (
    <section className="dblk" aria-label="启动环境">
      <h2>
        启动环境<span className="dblk-aside">只在这台设备上生效</span>
      </h2>
      <div className="grp">
        <div className="gr meta">
          每次启动 {agentName[agent]}{' '}
          前先运行这段脚本，比如设置网络代理。被分享的用户在这台设备上跑任务也会用它，但看不到内容。
        </div>
        <DeviceAgentEnvDrawer
          key={`${device}:${agent}`}
          device={device}
          agent={agent}
          label={agentName[agent]}
          savedScript={snap.agents[agent] ?? ''}
          loadState={snap.state}
          loadError={snap.error}
          onRetryLoad={() =>
            void ctrl.current?.load(() => window.rift.deviceAgentEnv(device))
          }
          onSave={save}
        />
        {own.length > 0 && (
          <div className="gr">
            <button
              type="button"
              className="sbtn"
              aria-expanded={showProjects}
              onClick={() => setShowProjects((v) => !v)}
            >
              {own.length} 个项目单独设置了启动环境
            </button>
          </div>
        )}
        {showProjects &&
          own.map((p) => (
            <div key={p.path} className="gr">
              {p.name}
              <span className="v mono">{p.path}</span>
              <button
                type="button"
                className="sbtn"
                onClick={() => props.onProject(p.path)}
              >
                去项目设置
              </button>
            </div>
          ))}
      </div>
    </section>
  );
}

// useProviders reads the providers as device sees them.
function useProviders(device: string): ProvidersView | null {
  const [providers, setProviders] = useState<ProvidersView | null>(null);
  useEffect(() => {
    let live = true;
    void window.rift.providers(device).then((r) => {
      if (live) setProviders(r.ok ? r.data : null);
    });
    return () => {
      live = false;
    };
  }, [device]);
  return providers;
}

// AgentSettingsPage is 设置 → Agent 配置: the agents on the left, one agent's settings on the chosen device on the right.
export function AgentSettingsPage(props: {
  agent: AgentKind;
  // host is the device shown ('' this one); undefined picks this device, or on the web the first of the account's.
  host?: string;
  onGo: (agent: AgentKind, host: string) => void;
  user: string;
  devices: Device[];
  projects: Record<string, Project[] | undefined>;
  onProjects: (device: string) => Promise<unknown>;
  onProject: (device: string, path: string) => void;
  onSetup: (
    device: string,
    agent: AgentKind,
    need: 'install' | 'login',
  ) => void;
}) {
  const { agent } = props;
  const prefs = useAgentPrefs(props.user);
  const choices = ownDevices(props.devices);
  const chosen = choices.find((c) => c.id === props.host) ?? choices[0];
  const device = chosen?.id ?? '';
  const info = chosen?.d.info ?? null;
  const online = !!chosen?.d.online;
  const providers = useProviders(device);
  const { onProjects } = props;
  useEffect(() => {
    if (online) void onProjects(device);
  }, [online, device, onProjects]);
  const a = info?.agents?.find((x) => x.kind === agent);
  const status = a ? agentStatus(a) : { text: '没有检查到', warn: true };
  return (
    <section aria-label="Agent 配置">
      <PageHead
        title="Agent 配置"
        desc={categoryDesc('agents', clientKind())}
      />
      <div className="as-split">
        <nav className="as-list" aria-label="Agent">
          {agents.map((k) => {
            const x = info?.agents?.find((y) => y.kind === k);
            return (
              <button
                key={k}
                type="button"
                aria-current={k === agent ? 'page' : undefined}
                className={k === agent ? 'on' : ''}
                onClick={() => props.onGo(k, device)}
              >
                <span className="as-n">{agentName[k]}</span>
                <span className="as-st">
                  {x ? agentStatus(x).text : '没有检查到'}
                </span>
              </button>
            );
          })}
        </nav>
        <div className="as-detail">
          <header className="as-head">
            <div>
              <h2>{agentName[agent]}</h2>
              <div className={`meta${status.warn ? ' warn' : ''}`}>
                {[a?.version, status.text].filter(Boolean).join(' · ')}
                {online && a && !a.installed && (
                  <button
                    type="button"
                    className="sbtn"
                    onClick={() => props.onSetup(device, agent, 'install')}
                  >
                    去安装
                  </button>
                )}
                {online && a?.installed && !a.logged_in && (
                  <button
                    type="button"
                    className="sbtn"
                    onClick={() => props.onSetup(device, agent, 'login')}
                  >
                    去登录
                  </button>
                )}
              </div>
            </div>
            {choices.length > 0 && (
              <label className="as-dev">
                设备
                <select
                  aria-label="设备"
                  className="pv-sel"
                  value={device}
                  onChange={(e) => props.onGo(agent, e.target.value)}
                >
                  {choices.map((c) => (
                    <option key={c.id} value={c.id}>
                      {c.name}
                      {c.d.online ? '' : '（不在线）'}
                    </option>
                  ))}
                </select>
              </label>
            )}
          </header>
          <ModelPrefsBlock
            agent={agent}
            state={prefs.state}
            info={info}
            providers={providers}
            onSave={async (req) => {
              const r = await saveAgentPrefs(window.rift.server, agent, req);
              void prefs.reload();
              return r;
            }}
          />
          {!chosen ? (
            <p className="dblk-hint">你还没有可以设置的设备。</p>
          ) : !online ? (
            <p className="dblk-hint dblk-off">
              {chosen.d.info.name} 不在线，上线后才能修改它的启动环境、技能和
              MCP。
            </p>
          ) : (
            <>
              <StartupEnvBlock
                key={`${device}:${agent}`}
                device={device}
                agent={agent}
                projects={props.projects[device] ?? []}
                onProject={(path) => props.onProject(device, path)}
              />
              <div className="dblk-gh">
                <ExtensionsSection
                  key={`${device}:${agent}`}
                  device={device}
                  deviceName={chosen.d.info.name}
                  agent={agent}
                />
              </div>
            </>
          )}
        </div>
      </div>
    </section>
  );
}
