import { useEffect, useRef, useState } from 'react';
import { sortDevices } from '../../shared/devices';
import { agentName, modeName } from '../../shared/format';
import { Icon } from './Icon';
import { SlashMenu, useSlash } from './SlashMenu';
import type {
  AgentKind,
  Device,
  Info,
  PermissionMode,
  Task,
} from '../../shared/types';

const ADD = '\u0000add';

// '' is this device; others are addressed by device ID through the local riftd.
type Choice = { id: string; name: string; info: Info | null };

function choices(info: Info | null, devices: Device[]): Choice[] {
  const remote = sortDevices(devices)
    .filter((d) => d.online && !d.local)
    .map((d) => ({ id: d.info.device_id, name: d.info.name, info: d.info }));
  return [{ id: '', name: info?.name ?? '本机', info }, ...remote];
}

export function NewTask(props: {
  info: Info | null;
  devices: Device[];
  online: boolean;
  onCreated: (t: Task, device: string) => void;
}) {
  const [prompt, setPrompt] = useState('');
  const [device, setDevice] = useState('');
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

  const options = choices(props.info, props.devices);
  const chosen = options.find((o) => o.id === device) ?? options[0];
  const claude = chosen.info?.agents?.find((a) => a.kind === 'claude-code');

  // A device that went offline falls back to this one.
  const target = chosen.id;
  useEffect(() => {
    if (!props.online) return;
    let live = true;
    void window.rift.workdirs(target).then((r) => {
      if (!live) return;
      const dirs = r.ok ? r.data : [];
      setWorkdirs(dirs);
      setWorkdir((w) => (w && dirs.includes(w) ? w : (dirs[0] ?? '')));
    });
    return () => {
      live = false;
    };
  }, [props.online, target]);

  const pickDevice = (id: string) => {
    setDevice(id);
    setWorkdirs([]);
    setWorkdir('');
  };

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

  const slash = useSlash(
    { device: chosen.id, agent, workdir },
    prompt,
    setPrompt,
  );

  const start = async () => {
    const p = prompt.trim();
    if (!p || busy) return;
    if (!workdir) {
      setError('先选一个工作目录');
      return;
    }
    setBusy(true);
    setError('');
    const r = await window.rift.createTask(chosen.id, {
      workdir,
      agent,
      permission_mode: mode,
      prompt: p,
      client_msg_id: crypto.randomUUID(),
    });
    setBusy(false);
    if (r.ok) props.onCreated(r.data, chosen.id);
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
            {chosen.id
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
          <div className="box">
            <SlashMenu
              items={slash.items}
              selected={slash.selected}
              onPick={slash.pick}
            />
            <textarea
              ref={ref}
              value={prompt}
              aria-label="要做的事"
              placeholder="描述要做的事，回车开始"
              onChange={(e) => setPrompt(e.target.value)}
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
                    <option value="">
                      {chosen.id
                        ? '这台设备还没有允许的目录，请在它上面添加'
                        : '还没有允许的目录'}
                    </option>
                  )}
                  {workdirs.map((d) => (
                    <option key={d} value={d}>
                      {d}
                    </option>
                  ))}
                  {!chosen.id && <option value={ADD}>添加目录…</option>}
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
