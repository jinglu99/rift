import { useEffect, useMemo, useRef, useState } from 'react';
import { agentName, agentShort, modeName } from '../../shared/format';
import { Icon, type IconName } from './Icon';
import {
  changes,
  type DeviceTask,
  feed,
  type FeedItem,
  pendingRequests,
  permissionTitle,
  relative,
  toolLabel,
} from '../../shared/state';
import type { Event, PermissionMode } from '../../shared/types';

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

function FeedRow({ item, workdir }: { item: FeedItem; workdir: string }) {
  switch (item.kind) {
    case 'user':
      return <div className="me">{item.text}</div>;
    case 'say':
      return <div className="say">{item.text}</div>;
    case 'error':
      return (
        <div className="err-line" role="alert">
          <Icon name="alert" />
          {item.text}
        </div>
      );
    case 'note':
      return <div className="note">{item.text}</div>;
    case 'tool':
      return (
        <details className="tool">
          <summary>
            <Icon name={toolIcon(item.tool)} />
            <span className="n grow">
              {toolLabel(item.tool, item.input, workdir)}
            </span>
            {item.denied && <span className="denied">{item.denied}</span>}
            <Icon name="chevron" />
          </summary>
          {item.result !== undefined && (
            <pre className={item.isError ? 'err' : ''}>
              {item.result || '（没有输出）'}
            </pre>
          )}
        </details>
      );
  }
}

function requestDetail(ev: Event, workdir: string): string {
  const input = ev.input ?? {};
  if (ev.tool === 'Bash') return String(input.command ?? '');
  const p = input.file_path ?? input.notebook_path ?? input.path;
  if (typeof p === 'string') return relative(p, workdir);
  if (typeof input.url === 'string') return input.url;
  return JSON.stringify(input, null, 2);
}

export function TaskView(props: {
  task: DeviceTask;
  // Name of the device running the task; '本机' for this one.
  deviceName: string;
  events: Event[];
  online: boolean;
  everConnected: boolean;
}) {
  const { task, events, online } = props;
  const items = useMemo(() => feed(events), [events]);
  const pending = useMemo(() => pendingRequests(events), [events]);
  const changed = useMemo(
    () => changes(events, task.workdir),
    [events, task.workdir],
  );
  const [panel, setPanel] = useState(false);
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
    inputRef.current?.focus();
  }, [task.id]);

  useEffect(() => {
    const el = feedRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [items]);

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

  const send = async () => {
    const t = text.trim();
    if (!t) return;
    const ok = await run(() =>
      window.rift.send(task.device, task.id, {
        text: t,
        client_msg_id: crypto.randomUUID(),
      }),
    );
    if (ok) setText('');
  };

  const interrupt = () =>
    run(() => window.rift.interrupt(task.device, task.id));

  const onKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing) return;
    if (e.key === 'Enter' && e.metaKey && req) {
      e.preventDefault();
      void respond('allow');
    } else if (e.key === 'Enter' && !e.shiftKey && !req) {
      e.preventDefault();
      void send();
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
          <span className="title">{task.title}</span>
          <span className="chip">{agentShort[task.agent]}</span>
          <span className="route grow">
            <Icon name="laptop" size={12} />
            {props.deviceName} · {task.workdir}
          </span>
          <button
            className={`hbtn${panel ? ' on' : ''}`}
            onClick={() => setPanel(!panel)}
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
              任务记录不会丢，恢复后自动补齐这段时间的输出。若 riftd
              已退出，请在终端运行 <code>riftd up</code>
            </span>
          </div>
        )}
        <div className={`feed${online ? '' : ' dim'}`} ref={feedRef}>
          <div className="col">
            {items.map((it) => (
              <FeedRow key={it.key} item={it} workdir={task.workdir} />
            ))}
          </div>
        </div>
        <div className="composer">
          {error && (
            <div className="form-err" role="alert">
              {error}
            </div>
          )}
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
              {active && !text.trim() ? (
                <button
                  className="send"
                  aria-label="中断"
                  onClick={interrupt}
                  disabled={disabled}
                >
                  <i />
                </button>
              ) : (
                <button
                  className="send"
                  aria-label="发送"
                  onClick={send}
                  disabled={disabled || !!req || !text.trim()}
                >
                  <Icon name="up" size={16} />
                </button>
              )}
            </div>
          </div>
        </div>
      </main>
      {panel && (
        <aside className="insp" aria-label="改动">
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
