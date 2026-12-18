import { type ReactNode, useEffect, useId, useState } from 'react';
import {
  copyWarning,
  extensionDetail,
  forAgent,
  hostSwitchDetail,
  hostSwitchTitleFor,
  importLabel,
  libraryGroups,
  onFor,
  otherOn,
  scanGroups,
  selectable,
  toggle,
  withAgent,
} from '../../shared/extensions';
import type {
  AgentKind,
  Device,
  Extension,
  FoundExtension,
} from '../../shared/types';
import { Icon } from './Icon';

// One agent's view of a device's skill and MCP library (decision 0123); only for an online device of mine.
export function ExtensionsSection(props: {
  device: string;
  deviceName: string;
  agent: AgentKind;
}) {
  const { device, agent } = props;
  const [items, setItems] = useState<Extension[]>();
  const [host, setHost] = useState<boolean>();
  const [err, setErr] = useState('');
  const [open, setOpen] = useState<'scan' | 'from' | null>(null);

  useEffect(() => {
    let live = true;
    void window.rift.extensions(device).then((r) => {
      if (!live) return;
      if (r.ok) setItems(r.data.items ?? []);
      else setErr(r.error);
    });
    void window.rift.deviceSettings(device).then((r) => {
      if (live && r.ok)
        setHost(r.data.host_extensions_agents?.[agent] === true);
    });
    return () => {
      live = false;
    };
  }, [device, agent]);

  const setSwitch = async (on: boolean) => {
    setErr('');
    setHost(on);
    const r = await window.rift.setDeviceSettings(device, {
      host_extensions_agents: { [agent]: on },
    });
    if (!r.ok) {
      setHost(!on);
      setErr(r.error);
    }
  };
  const setEnabled = async (e: Extension, on: boolean) => {
    setErr('');
    const r = await window.rift.setExtensionEnabled(
      device,
      e.id,
      withAgent(e, agent, on),
    );
    if (r.ok) setItems((l) => l?.map((x) => (x.id === e.id ? r.data : x)));
    else setErr(r.error);
  };
  const remove = async (e: Extension) => {
    setErr('');
    const r = await window.rift.removeExtension(device, e.id);
    if (r.ok) setItems((l) => l?.filter((x) => x.id !== e.id));
    else setErr(r.error);
  };
  const added = (more: Extension[]) => {
    setItems((l) => [...(l ?? []), ...more]);
    setOpen(null);
  };

  return (
    <>
      <div className="gh">
        技能和 MCP
        <span className="sc">
          这台设备上的库，Claude Code 和 Antigravity 共用；开关只管当前 Agent
        </span>
        <span className="ext-acts">
          <button className="btn sm secondary" onClick={() => setOpen('scan')}>
            <Icon name="search" size={12} />
            扫描本机
          </button>
          <button className="btn sm secondary" onClick={() => setOpen('from')}>
            <Icon name="down" size={12} />
            从其他设备导入…
          </button>
        </span>
      </div>
      <div className="grp">
        <label className="gr ext-row">
          <span className="ext-main">
            <span className="ext-t">{hostSwitchTitleFor(agent)}</span>
            <span className="ext-d">{hostSwitchDetail(host === true)}</span>
          </span>
          <input
            type="checkbox"
            role="switch"
            className="ext-sw"
            aria-label={hostSwitchTitleFor(agent)}
            disabled={host === undefined}
            checked={host === true}
            onChange={(e) => void setSwitch(e.target.checked)}
          />
        </label>
        {items?.length === 0 && (
          <div className="gr meta">
            还没有导入技能或 MCP，点「扫描本机」把 Agent 装的导入进来
          </div>
        )}
        {libraryGroups(forAgent(items ?? [], agent)).map((g) => (
          <div key={g.key} role="group" aria-label={g.title}>
            <div className="gr ext-subh">{g.title}</div>
            {g.items.map((e) => (
              <LibraryRow
                key={e.id}
                e={e}
                agent={agent}
                onEnabled={(on) => void setEnabled(e, on)}
                onRemove={() => void remove(e)}
              />
            ))}
          </div>
        ))}
      </div>
      {err && (
        <div className="gh-note form-err" role="alert">
          {err}
        </div>
      )}
      <div className="gh-note">
        扫描本机导入的是链接，原文件改了这里跟着变；从其他设备导入的是复制，要更新就再导入一次。移除只从
        Rift 里去掉，不会删除原文件。
      </div>
      {open === 'scan' && (
        <ScanDialog
          device={device}
          onCancel={() => setOpen(null)}
          onDone={added}
        />
      )}
      {open === 'from' && (
        <FromDeviceDialog
          device={device}
          deviceName={props.deviceName}
          have={items ?? []}
          onCancel={() => setOpen(null)}
          onDone={added}
        />
      )}
    </>
  );
}

function LibraryRow(props: {
  e: Extension;
  agent: AgentKind;
  onEnabled: (on: boolean) => void;
  onRemove: () => void;
}) {
  const { e } = props;
  const bad = e.status !== 'ok';
  const on = onFor(e, props.agent);
  const other = otherOn(e, props.agent);
  return (
    <div className={`gr ext-row${on ? '' : ' off'}`}>
      <span className="ext-main">
        <span className="ext-t">{e.name}</span>
        <span className={`ext-d${bad ? ' warn' : ''}`}>
          {extensionDetail(e)}
        </span>
      </span>
      {!bad && other && <span className="ext-tag">{other}</span>}
      {!bad && (
        <input
          type="checkbox"
          role="switch"
          className="ext-sw"
          aria-label={`启用 ${e.name}`}
          checked={on}
          onChange={(ev) => props.onEnabled(ev.target.checked)}
        />
      )}
      <button className="btn sm ghost" onClick={props.onRemove}>
        移除
      </button>
    </div>
  );
}

export type PickRow = {
  id: string;
  name: string;
  detail: string;
  // Why it cannot be picked; '' when it can.
  blocked: string;
  warning?: string;
};

// PickDialog is the list both import dialogs show; pure, so it can be rendered in tests.
export function PickDialog(props: {
  title: string;
  lead: string;
  head?: ReactNode;
  groups: { key: string; title: string; rows: PickRow[] }[];
  selected: Set<string>;
  verb: string;
  footnote: string;
  loading: boolean;
  busy: boolean;
  error: string;
  empty: string;
  onToggle: (id: string) => void;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const id = useId();
  const n = props.selected.size;
  return (
    <div className="dialog-scrim" onMouseDown={props.onCancel}>
      <div
        className="dialog ext-pick"
        role="dialog"
        aria-modal="true"
        aria-labelledby={`${id}-t`}
        onMouseDown={(e) => e.stopPropagation()}
      >
        <div className="dialog-title" id={`${id}-t`}>
          {props.title}
        </div>
        <div className="dialog-body">{props.lead}</div>
        {props.head}
        <div className="ext-list">
          {props.loading && <div className="meta">正在读取…</div>}
          {!props.loading && props.groups.length === 0 && (
            <div className="meta">{props.empty}</div>
          )}
          {props.groups.map((g) => (
            <div key={g.key} role="group" aria-label={g.title}>
              <div className="ext-gt">{g.title}</div>
              {g.rows.map((r) => {
                const on = props.selected.has(r.id);
                return (
                  <div key={r.id}>
                    <label className={`ext-pr${r.blocked ? ' dim' : ''}`}>
                      <input
                        type="checkbox"
                        className="pv-cbin"
                        aria-label={r.name}
                        disabled={!!r.blocked}
                        checked={on}
                        onChange={() => props.onToggle(r.id)}
                      />
                      <span className={`pv-cb${on ? ' on' : ''}`}>
                        {on && <Icon name="check" size={11} />}
                      </span>
                      <span className="ext-main">
                        <span className="ext-t">{r.name}</span>
                        {r.detail && <span className="ext-d">{r.detail}</span>}
                      </span>
                      {r.blocked && (
                        <span className="ext-why">{r.blocked}</span>
                      )}
                    </label>
                    {on && r.warning && (
                      <div className="ext-warn">
                        <Icon name="shield" size={13} />
                        <span>{r.warning}</span>
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          ))}
        </div>
        {props.error && (
          <div className="form-err" role="alert">
            {props.error}
          </div>
        )}
        <div className="dialog-acts">
          <span className="meta ext-count">{props.footnote}</span>
          <button className="btn ghost" onClick={props.onCancel}>
            取消
          </button>
          <button
            className="btn primary"
            disabled={n === 0 || props.busy}
            onClick={props.onConfirm}
          >
            {importLabel(props.verb, n)}
          </button>
        </div>
      </div>
    </div>
  );
}

function foundDetail(f: FoundExtension): string {
  if (f.status !== 'ok') return `无法读取：${f.status_text ?? ''}`;
  if (f.kind === 'mcp')
    return [f.mcp?.type, f.mcp?.command || f.mcp?.url]
      .filter(Boolean)
      .join(' · ');
  return f.description ?? '';
}

function ScanDialog(props: {
  device: string;
  onCancel: () => void;
  onDone: (added: Extension[]) => void;
}) {
  const [found, setFound] = useState<FoundExtension[]>();
  const [sel, setSel] = useState(new Set<string>());
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  useEffect(() => {
    let live = true;
    void window.rift.scanExtensions(props.device).then((r) => {
      if (!live) return;
      if (r.ok) setFound(r.data.found ?? []);
      else {
        setFound([]);
        setErr(r.error);
      }
    });
    return () => {
      live = false;
    };
  }, [props.device]);
  const confirm = async () => {
    setBusy(true);
    setErr('');
    const r = await window.rift.importExtensions(props.device, [...sel]);
    setBusy(false);
    if (r.ok) props.onDone(r.data.items ?? []);
    else setErr(r.error);
  };
  const groups = scanGroups(found ?? []).map((g) => ({
    key: g.key,
    title: g.title,
    rows: g.items.map((f) => ({
      id: f.id,
      name: f.name,
      detail: foundDetail(f),
      blocked: f.imported ? '已导入' : selectable(f) ? '' : '读不到',
    })),
  }));
  return (
    <PickDialog
      title="导入 Agent 装的技能和 MCP"
      lead="导入的是链接，原文件改了 Rift 里跟着变。插件只导入其中的技能和 MCP。"
      groups={groups}
      selected={sel}
      verb="导入"
      footnote={`已选 ${sel.size} 项 · 共扫描到 ${found?.length ?? 0} 项`}
      loading={found === undefined}
      busy={busy}
      error={err}
      empty="没有找到 Agent 装的技能或 MCP"
      onToggle={(id) => setSel((s) => toggle(s, id))}
      onCancel={props.onCancel}
      onConfirm={() => void confirm()}
    />
  );
}

function FromDeviceDialog(props: {
  device: string;
  deviceName: string;
  have: Extension[];
  onCancel: () => void;
  onDone: (added: Extension[]) => void;
}) {
  const [others, setOthers] = useState<Device[]>();
  const [from, setFrom] = useState('');
  const [items, setItems] = useState<Extension[]>();
  const [sel, setSel] = useState(new Set<string>());
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');

  useEffect(() => {
    let live = true;
    void window.rift.devices().then((r) => {
      if (!live) return;
      const list = r.ok
        ? r.data.filter(
            (x) =>
              x.mine !== false &&
              x.online &&
              x.kind !== 'phone' &&
              (x.local ? '' : x.info.device_id) !== props.device,
          )
        : [];
      setOthers(list);
      if (list[0]) setFrom(list[0].local ? '' : list[0].info.device_id);
    });
    return () => {
      live = false;
    };
  }, [props.device]);

  // The library of the chosen device, read through this app; the copy itself goes device to device.
  useEffect(() => {
    if (others === undefined || others.length === 0) return;
    let live = true;
    setItems(undefined);
    setSel(new Set());
    void window.rift.extensions(from).then((r) => {
      if (!live) return;
      if (r.ok) setItems(r.data.items ?? []);
      else {
        setItems([]);
        setErr(r.error);
      }
    });
    return () => {
      live = false;
    };
  }, [from, others]);

  const fromDevice = others?.find(
    (x) => (x.local ? '' : x.info.device_id) === from,
  );
  const confirm = async () => {
    if (!fromDevice) return;
    setBusy(true);
    setErr('');
    const r = await window.rift.importExtensionsFromDevice(
      props.device,
      fromDevice.info.device_id,
      [...sel],
    );
    setBusy(false);
    if (r.ok) props.onDone(r.data.items ?? []);
    else setErr(r.error);
  };
  const taken = (e: Extension) =>
    props.have.some((h) => h.kind === e.kind && h.name === e.name);
  const groups = libraryGroups(items ?? []).map((g) => ({
    key: g.key,
    title: g.title,
    rows: g.items.map((e) => ({
      id: e.id,
      name: e.name,
      detail:
        e.kind === 'mcp'
          ? [e.mcp?.type, e.mcp?.command || e.mcp?.url]
              .filter(Boolean)
              .join(' · ')
          : (e.description ?? ''),
      blocked: taken(e)
        ? '这台设备已有同名的'
        : e.status !== 'ok'
          ? '读不到'
          : '',
      warning: copyWarning(e.name, e.mcp, props.deviceName),
    })),
  }));
  const head = (
    <div className="ext-from">
      <span className="meta">从</span>
      <select
        aria-label="从哪台设备导入"
        value={from}
        disabled={!others?.length}
        onChange={(e) => setFrom(e.target.value)}
      >
        {others?.map((x) => {
          const v = x.local ? '' : x.info.device_id;
          return (
            <option key={v || 'local'} value={v}>
              {x.info.name}
            </option>
          );
        })}
      </select>
      <span className="meta">只列出它在 Rift 里的技能和 MCP</span>
    </div>
  );
  return (
    <PickDialog
      title={`从其他设备导入到 ${props.deviceName}`}
      lead="复制一份到这台设备，原设备上以后改了不会跟着变。"
      head={head}
      groups={groups}
      selected={sel}
      verb="复制"
      footnote={`已选 ${sel.size} 项`}
      loading={
        others === undefined || (others.length > 0 && items === undefined)
      }
      busy={busy}
      error={err}
      empty={
        others?.length === 0
          ? '没有其他在线的设备'
          : '这台设备的 Rift 里还没有技能或 MCP'
      }
      onToggle={(id) => setSel((s) => toggle(s, id))}
      onCancel={props.onCancel}
      onConfirm={() => void confirm()}
    />
  );
}
