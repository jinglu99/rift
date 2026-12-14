import { useEffect, useRef, useState } from 'react';
import { agentName, modeName } from './format';
import { Icon } from './Icon';
import type { AgentKind, Info, PermissionMode, Task } from './types';

const ADD = '\u0000add';

export function NewTask(props: {
  info: Info | null;
  online: boolean;
  onCreated: (t: Task) => void;
}) {
  const [prompt, setPrompt] = useState('');
  const [workdirs, setWorkdirs] = useState<string[]>([]);
  const [workdir, setWorkdir] = useState('');
  const [mode, setMode] = useState<PermissionMode>('ask');
  const [agent, setAgent] = useState<AgentKind>('claude-code');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const ref = useRef<HTMLTextAreaElement>(null);

  useEffect(() => {
    ref.current?.focus();
  }, []);

  useEffect(() => {
    if (!props.online) return;
    void window.rift.workdirs().then((r) => {
      if (!r.ok) return;
      setWorkdirs(r.data);
      setWorkdir((w) => (w && r.data.includes(w) ? w : (r.data[0] ?? '')));
    });
  }, [props.online]);

  const claude = props.info?.agents?.find((a) => a.kind === 'claude-code');

  const addWorkdir = async () => {
    const r = await window.rift.addWorkdir();
    if (!r) return;
    if (!r.ok) {
      setError(r.error);
      return;
    }
    const added = r.data.find((d) => !workdirs.includes(d));
    setWorkdirs(r.data);
    if (added) setWorkdir(added);
  };

  const start = async () => {
    const p = prompt.trim();
    if (!p || busy) return;
    if (!workdir) {
      setError('先选一个工作目录');
      return;
    }
    setBusy(true);
    setError('');
    const r = await window.rift.createTask({
      workdir,
      agent,
      permission_mode: mode,
      prompt: p,
      client_msg_id: crypto.randomUUID(),
    });
    setBusy(false);
    if (r.ok) props.onCreated(r.data);
    else setError(r.error);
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
            文件和命令都在这台电脑上运行，Agent 使用这台电脑上登录的账号。
          </small>
        </div>
        <div className="big">
          {error && (
            <div className="form-err" role="alert">
              {error}
            </div>
          )}
          <div className="box">
            <textarea
              ref={ref}
              value={prompt}
              aria-label="要做的事"
              placeholder="描述要做的事，回车开始"
              onChange={(e) => setPrompt(e.target.value)}
              onKeyDown={(e) => {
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
              <div className="fld">
                <span className="fl">执行设备</span>
                <span className="fv mono">{props.info?.name ?? '本机'}</span>
              </div>
              <div className="fld">
                <span className="fl">Agent 额度</span>
                <span className="fv">同执行设备</span>
              </div>
              <label className="fld">
                <span className="fl">引擎</span>
                <select
                  className="fv"
                  aria-label="引擎"
                  value={agent}
                  onChange={(e) => setAgent(e.target.value as AgentKind)}
                >
                  <option value="claude-code">
                    {agentName['claude-code']}
                    {claude && !claude.installed ? '（未安装）' : ''}
                  </option>
                  <option value="agy" disabled>
                    {agentName.agy}（暂不支持）
                  </option>
                </select>
              </label>
              <label className="fld">
                <span className="fl">工作目录</span>
                <select
                  className="fv mono"
                  aria-label="工作目录"
                  value={workdir}
                  onChange={(e) => {
                    if (e.target.value === ADD) void addWorkdir();
                    else setWorkdir(e.target.value);
                  }}
                >
                  {workdirs.length === 0 && (
                    <option value="">还没有允许的目录</option>
                  )}
                  {workdirs.map((d) => (
                    <option key={d} value={d}>
                      {d}
                    </option>
                  ))}
                  <option value={ADD}>添加目录…</option>
                </select>
              </label>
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
                className="send"
                aria-label="开始"
                onClick={start}
                disabled={busy || !props.online || !prompt.trim()}
              >
                <Icon name="up" size={16} />
              </button>
            </div>
          </div>
        </div>
      </div>
    </main>
  );
}
