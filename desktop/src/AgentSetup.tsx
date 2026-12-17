import { useEffect, useState } from 'react';
import { agentAction, watchAgent } from '../../shared/agentinstall';
import { agentLabel, agentStatus } from '../../shared/devices';
import type {
  AgentInfo,
  AgentInstallState,
  DeviceAgentEnv,
} from '../../shared/types';
import { DeviceAgentEnvDrawer, type DeviceAgentEnvLoadState } from './AgentEnv';
import { Icon } from './Icon';
import type { Reply } from './rift';
import { TerminalPanel } from './panels/TerminalPanel';

// AgentSetup is an agent's row in device detail: its status, and for the owner the way to install it, sign it in, or configure its startup env (decisions 0099, 0114).
export function AgentSetup(props: {
  device: string;
  a: AgentInfo;
  mine: boolean;
  // start is what the user asked for elsewhere (the Agent profiles list): do it on arrival.
  start?: 'install' | 'login';
  envScript?: string;
  envLoadState?: DeviceAgentEnvLoadState;
  envLoadError?: string;
  onRetryEnv?: () => void;
  onSaveEnv?: (script: string) => Promise<Reply<DeviceAgentEnv>>;
}) {
  const {
    device,
    mine,
    start,
    envScript = '',
    envLoadState = 'ready',
    envLoadError = '',
    onRetryEnv,
    onSaveEnv,
  } = props;
  // fresh is the device's own answer, read while the device list's copy is known to lag behind.
  const [fresh, setFresh] = useState<AgentInfo>();
  const a = fresh ?? props.a;
  // Once the list moves on, it is the source again.
  useEffect(() => setFresh(undefined), [props.a.installed, props.a.logged_in]);
  const [st, setSt] = useState<AgentInstallState>();
  const [err, setErr] = useState('');
  const [login, setLogin] = useState(start === 'login');
  const [envOpen, setEnvOpen] = useState(false);
  const running = st?.status === 'running';
  const hasEnv = Boolean(envScript.trim());

  // Asks once on open, so an install started from another window shows up; then follows it while it runs.
  useEffect(() => {
    if (!mine) return;
    let live = true;
    const load = () =>
      void window.rift.installState(device, a.kind).then((r) => {
        if (live && r.ok) setSt(r.data);
      });
    load();
    const t = running ? setInterval(load, 1000) : undefined;
    return () => {
      live = false;
      clearInterval(t);
    };
  }, [device, a.kind, mine, running]);

  const watch = mine && watchAgent(device, a, st, login);
  useEffect(() => {
    if (!watch) return;
    let live = true;
    const t = setInterval(
      () =>
        void window.rift.deviceInfo(device).then((r) => {
          const got = r.ok && r.data.agents?.find((x) => x.kind === a.kind);
          if (live && got) setFresh(got);
        }),
      2000,
    );
    return () => {
      live = false;
      clearInterval(t);
    };
  }, [device, a.kind, watch]);

  const install = async () => {
    setErr('');
    const r = await window.rift.installAgent(device, a.kind);
    if (r.ok) setSt(r.data);
    else setErr(r.error);
  };

  useEffect(() => {
    if (mine && start === 'install' && !a.installed) void install();
    // Only on arrival; a later poll of the device must not install again.
  }, []);

  const status = agentStatus(a);
  const act = agentAction(a, st, mine);
  const name = agentLabel(a);
  return (
    <>
      <div className="gr" aria-label={name}>
        {name}
        {a.version && <span className="meta mono">{a.version}</span>}
        {mine && onSaveEnv && (
          <span
            className={`aenv-bdg${envLoadState === 'ready' && hasEnv ? ' ok' : ''}`}
          >
            {envLoadState === 'loading'
              ? '加载中…'
              : envLoadState === 'error'
                ? '环境加载失败'
                : hasEnv
                  ? '已配启动环境'
                  : '未配置环境'}
          </span>
        )}
        <span className={`v${status.warn ? ' warn' : ''}`}>{status.text}</span>
        {act.type === 'install' && (
          <button className="sbtn" onClick={install}>
            安装
          </button>
        )}
        {act.type === 'login' && !login && (
          <button className="sbtn" onClick={() => setLogin(true)}>
            登录
          </button>
        )}
        {mine && onSaveEnv && (
          <button
            type="button"
            className="btn ghost sm aenv-exp"
            aria-expanded={envOpen}
            onClick={() => setEnvOpen((v) => !v)}
          >
            {envOpen ? '收起环境' : '配置环境'}
            <Icon name={envOpen ? 'down' : 'chevron'} size={12} />
          </button>
        )}
      </div>
      {mine && onSaveEnv && envOpen && (
        <DeviceAgentEnvDrawer
          device={device}
          agent={a.kind}
          label={name}
          savedScript={envScript}
          loadState={envLoadState}
          loadError={envLoadError}
          onRetryLoad={onRetryEnv}
          onSave={onSaveEnv}
        />
      )}
      {act.type === 'installing' && (
        <div className="gr stack" role="status">
          <span className="meta">{act.text}</span>
          {act.output && <InstallOutput text={act.output} />}
        </div>
      )}
      {act.type === 'failed' && (
        <div className="gr stack" role="alert">
          <span className="ai-err">{act.error}</span>
          {act.manual && <code className="ai-cmd">{act.manual}</code>}
          {act.output && <InstallOutput text={act.output} />}
          <div>
            <button className="sbtn" onClick={install}>
              重试
            </button>
          </div>
        </div>
      )}
      {err && (
        <div className="gr" role="alert">
          <span className="ai-err">{err}</span>
        </div>
      )}
      {login && act.type !== 'none' && (
        <div className="gr stack">
          <span className="meta">
            打开下面的链接完成授权，再把授权码粘贴到终端里按回车
          </span>
          <div className="ai-term">
            <TerminalPanel device={device} taskId="" login={a.kind} />
          </div>
          <div>
            <button className="sbtn" onClick={() => setLogin(false)}>
              关闭
            </button>
          </div>
        </div>
      )}
    </>
  );
}

function InstallOutput({ text }: { text: string }) {
  return (
    <details className="ai-out">
      <summary>查看安装输出</summary>
      <pre>{text}</pre>
    </details>
  );
}
