import { type ReactNode, useEffect, useRef, useState } from 'react';
import {
  connectionText,
  deviceHead,
  deviceNameError,
  deviceTag,
  pathDetail,
  pathName,
  relayAllowed,
  serviceLabel,
  terminalAllowed,
} from '../../shared/devices';
import { projectLabels } from '../../shared/projects';
import { routeLabel } from '../../shared/providers';
import type {
  AgentKind,
  Device,
  DeviceAgentEnv,
  DeviceSettings,
  Project,
  ProvidersView,
} from '../../shared/types';
import {
  createDeviceAgentEnvController,
  type DeviceAgentEnvSnapshot,
} from './AgentEnv';
import { AddressChips } from './Addresses';
import { AgentSetup } from './AgentSetup';
import { ConfirmDialog } from './ConfirmDialog';
import { deviceIcon, Meters } from './Devices';
import { ExtensionsSection } from './Extensions';
import { FolderPicker } from './FolderPicker';
import { Icon } from './Icon';
import { isWeb } from './platform';
import { ProjectIcon } from './ProjectIcon';
import { ReadDirsSection } from './ReadDirs';
import { RouteRow } from './Providers';
import { editKey } from './rename';
import type { Reply } from './riftd';

const tooOld = '这台设备上的 Rift 版本太旧，更新后才能在这里修改。';
const why = (r: { status?: number; error: string }) =>
  r.status === 404 ? tooOld : r.error;

// One block of the device page: a heading, a card, and a line under it.
function Block(props: {
  title: string;
  aside?: ReactNode;
  hint?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="dblk" aria-label={props.title}>
      <h2>
        {props.title}
        {props.aside && <span className="dblk-aside">{props.aside}</span>}
      </h2>
      <div className="grp">{props.children}</div>
      {props.hint && <p className="dblk-hint">{props.hint}</p>}
    </section>
  );
}

function Switch(props: {
  label: string;
  checked: boolean;
  disabled?: boolean;
  onChange: (on: boolean) => void;
}) {
  return (
    <input
      type="checkbox"
      role="switch"
      className="sw"
      aria-label={props.label}
      checked={props.checked}
      disabled={props.disabled}
      onChange={(e) => props.onChange(e.target.checked)}
    />
  );
}

// The name in the page title, edited in place: Enter or clicking away saves, Esc cancels; a refused name stays to fix.
function NameEditor(props: {
  value: string;
  onSave: (name: string) => Promise<string>;
  onClose: () => void;
}) {
  const [text, setText] = useState(props.value);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const save = async () => {
    if (busy) return;
    if (text.trim() === props.value) return props.onClose();
    const bad = deviceNameError(text);
    if (bad) return setError(bad);
    setBusy(true);
    const err = await props.onSave(text.trim());
    setBusy(false);
    if (err) setError(err);
    else props.onClose();
  };
  return (
    <div>
      <div className="dname-edit">
        <input
          aria-label="设备名"
          className={error ? 'bad' : ''}
          value={text}
          disabled={busy}
          autoFocus
          onFocus={(e) => e.currentTarget.select()}
          onChange={(e) => {
            setText(e.target.value);
            setError('');
          }}
          onBlur={() => void save()}
          onKeyDown={(e) => {
            const k = editKey(e.key, e.nativeEvent.isComposing);
            if (!k) return;
            e.preventDefault();
            e.stopPropagation();
            if (k === 'save') void save();
            else props.onClose();
          }}
        />
        <span className="meta">回车保存 · Esc 取消</span>
      </div>
      {error && (
        <div className="form-err" role="alert">
          {error}
        </div>
      )}
    </div>
  );
}

function ProjectsBlock(props: {
  d: Device;
  device: string;
  projects: Project[];
  onProject: (path: string) => void;
  onProjects: (device: string) => Promise<unknown>;
}) {
  const { d, device } = props;
  const labels = projectLabels(props.projects);
  const [picking, setPicking] = useState(false);
  const [removing, setRemoving] = useState<Project | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const name = d.info.name || d.info.device_id;
  const done = async (r: Reply<unknown> | null) => {
    if (!r) return '';
    if (!r.ok) return why(r);
    await props.onProjects(device);
    return '';
  };
  const add = async () => {
    if (device || isWeb()) return setPicking(true);
    setError(await done(await window.rift.addWorkdir()));
  };
  const remove = async (p: Project) => {
    setBusy(true);
    const err = await done(await window.rift.removeWorkdir(device, p.path));
    setBusy(false);
    setRemoving(null);
    setError(err);
  };
  return (
    <Block
      title="项目"
      aside={
        <button className="lnk" onClick={() => void add()}>
          <Icon name="plus" size={12} />
          添加项目…
        </button>
      }
      hint="移除项目只取消登记，不删除那台设备上的文件。"
    >
      {props.projects.length === 0 && (
        <div className="gr meta">这台设备还没有项目</div>
      )}
      {[...props.projects]
        .sort((a, b) => a.name.localeCompare(b.name))
        .map((p) => (
          <div key={p.path} className="gr">
            <button
              className="prow prow-in"
              title={p.path}
              onClick={() => props.onProject(p.path)}
            >
              <ProjectIcon name={p.name} size={22} />
              <span>{labels.get(p.path)}</span>
              <span className="path grow">{p.path}</span>
            </button>
            <button
              className="btn ghost"
              aria-label={`移除 ${labels.get(p.path)}`}
              onClick={() => setRemoving(p)}
            >
              移除…
            </button>
          </div>
        ))}
      {error && (
        <div className="gr form-err" role="alert">
          {error}
        </div>
      )}
      {picking && (
        <FolderPicker
          device={device}
          deviceName={name}
          onCancel={() => setPicking(false)}
          onPick={async (path) => {
            const err = await done(
              await window.rift.addWorkdirAt(device, path),
            );
            if (!err) setPicking(false);
            return err;
          }}
        />
      )}
      {removing && (
        <ConfirmDialog
          title={`移除项目「${labels.get(removing.path)}」？`}
          body="移除后 Agent 不能再访问这个目录，已有的任务和这个目录里的文件都不会删除。"
          confirmLabel="移除"
          disabled={busy}
          onConfirm={() => void remove(removing)}
          onCancel={() => setRemoving(null)}
        />
      )}
    </Block>
  );
}

function ProvidersBlock(props: {
  device: string;
  devices: Device[];
  settings: DeviceSettings | null;
  onSettings: (s: DeviceSettings) => Promise<string>;
  onManage: () => void;
}) {
  const { device } = props;
  const [list, setList] = useState<ProvidersView | null>(null);
  const [error, setError] = useState('');
  const [loads, setLoads] = useState(0);
  useEffect(() => {
    let live = true;
    void window.rift.providers(device).then((r) => {
      if (!live) return;
      if (r.ok) setList(r.data);
      else setError(why(r));
    });
    return () => {
      live = false;
    };
  }, [device, loads]);
  const name = (id: string) =>
    props.devices.find((x) => x.info.device_id === id)?.info.name ??
    '另一台设备';
  const relay = async (id: string, on: boolean) => {
    setError(await props.onSettings({ relay_providers: { [id]: on } }));
  };
  return (
    <Block
      title="模型供应商"
      aside={
        <button className="lnk" onClick={props.onManage}>
          管理供应商
          <Icon name="chevron" size={12} />
        </button>
      }
      hint="Agent 总在这台设备上运行。密钥会自动同步到你的电脑和服务器；默认经设置供应商的设备转发，可以改成本机直连。"
    >
      {list && list.providers.length === 0 && (
        <div className="gr meta">还没有模型供应商</div>
      )}
      {list?.providers.map((v) => {
        const st =
          v.devices.find((x) => x.device_id === v.self.device_id) ?? v.self;
        if (v.provider.home_device_id !== v.self.device_id)
          return (
            <RouteRow
              key={v.provider.id}
              v={v}
              st={st}
              // The row is named after the provider here: the device is the page.
              name={(id) =>
                id === v.self.device_id ? v.provider.name : name(id)
              }
              off={false}
              // The change goes through this computer's riftd, whose answer is from its own side; reread this device's.
              onChanged={() => setLoads((n) => n + 1)}
              onError={setError}
            />
          );
        const label = `${v.provider.name} 允许替其他设备转发`;
        return (
          <div
            key={v.provider.id}
            className="gr"
            aria-label={`${v.provider.name} 的连接方式`}
          >
            <div className="pv-dev">
              <span className="pv-dn">{v.provider.name}</span>
              <span className="pv-dm">
                {routeLabel(st, name)}
                {v.has_key ? ' · 这台已有密钥' : ''}
              </span>
            </div>
            <span className="grow" />
            <span className="meta">允许替其他设备转发</span>
            <Switch
              label={label}
              checked={
                !props.settings || relayAllowed(props.settings, v.provider.id)
              }
              disabled={!props.settings}
              onChange={(on) => void relay(v.provider.id, on)}
            />
          </div>
        );
      })}
      {error && (
        <div className="gr form-err" role="alert">
          {error}
        </div>
      )}
    </Block>
  );
}

type FolderRoot = { path: string; default: boolean };

// Where riftd makes a kind of folder on one device: shown, picked and put back to the default.
function RootFolderBlock(props: {
  d: Device;
  device: string;
  title: string;
  note: string;
  pickTitle: string;
  pickBody: string;
  load: (device: string) => Promise<Reply<FolderRoot>>;
  pickHere: () => Promise<Reply<FolderRoot> | null>;
  set: (device: string, path: string) => Promise<Reply<FolderRoot>>;
}) {
  const { d, device, load } = props;
  const [root, setRoot] = useState<FolderRoot | null>(null);
  const [error, setError] = useState('');
  const [picking, setPicking] = useState(false);
  const here = !device && !isWeb();
  useEffect(() => {
    let live = true;
    void load(device).then((r) => {
      if (!live) return;
      if (r.ok) setRoot(r.data);
      else setError(why(r));
    });
    return () => {
      live = false;
    };
  }, [device, load]);
  const apply = async (r: Reply<FolderRoot> | null) => {
    if (!r) return '';
    if (!r.ok) {
      setError(why(r));
      return why(r);
    }
    setRoot(r.data);
    setError('');
    return '';
  };
  return (
    <Block
      title={props.title}
      hint={here ? undefined : '只能从这台设备上的文件夹里选。'}
    >
      <div className="gr">
        <Icon name="folder" size={16} />
        <div className="pv-dev">
          <span className="pv-dn mono">{root?.path ?? '正在读取…'}</span>
          <span className="pv-dm">
            {props.note}
            {root?.default ? '（默认位置）' : ''}
          </span>
        </div>
        <span className="grow" />
        <button
          className="btn secondary"
          disabled={!root}
          onClick={() =>
            here ? void props.pickHere().then(apply) : setPicking(true)
          }
        >
          更改…
        </button>
        <button
          className="btn ghost"
          disabled={!root || root.default}
          onClick={() => void props.set(device, '').then(apply)}
        >
          恢复默认
        </button>
      </div>
      {error && (
        <div className="gr form-err" role="alert">
          {error}
        </div>
      )}
      {picking && (
        <FolderPicker
          device={device}
          deviceName={d.info.name}
          title={props.pickTitle}
          body={props.pickBody}
          action="用这个文件夹"
          onCancel={() => setPicking(false)}
          onPick={async (path) => {
            const err = await apply(await props.set(device, path));
            if (!err) setPicking(false);
            return err;
          }}
        />
      )}
    </Block>
  );
}

const loadChatRoot = (device: string) => window.rift.chatRoot(device);
const pickChatRoot = () => window.rift.pickChatRoot();
const setChatRoot = (device: string, path: string) =>
  window.rift.setChatRoot(device, path);
const loadWorktreeRoot = (device: string) => window.rift.worktreeRoot(device);
const pickWorktreeRoot = () => window.rift.pickWorktreeRoot();
const setWorktreeRoot = (device: string, path: string) =>
  window.rift.setWorktreeRoot(device, path);

function ChatFolderBlock(props: { d: Device; device: string }) {
  return (
    <RootFolderBlock
      {...props}
      title="对话文件夹"
      note="每个对话在这里新建一个自己的文件夹"
      pickTitle={`选「${props.d.info.name}」上的对话文件夹`}
      pickBody="新对话会在这个文件夹里各建一个自己的文件夹，Rift 需要能在这里写文件。"
      load={loadChatRoot}
      pickHere={pickChatRoot}
      set={setChatRoot}
    />
  );
}

function WorktreeFolderBlock(props: { d: Device; device: string }) {
  return (
    <RootFolderBlock
      {...props}
      title="worktree 位置"
      note="新建的 worktree 都放在这里，换位置不会搬动已有的"
      pickTitle={`选「${props.d.info.name}」上放 worktree 的文件夹`}
      pickBody="不能选项目里面或对话文件夹里面的文件夹，Rift 需要能在这里写文件。"
      load={loadWorktreeRoot}
      pickHere={pickWorktreeRoot}
      set={setWorktreeRoot}
    />
  );
}

// DeviceDetail is one device's page: its name, status and agents, then, for the owner's own devices, the settings
// that live on it (decision 0111).
export function DeviceDetail(props: {
  d: Device;
  now: Date;
  devices: Device[];
  projects: Project[] | undefined;
  onProject: (path: string) => void;
  onProjects: (device: string) => Promise<unknown>;
  onProviders: () => void;
  onRenamed: () => void;
  setup?: { agent: AgentKind; need: 'install' | 'login' };
  // Account actions for this device (sharing, removing); absent for devices shared with me.
  children?: ReactNode;
}) {
  const { d } = props;
  const device = d.local ? '' : d.info.device_id;
  const mine = d.mine !== false;
  const agents = d.info.agents ?? [];
  const [editing, setEditing] = useState(false);
  // The new name shows at once; the device list catches up on its next refresh.
  const [renamed, setRenamed] = useState('');
  const name = renamed || d.info.name || d.info.device_id;
  useEffect(() => {
    if (renamed && d.info.name === renamed) setRenamed('');
  }, [d.info.name, renamed]);
  const tag = deviceTag(d);

  const [settings, setSettings] = useState<DeviceSettings | null>(null);
  const [settingsError, setSettingsError] = useState('');
  const [envSnap, setEnvSnap] = useState<DeviceAgentEnvSnapshot>({
    state: 'loading',
    agents: {},
    error: '',
  });
  const envCtrlRef = useRef<ReturnType<
    typeof createDeviceAgentEnvController
  > | null>(null);
  const ownOnline = mine && d.online;

  useEffect(() => {
    if (!ownOnline) return;
    let live = true;
    void window.rift.deviceSettings(device).then((r) => {
      if (!live) return;
      if (r.ok) setSettings(r.data);
      else setSettingsError(why(r));
    });
    return () => {
      live = false;
    };
  }, [device, ownOnline]);

  useEffect(() => {
    if (!ownOnline) {
      envCtrlRef.current?.dispose();
      envCtrlRef.current = null;
      return;
    }
    const ctrl = createDeviceAgentEnvController(setEnvSnap);
    envCtrlRef.current = ctrl;
    void ctrl.load(() => window.rift.deviceAgentEnv(device));
    return () => {
      ctrl.dispose();
      if (envCtrlRef.current === ctrl) envCtrlRef.current = null;
    };
  }, [device, ownOnline]);

  const retryAgentEnv = () => {
    const ctrl = envCtrlRef.current;
    if (ctrl) void ctrl.load(() => window.rift.deviceAgentEnv(device));
  };

  const saveAgentEnv = async (
    kind: AgentKind,
    script: string,
  ): Promise<Reply<DeviceAgentEnv>> => {
    const ctrl = envCtrlRef.current;
    if (!ctrl) {
      return { ok: false, status: 0, error: '设备离线，无法保存启动环境' };
    }
    return ctrl.save(kind, script, (body) =>
      window.rift.setDeviceAgentEnv(device, body),
    );
  };
  const saveSettings = async (s: DeviceSettings) => {
    const r = await window.rift.setDeviceSettings(device, s);
    if (!r.ok) return why(r);
    setSettings(r.data);
    return '';
  };

  const rename = async (n: string) => {
    const r = await window.rift.server('PATCH', `devices/${d.info.device_id}`, {
      name: n,
    });
    if (!r.ok) return r.error;
    setRenamed(n);
    props.onRenamed();
    return '';
  };

  return (
    <section aria-label="设备详情">
      <header className="dhead">
        <span className="tile big">
          <Icon name={deviceIcon(d)} size={24} />
        </span>
        <div className="dhead-t">
          {editing ? (
            <NameEditor
              value={name}
              onSave={rename}
              onClose={() => setEditing(false)}
            />
          ) : (
            <h1>
              <span className="n">{name}</span>
              {mine && (
                <button
                  className="rn"
                  aria-label="改名"
                  title="改名"
                  onClick={() => setEditing(true)}
                >
                  <Icon name="pen" size={15} />
                </button>
              )}
              {tag && <span className="tag">{tag}</span>}
            </h1>
          )}
          <div className="meta">{deviceHead(d, props.now)}</div>
        </div>
        <span className={`drow-st ${d.online ? 'on' : 'off'}`}>
          <i className={`nd${d.online ? '' : ' off'}`} />
          {d.online ? '在线' : '离线'}
        </span>
      </header>

      {d.online && (
        <Block title="状态">
          {d.kind !== 'phone' && (
            <div className="gr meters-row">
              <Meters d={d} />
            </div>
          )}
          {!d.local && pathName(d.path) && (
            <div className="gr">
              连接方式
              <span className="v" title={pathDetail(d.path)}>
                {connectionText(d)}
              </span>
            </div>
          )}
          {/* A device on an old riftd reports none, and then there is no row at all. */}
          {(d.info.addresses ?? []).length > 0 && (
            <AddressChips list={d.info.addresses ?? []} />
          )}
        </Block>
      )}

      {d.online && (
        <Block title="Agent">
          {agents.length === 0 && (
            <div className="gr meta">没有检查到 Agent</div>
          )}
          {agents.map((a) => (
            <AgentSetup
              key={a.kind}
              device={device}
              a={a}
              mine={mine}
              start={
                props.setup?.agent === a.kind ? props.setup.need : undefined
              }
              envScript={envSnap.agents[a.kind] ?? ''}
              envLoadState={envSnap.state}
              envLoadError={envSnap.error}
              onRetryEnv={retryAgentEnv}
              onSaveEnv={
                ownOnline ? (script) => saveAgentEnv(a.kind, script) : undefined
              }
            />
          ))}
        </Block>
      )}

      {mine && d.online && (
        <div className="dblk-gh">
          <ExtensionsSection d={d} />
          <ReadDirsSection d={d} />
        </div>
      )}

      {mine && !d.online && (
        <p className="dblk-hint dblk-off">
          这台设备不在线，上线后才能修改它的项目、模型供应商和其他设置。
        </p>
      )}

      {mine && d.online && (
        <>
          <ProjectsBlock
            d={d}
            device={device}
            projects={props.projects ?? []}
            onProject={props.onProject}
            onProjects={props.onProjects}
          />
          <ProvidersBlock
            device={device}
            devices={props.devices}
            settings={settings}
            onSettings={saveSettings}
            onManage={props.onProviders}
          />
          <ChatFolderBlock d={d} device={device} />
          <WorktreeFolderBlock d={d} device={device} />
          <Block title="后台服务">
            <div className="gr">
              <Icon name="server" size={16} />
              <div className="pv-dev">
                <span className="pv-dn">后台服务 {d.info.riftd_version}</span>
                {d.info.service && (
                  <span className="pv-dm">{serviceLabel(d.info.service)}</span>
                )}
              </div>
              <span className="grow" />
              {d.info.service?.managed_by === 'desktop' && (
                <span className="meta">随桌面端更新</span>
              )}
            </div>
          </Block>
          <Block title="终端">
            <div className="gr">
              <Icon name="terminal" size={16} />
              <div className="pv-dev">
                <span className="pv-dn">允许从其他设备打开这台设备的终端</span>
                <span className="pv-dm">
                  {d.local
                    ? '只影响其他设备，这台电脑自己总能打开'
                    : '关闭后只能在这台设备上打开'}
                </span>
              </div>
              <span className="grow" />
              <Switch
                label="允许从其他设备打开这台设备的终端"
                checked={!settings || terminalAllowed(settings)}
                disabled={!settings}
                onChange={(on) =>
                  void saveSettings({ remote_terminal: on }).then(
                    setSettingsError,
                  )
                }
              />
            </div>
            {settingsError && (
              <div className="gr form-err" role="alert">
                {settingsError}
              </div>
            )}
          </Block>
        </>
      )}

      {!mine && (
        <p className="dblk-hint">
          项目、模型供应商、后台服务等设置只有设备主人能看到和修改。
        </p>
      )}
      {props.children}
    </section>
  );
}
