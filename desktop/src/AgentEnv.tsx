import { useEffect, useRef, useState } from 'react';
import type {
  AgentKind,
  AgentStartupEnv,
  DeviceAgentEnv,
  TestAgentEnvResponse,
} from '../../shared/types';
import type { Reply } from './rift';
import { Icon } from './Icon';

export const AGENT_ENV_KINDS: { kind: AgentKind; label: string }[] = [
  { kind: 'claude-code', label: 'Claude Code' },
  { kind: 'agy', label: 'Antigravity' },
];

export function countScriptLines(script: string | undefined): number {
  const s = (script ?? '').trim();
  if (!s) return 0;
  return s.split('\n').length;
}

function formatElapsed(ms: number | undefined): string {
  if (ms === undefined || ms < 0) return '';
  return `${(ms / 1000).toFixed(2)}s`;
}

// Compact result card matching the approved `test-inline` design: shows variable names only, never values.
export function AgentEnvTestResult(props: {
  result: TestAgentEnvResponse;
  chained?: boolean;
}) {
  const { result, chained } = props;
  const added = result.added ?? [];
  const changed = result.changed ?? [];
  const removed = result.removed ?? [];
  const warnings = result.warnings ?? [];
  const hasDiff = added.length > 0 || changed.length > 0 || removed.length > 0;
  const elapsed = formatElapsed(result.elapsed_ms);

  return (
    <div
      className={`aenv-res${result.ok ? '' : ' err'}`}
      role="status"
      aria-label="测试结果"
    >
      <div className="aenv-rhead">
        {result.ok ? (
          <span className="aenv-bdg ok">
            <Icon name="check" size={12} />
            通过 · 退出码 0
          </span>
        ) : (
          <span className="aenv-bdg err">
            <Icon name="alert" size={12} />
            {result.timed_out
              ? '超时'
              : result.exit_code >= 0
                ? `失败 · 退出码 ${result.exit_code}`
                : '未能启动'}
          </span>
        )}
        {elapsed && (
          <span className="meta tnum">
            {elapsed}
            {result.ok && chained ? ' · 已串联设备默认' : ''}
          </span>
        )}
        <span className="aenv-priv">
          <Icon name="lock" size={11} />
          {result.ok ? '仅显示变量名，不显示值' : '仅主人测试可见'}
        </span>
      </div>

      {result.ok && hasDiff && (
        <div className="aenv-chips" aria-label="环境变量变化">
          {added.map((k) => (
            <span key={`+${k}`} className="aenv-chip add">
              + {k}
            </span>
          ))}
          {changed.map((k) => (
            <span key={`~${k}`} className="aenv-chip mod">
              ~ {k}
            </span>
          ))}
          {removed.map((k) => (
            <span key={`-${k}`} className="aenv-chip del">
              - {k}
            </span>
          ))}
        </div>
      )}

      {result.ok && !hasDiff && (
        <div className="meta">环境变量相比 riftd 默认环境没有变化。</div>
      )}

      {warnings.map((w, i) => (
        <div key={i} className="aenv-warn" role="note">
          <Icon name="alert" size={13} />
          <span>{w}</span>
        </div>
      ))}

      {!result.ok && result.error && !result.stderr && (
        <div className="meta">{result.error}</div>
      )}

      {result.stderr && <pre className="aenv-stderr">{result.stderr}</pre>}

      {!result.ok && (
        <div className="meta">
          实际任务启动失败时只会提示退出码或超时，不会暴露脚本或输出内容。
        </div>
      )}
    </div>
  );
}

export type DeviceAgentEnvLoadState = 'loading' | 'ready' | 'error';

export type DeviceAgentEnvSnapshot = {
  state: DeviceAgentEnvLoadState;
  agents: Partial<Record<AgentKind, string>>;
  error: string;
};

// Serializes device-level agent env loads and saves so partial/failed loads or concurrent saves never wipe another agent's script.
export function createDeviceAgentEnvController(
  onChange: (snap: DeviceAgentEnvSnapshot) => void,
) {
  let state: DeviceAgentEnvLoadState = 'loading';
  let agents: Partial<Record<AgentKind, string>> = {};
  let error = '';
  let gen = 0;
  let disposed = false;
  let queue: Promise<unknown> = Promise.resolve();

  const snapshot = (): DeviceAgentEnvSnapshot => ({
    state,
    agents: { ...agents },
    error,
  });
  const emit = () => {
    if (!disposed) onChange(snapshot());
  };

  const load = async (fetcher: () => Promise<Reply<DeviceAgentEnv>>) => {
    const myGen = ++gen;
    state = 'loading';
    agents = {};
    error = '';
    emit();
    const r = await fetcher();
    if (disposed || gen !== myGen) return;
    if (r.ok) {
      state = 'ready';
      agents = { ...r.data.agents };
      error = '';
    } else {
      state = 'error';
      agents = {};
      error = r.error || '加载启动环境失败';
    }
    emit();
  };

  const save = (
    kind: AgentKind,
    script: string,
    saver: (body: DeviceAgentEnv) => Promise<Reply<DeviceAgentEnv>>,
  ): Promise<Reply<DeviceAgentEnv>> => {
    const run = async (): Promise<Reply<DeviceAgentEnv>> => {
      if (disposed || state !== 'ready') {
        return {
          ok: false,
          status: 0,
          error: '设备启动环境尚未加载完成，无法保存',
        };
      }
      const myGen = gen;
      const next: Partial<Record<AgentKind, string>> = { ...agents };
      if (script.trim()) next[kind] = script;
      else delete next[kind];
      const r = await saver({ agents: next });
      if (!disposed && gen === myGen && r.ok) {
        agents = { ...r.data.agents };
        emit();
      }
      return r;
    };
    const p = queue.then(run, run);
    queue = p.then(
      () => undefined,
      () => undefined,
    );
    return p;
  };

  const dispose = () => {
    disposed = true;
    gen++;
  };

  return { load, save, snapshot, dispose };
}

// Inline drawer expanded inside an Agent row on DeviceDetail (approved `layout-accordion` design).
export function DeviceAgentEnvDrawer(props: {
  device: string;
  agent: AgentKind;
  label: string;
  savedScript: string;
  loadState?: DeviceAgentEnvLoadState;
  loadError?: string;
  onRetryLoad?: () => void;
  onSave: (script: string) => Promise<Reply<DeviceAgentEnv>>;
}) {
  const {
    device,
    agent,
    label,
    savedScript,
    loadState = 'ready',
    loadError = '',
    onRetryLoad,
    onSave,
  } = props;
  const [draft, setDraft] = useState(savedScript);
  const prevSavedRef = useRef(savedScript);
  const [busy, setBusy] = useState(false);
  const [testing, setTesting] = useState(false);
  const [saved, setSaved] = useState(false);
  const [err, setErr] = useState('');
  const [testRes, setTestRes] = useState<TestAgentEnvResponse | null>(null);
  const ready = loadState === 'ready';

  useEffect(() => {
    if (savedScript !== prevSavedRef.current) {
      if (!ready || draft === prevSavedRef.current) {
        setDraft(savedScript);
      }
      prevSavedRef.current = savedScript;
    }
  }, [savedScript, ready, draft]);

  const save = async () => {
    if (!ready) return;
    setBusy(true);
    setErr('');
    setSaved(false);
    const r = await onSave(draft);
    setBusy(false);
    if (!r.ok) {
      setErr(r.error);
      return;
    }
    prevSavedRef.current = draft;
    setSaved(true);
  };

  const test = async () => {
    if (!ready) return;
    setTesting(true);
    setErr('');
    const r = await window.rift.testAgentEnv(device, {
      agent,
      scope: 'device',
      script: draft,
    });
    setTesting(false);
    if (!r.ok) {
      setErr(r.error);
      return;
    }
    setTestRes(r.data);
  };

  return (
    <div
      className="aenv-drawer"
      role="region"
      aria-label={`${label} 默认启动环境`}
    >
      {loadState === 'loading' && (
        <div className="meta" role="status">
          正在加载设备启动环境…
        </div>
      )}
      {loadState === 'error' && (
        <div className="form-err row" role="alert">
          <span>加载设备启动环境失败：{loadError || '请稍后重试'}</span>
          {onRetryLoad && (
            <button type="button" className="sbtn" onClick={onRetryLoad}>
              重试
            </button>
          )}
        </div>
      )}
      <div className="pfield">
        <label htmlFor={`dev-env-${agent}`}>
          {label} 默认启动环境（Shell 脚本）
        </label>
        <textarea
          id={`dev-env-${agent}`}
          className="inp mono aenv-ta"
          rows={3}
          value={draft}
          disabled={!ready || busy}
          spellCheck={false}
          placeholder="export HTTPS_PROXY=http://127.0.0.1:7890"
          onChange={(e) => {
            setDraft(e.target.value);
            setSaved(false);
          }}
        />
        <div className="meta">
          仅注入导出的环境变量；内容不进日志与事件流。项目默认继承此脚本。
        </div>
      </div>
      {err && (
        <div className="form-err" role="alert">
          {err}
        </div>
      )}
      <div className="row aenv-acts">
        <button
          type="button"
          className="btn primary sm"
          disabled={!ready || busy || testing}
          onClick={() => void save()}
        >
          保存
        </button>
        <button
          type="button"
          className="btn secondary sm"
          disabled={!ready || busy || testing}
          onClick={() => void test()}
        >
          <Icon name="play" size={12} />
          {testing ? '测试中…' : '测试'}
        </button>
        {saved && <span className="meta">已保存</span>}
      </div>
      {testRes && <AgentEnvTestResult result={testRes} />}
    </div>
  );
}

// Per-project, per-agent startup env editor with inherit toggle and collapsible device default summary (approved `inherit-preview` design).
export function ProjectAgentEnvSection(props: {
  device: string;
  deviceName: string;
  projectPath: string;
  value: Partial<Record<AgentKind, AgentStartupEnv>>;
  onChange: (next: Partial<Record<AgentKind, AgentStartupEnv>>) => void;
  onOpenDevice?: () => void;
}) {
  const { device, deviceName, projectPath, value, onChange, onOpenDevice } =
    props;
  const [active, setActive] = useState<AgentKind>('claude-code');
  const [devEnv, setDevEnv] = useState<Partial<Record<AgentKind, string>>>({});
  const [previewOpen, setPreviewOpen] = useState(false);
  const [testing, setTesting] = useState(false);
  const [testErr, setTestErr] = useState('');
  const [testRes, setTestRes] = useState<
    Partial<Record<AgentKind, TestAgentEnvResponse>>
  >({});

  useEffect(() => {
    let live = true;
    void window.rift.deviceAgentEnv(device).then((r) => {
      if (live && r.ok) setDevEnv(r.data.agents ?? {});
    });
    return () => {
      live = false;
    };
  }, [device]);

  const activeInfo =
    AGENT_ENV_KINDS.find((a) => a.kind === active) ?? AGENT_ENV_KINDS[0];
  const cur = value[active] ?? {};
  const inherit = !cur.no_inherit;
  const script = cur.script ?? '';
  const devScript = devEnv[active] ?? '';
  const devLines = countScriptLines(devScript);
  const hasDev = devLines > 0;

  const patch = (next: AgentStartupEnv) => {
    const copy: Partial<Record<AgentKind, AgentStartupEnv>> = { ...value };
    if (!next.script?.trim() && !next.no_inherit) {
      delete copy[active];
    } else {
      copy[active] = next;
    }
    onChange(copy);
  };

  const test = async () => {
    setTesting(true);
    setTestErr('');
    const r = await window.rift.testAgentEnv(device, {
      agent: active,
      scope: 'project',
      project_path: projectPath,
      script,
      no_inherit: !inherit,
    });
    setTesting(false);
    if (!r.ok) {
      setTestErr(r.error);
      return;
    }
    setTestRes((prev) => ({ ...prev, [active]: r.data }));
  };

  const modeBadge = inherit
    ? hasDev
      ? { cls: 'mod', text: '串联：设备默认 → 项目脚本' }
      : { cls: '', text: '继承设备默认（当前为空）' }
    : script.trim()
      ? { cls: 'warn', text: '仅用项目脚本（不继承）' }
      : { cls: 'warn', text: '已关闭继承（直连）' };

  const curRes = testRes[active];

  return (
    <div className="pfield aenv-proj">
      <div className="aenv-head">
        <label>Agent 启动环境（每次拉起 Agent 前生效）</label>
        <div className="aenv-seg" role="tablist" aria-label="选择 Agent">
          {AGENT_ENV_KINDS.map((item) => {
            const cfg = value[item.kind];
            const hasScript = Boolean(cfg?.script?.trim());
            const noInh = Boolean(cfg?.no_inherit);
            return (
              <button
                key={item.kind}
                type="button"
                role="tab"
                aria-selected={active === item.kind}
                className={active === item.kind ? 'on' : ''}
                onClick={() => {
                  setActive(item.kind);
                  setTestErr('');
                }}
              >
                {(hasScript || noInh) && (
                  <i className={`aenv-dot${noInh ? ' off' : ' custom'}`} />
                )}
                {item.label}
              </button>
            );
          })}
        </div>
      </div>

      <div className="aenv-inherit-row">
        <button
          type="button"
          role="switch"
          aria-checked={inherit}
          aria-label="继承设备默认"
          className={`aenv-tg${inherit ? ' on' : ''}`}
          onClick={() => patch({ script, no_inherit: inherit })}
        />
        <div className="grow">
          <div className="aenv-ilbl">继承设备默认</div>
          <div className="meta">
            {hasDev
              ? `${deviceName} 已为 ${activeInfo.label} 配置默认启动环境（${devLines} 行）`
              : `${deviceName} 尚未为 ${activeInfo.label} 配置默认启动环境`}
          </div>
        </div>
        <span className={`aenv-bdg${modeBadge.cls ? ` ${modeBadge.cls}` : ''}`}>
          {modeBadge.text}
        </span>
      </div>

      {inherit && hasDev && (
        <div className="aenv-strip">
          <div className="aenv-strip-bar">
            <Icon name={device ? 'server' : 'laptop'} size={13} />
            <span>
              将先执行 {deviceName} 的设备默认脚本（{devLines} 行）
            </span>
            <span className="aenv-strip-act">
              <button
                type="button"
                className="aenv-link"
                onClick={() => setPreviewOpen((v) => !v)}
              >
                {previewOpen ? '收起查看' : '展开查看'}
              </button>
              {onOpenDevice && (
                <button
                  type="button"
                  className="aenv-link"
                  onClick={onOpenDevice}
                >
                  去设备页改
                  <Icon name="chevron" size={11} />
                </button>
              )}
            </span>
          </div>
          {previewOpen && <pre className="aenv-prev-code">{devScript}</pre>}
        </div>
      )}

      <textarea
        id={`project-agent-env-${active}`}
        aria-label={`${activeInfo.label} 项目启动环境`}
        className="inp mono aenv-ta"
        rows={3}
        value={script}
        spellCheck={false}
        placeholder={
          inherit
            ? '留空表示只使用上面继承的环境；也可写 export 或 unset'
            : 'export HTTPS_PROXY=http://10.0.0.2:8080'
        }
        onChange={(e) =>
          patch({ script: e.target.value, no_inherit: !inherit })
        }
      />
      <div className="meta">
        {inherit
          ? '在设备默认脚本之后运行，可追加变量、覆盖代理或用 unset 清除。'
          : '已忽略设备默认；留空表示完全不运行启动环境脚本。'}
      </div>

      <div className="row aenv-acts">
        <button
          type="button"
          className="btn secondary sm"
          disabled={testing}
          onClick={() => void test()}
        >
          <Icon name="play" size={12} />
          {testing ? '测试中…' : '测试生效环境'}
        </button>
        {inherit && hasDev && <span className="meta">含设备默认串联效果</span>}
      </div>

      {testErr && (
        <div className="form-err" role="alert">
          {testErr}
        </div>
      )}
      {curRes && (
        <AgentEnvTestResult result={curRes} chained={inherit && hasDev} />
      )}
    </div>
  );
}
