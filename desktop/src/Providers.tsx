import { useCallback, useEffect, useRef, useState } from 'react';
import { KeptNote } from './KeptSettings';
import { PageHead } from './PageHead';
import {
  knowsProxies,
  proxyProblem,
  proxySetting,
  sendingDevices,
} from '../../shared/netproxy';
import { type AgentSetupAt, categoryDesc } from '../../shared/settingsnav';
import { AgentAccounts } from './AgentAccounts';
import { ownDevices } from './AgentSettings';
import { type ProxyBook, ProxyFields, ProxyRow, useProxies } from './ProxyRow';
import { ConfirmDialog } from './ConfirmDialog';
import { Icon } from './Icon';
import { clientKind, isWeb } from './platform';
import {
  keyHeaderChoices,
  keyHeaderHelp,
  keyHeaderLabel,
  addModel,
  canShare,
  allChecked,
  checkProviderForm,
  devicesOfflineNote,
  emptyProviderForm,
  filterRows,
  formOf,
  keyless,
  latencyText,
  maxProviderModels,
  modelRows,
  pickFetched,
  type ProviderForm,
  probeReady,
  probeRequest,
  keptHere,
  noShareNote,
  onLoopback,
  perDevice,
  pickSharing,
  probeDevice,
  setupProblem,
  type SharingChoice,
  sharingChoices,
  sharingLabel,
  sharingNote,
  sharingShown,
  sharingUse,
  shownFetch,
  startFetch,
  type ModelFetch,
  providerKindLabel,
  providerKindTag,
  providerRequest,
  routeChoices,
  routeLabel,
  routeOf,
  routeValue,
  type SavedProvider,
  splitMessage,
  testSummary,
  toggleAll,
  toggleModel,
} from '../../shared/providers';
import type {
  Device,
  Info,
  ProviderDeviceRoute,
  ProviderDeviceState,
  KeyHeader,
  ProviderKind,
  ProviderTestResult,
  ProviderView,
  ProvidersView,
  ProxySetting,
  Sharing,
} from '../../shared/types';

function Err({ text }: { text: string }) {
  return text ? (
    <div className="form-err" role="alert">
      {text}
    </div>
  ) : null;
}

// deviceNamer names devices in provider pages; this device gets （本机）. The web has no device of its own, so there
// every device, the one it reads through included, goes by its own name.
function deviceNamer(
  info: Info | null,
  devices: Device[],
  selfId: string | undefined,
) {
  return (id: string) => {
    if (info && id && id === selfId) return `${info.name}（本机）`;
    return (
      devices.find((d) => d.info.device_id === id)?.info.name ?? '另一台设备'
    );
  };
}

// plainName is a device's name without （本机）, for sentences about another device.
function plainName(devices: Device[], id: string) {
  return (
    devices.find((d) => d.info.device_id === id)?.info.name ?? '另一台设备'
  );
}

// keyHelp is said under the key field: which devices the key reaches depends on who can use the provider (decision 0200).
// away names the home a key typed on this device is sent to.
function keyHelp(s: Sharing, away: string) {
  if (s === 'custom') return '密钥会同步到选了本机直连的设备，不经过服务端。';
  if (s === 'private' || s === 'relay')
    return `${away && `密钥会送到 ${away}，`}${away ? '' : '密钥'}不同步到其他设备，也不经过服务端。`;
  return '密钥会自动同步到你的电脑和服务器，不经过服务端。';
}
const keptKeyHelp = '还没有登录，密钥只保存在这台电脑上。';
const keptDesc =
  'Agent 用哪里的模型：这台电脑上登录的 Agent 账号，或者你添加的第三方 API 和电脑上的本地模型。还没有登录 Rift 账号，供应商和密钥只保存在这台电脑上，登录后可以加入账号。';

// webKeyNote is said where a key would be typed: keys are typed in on a device, never in the browser (decision 0110).
const webKeyNote = '网页版不能填写密钥，请在桌面端填写。';

// SharingPick chooses who can use a provider (decision 0200).
function SharingPick(props: {
  value: Sharing | undefined;
  // sharable: other devices can reach the address themselves.
  sharable: boolean;
  disabled?: boolean;
  onPick: (c: SharingChoice) => void;
}) {
  const now = sharingShown(props.value);
  return (
    <div className="pv-seg" role="radiogroup" aria-label="谁能用">
      {sharingChoices.map((c) => {
        const barred = c === 'shared' && !props.sharable;
        return (
          <button
            key={c}
            type="button"
            role="radio"
            aria-checked={now === c}
            className={now === c ? 'on' : ''}
            disabled={props.disabled || barred}
            title={barred ? `${noShareNote}，不能选共享` : undefined}
            onClick={() => now !== c && props.onPick(c)}
          >
            {sharingLabel[c]}
          </button>
        );
      })}
    </div>
  );
}

// RouteRow is how one device uses the provider: direct, through another device, or not at all. It is only chosen here
// when devices are set one by one.
export function RouteRow(props: {
  v: ProviderView;
  st: ProviderDeviceState;
  name: (id: string) => string;
  // off: no device of the account is online, so nothing can be changed here.
  off: boolean;
  onChanged: (v: ProviderView) => void;
  onError: (msg: string) => void;
}) {
  const { v, st, name } = props;
  const change = async (value: string) => {
    const r = await window.rift.setProviderRoute('', v.provider.id, {
      provider_id: v.provider.id,
      device_id: st.device_id,
      ...routeOf(value),
    } as ProviderDeviceRoute);
    if (r.ok) props.onChanged(r.data);
    else props.onError(r.error);
  };
  const self = st.device_id === v.self.device_id;
  return (
    <div className="gr" aria-label={`${name(st.device_id)} 的连接方式`}>
      <div className="pv-dev">
        <span className="pv-dn">{name(st.device_id)}</span>
        <span className="pv-dm">
          {routeLabel(st, name)}
          {self && v.has_key ? ' · 这台已有密钥' : ''}
          {self && !st.ready && st.reason ? ` · ${st.reason}` : ''}
        </span>
      </div>
      {perDevice(v.provider.sharing) && (
        <select
          className="pv-sel"
          aria-label={`${name(st.device_id)} 怎么使用`}
          value={routeValue(st)}
          disabled={props.off}
          onChange={(e) => void change(e.target.value)}
        >
          {routeChoices(st, v.devices, name).map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </select>
      )}
    </div>
  );
}

// ProviderCard is one provider in the list, with a test of its first model that is only shown, never saved.
export function ProviderCard(props: {
  v: ProviderView;
  name: (id: string) => string;
  devices: Device[];
  off: boolean;
  // kept: nobody is logged in, so there is no other device to share it with.
  kept?: boolean;
  proxies?: ProxyBook;
  onEdit: () => void;
  onChanged: (v: ProviderView) => void;
  onError: (msg: string) => void;
}) {
  const { v, name } = props;
  const p = v.provider;
  const [testing, setTesting] = useState(false);
  const [result, setResult] = useState<{
    model: string;
    by: string;
    r: ProviderTestResult;
  } | null>(null);
  const at = probeDevice(v);
  const model = p.models[0]?.id ?? '';
  const ask = (device: string, proxy?: ProxySetting) =>
    window.rift.testProvider(device, {
      provider_id: p.id,
      kind: p.kind,
      base_url: p.base_url,
      ...(p.key_header ? { key_header: p.key_header } : {}),
      model,
      ...(proxy ? { proxy } : {}),
    });
  const test = async () => {
    setTesting(true);
    const r = await ask(at);
    setTesting(false);
    setResult({
      model,
      by: at && name(at),
      r: r.ok
        ? r.data
        : {
            ok: false,
            message: at ? setupProblem(name(at), r).error : r.error,
          },
    });
  };
  const [sharing, setSharing] = useState(false);
  const share = async (c: SharingChoice) => {
    setSharing(true);
    const r = await window.rift.updateProvider('', p.id, {
      ...providerRequest(formOf(v), p.revision),
      sharing: c,
    });
    setSharing(false);
    if (r.ok) props.onChanged(r.data);
    else props.onError(r.error);
  };
  const kind =
    p.kind === 'local_model' && at
      ? `${providerKindTag[p.kind]} · 在 ${name(at)} 上`
      : providerKindTag[p.kind];
  return (
    <div className="grp pv-card" aria-label={`供应商 ${p.name}`}>
      <div className="gr pv-head">
        <span className="tile">
          <Icon name={p.kind === 'local_model' ? 'cpu' : 'cloud'} size={20} />
        </span>
        <div className="pv-col">
          <div className="pv-title">
            <span className="pv-n">{p.name}</span>
            <span className="pv-kind">{kind}</span>
            <span className="grow" />
            <button
              className="btn ghost"
              disabled={props.off || testing || !model}
              title={at ? `由 ${name(at)} 测试` : undefined}
              onClick={() => void test()}
            >
              {testing ? '测试中…' : '测试'}
            </button>
            <button
              className="btn ghost"
              disabled={props.off}
              onClick={props.onEdit}
            >
              编辑
            </button>
          </div>
          <div className="pv-url">{p.base_url}</div>
          <div className="pv-chips" aria-label="模型">
            {p.models.map((m) => (
              <span key={m.id} className="pv-chip">
                {m.id}
              </span>
            ))}
          </div>
          {result && (
            <div
              className={`pv-stat ${result.r.ok ? 'ok' : 'bad'}`}
              role="status"
            >
              <i className="nd" />
              {testSummary(result.model, result.r, result.by)}
              <span className="pv-when">· 刚刚测试</span>
            </div>
          )}
          {!props.kept && (
            <div className="pv-share">
              <SharingPick
                value={p.sharing}
                sharable={canShare(p.kind, p.base_url)}
                disabled={props.off || sharing}
                onPick={(c) => void share(c)}
              />
              <span className="pv-share-note">
                {sharingNote(p.sharing, p.kind, name(p.home_device_id))}
                {!perDevice(p.sharing) && v.has_key && ' · 这台已有密钥'}
                {!perDevice(p.sharing) &&
                  v.self.mode !== 'off' &&
                  !v.self.ready &&
                  v.self.reason &&
                  ` · ${v.self.reason}`}
              </span>
            </div>
          )}
        </div>
      </div>
      {perDevice(p.sharing) && v.devices.length > 0 && (
        <div className="pv-subs">
          {v.devices.map((st) => (
            <RouteRow
              key={st.device_id}
              v={v}
              st={st}
              name={name}
              off={props.off}
              onChanged={props.onChanged}
              onError={props.onError}
            />
          ))}
        </div>
      )}
      {props.proxies && !props.off && (
        <ProxyRow
          source={p.id}
          devices={sendingDevices(v, props.devices)}
          book={props.proxies}
          test={async (device, proxy) => {
            const r = await ask(device, proxy);
            return r.ok ? r.data : { ok: false, message: r.error };
          }}
        />
      )}
    </div>
  );
}

// ProvidersSection is the list page; adding and editing open their own page. The web shows the same list, read
// through one of the account's own computers or servers, and changes it there too (decision 0110); with none online
// only what the server keeps can be shown. Adding a provider and typing a key stay on the desktop app.
export function ProvidersSection(props: {
  info: Info | null;
  devices: Device[];
  // An agent the user came to install or sign in.
  setup?: AgentSetupAt;
  onOpen: (id: string) => void;
}) {
  const [list, setList] = useState<ProvidersView | null>(null);
  // offline: no device of the account is online, so the list is what rift-server keeps and nothing can be changed.
  const [offline, setOffline] = useState(false);
  const [error, setError] = useState('');

  const web = isWeb();
  const load = useCallback(async () => {
    const r = await window.rift.providers('');
    if (r.ok) {
      setList(r.data);
      setOffline(false);
      setError('');
    } else if (Array.isArray(r.data)) {
      setList({ providers: r.data as ProviderView[], synced: true });
      setOffline(true);
      setError('');
    } else setError(r.error);
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  const name = deviceNamer(props.info, props.devices, list?.self_device_id);
  const proxies = useProxies(props.devices);
  const replace = (v: ProviderView) =>
    setList(
      (l) =>
        l && {
          ...l,
          providers: l.providers.map((x) =>
            x.provider.id === v.provider.id ? v : x,
          ),
        },
    );

  return (
    <section aria-label="模型供应商">
      <PageHead
        title="模型供应商"
        desc={
          keptHere(list) ? keptDesc : categoryDesc('providers', clientKind())
        }
      >
        <button
          className="btn primary"
          disabled={web}
          title={web ? '添加供应商要填写密钥，请在桌面端添加' : undefined}
          onClick={() => props.onOpen('new')}
        >
          <Icon name="plus" size={14} />
          添加供应商
        </button>
      </PageHead>
      {web && !offline && (
        <div className="gh-note pv-note">
          网页版可以查看和修改供应商，但不能添加供应商或填写密钥：请在桌面端操作。
        </div>
      )}
      {offline && (
        <div className="gh-note pv-note" role="status">
          {devicesOfflineNote}
        </div>
      )}
      {list && !list.synced && (
        <div className="gh-note pv-note">
          暂时连不上服务端，显示的是上次同步的内容。
        </div>
      )}
      <Err text={error} />
      {!web && list && !keptHere(list) && (
        <KeptNote onAdded={() => void load()} />
      )}
      <AgentAccounts
        devices={props.devices}
        setup={props.setup}
        proxies={proxies}
      />
      {!!list?.providers.length && <div className="gh">添加的供应商</div>}
      {list?.providers.map((v) => (
        <ProviderCard
          key={v.provider.id}
          v={v}
          name={name}
          devices={props.devices}
          off={offline}
          kept={keptHere(list)}
          proxies={proxies}
          onEdit={() => props.onOpen(v.provider.id)}
          onChanged={replace}
          onError={setError}
        />
      ))}
    </section>
  );
}

const hostOf = (url: string) => {
  try {
    return new URL(url.trim()).host;
  } catch {
    return url;
  }
};

// ProviderEditorPage adds a provider (id 'new', desktop only) or edits one; the key is never read back from riftd.
export function ProviderEditorPage(props: {
  id: string;
  info: Info | null;
  devices: Device[];
  onDone: () => void;
  onTitle: (title: string) => void;
}) {
  const [list, setList] = useState<ProvidersView | null>(null);
  const [loadError, setLoadError] = useState('');
  const { onTitle } = props;
  useEffect(() => {
    void window.rift.providers('').then((r) => {
      if (r.ok) setList(r.data);
      else setLoadError(r.error);
    });
  }, []);
  const creating = props.id === 'new';
  const editing = creating
    ? null
    : (list?.providers.find((v) => v.provider.id === props.id) ?? null);
  useEffect(() => {
    onTitle(
      creating
        ? '添加供应商'
        : editing
          ? `编辑 ${editing.provider.name}`
          : '编辑供应商',
    );
  }, [creating, editing, onTitle]);
  if (loadError) return <Err text={loadError} />;
  if (!list) return null;
  if (!creating && !editing) return <Err text="找不到这个模型供应商" />;
  return (
    <ProviderEditor
      key={props.id}
      editing={editing}
      kept={keptHere(list)}
      devices={props.devices}
      onDone={props.onDone}
    />
  );
}

function ProviderEditor(props: {
  editing: ProviderView | null;
  // kept: nobody is logged in, so it stays on this computer.
  kept: boolean;
  devices: Device[];
  onDone: () => void;
}) {
  const { editing } = props;
  // The web edits through one of the account's devices and never sends a key (decision 0110).
  const web = isWeb();
  const [f, setF] = useState<ProviderForm>(
    editing
      ? formOf(editing)
      : { ...emptyProviderForm(), ...(props.kept ? { sharing: '' } : {}) },
  );
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [showKey, setShowKey] = useState(false);
  const [fetching, setFetch] = useState<ModelFetch>({ state: 'idle' });
  const [capped, setCapped] = useState(false);
  const [filter, setFilter] = useState('');
  const [typed, setTyped] = useState('');
  const [addError, setAddError] = useState('');
  const [testModel, setTestModel] = useState('');
  const [testing, setTesting] = useState(false);
  const [test, setTest] = useState<{
    model: string;
    r: ProviderTestResult;
  } | null>(null);
  // Where a new provider is set up, '' for this device; a saved one is probed on the device that reaches it.
  const [target, setTarget] = useState('');
  const [tooOld, setTooOld] = useState('');
  // Saved, all but its proxy: saving again only tries that.
  const [added, setAdded] = useState('');
  // Only the latest request's answer counts; lastProbe skips refetching what was just fetched.
  const seq = useRef(0);
  const lastProbe = useRef('');
  const chosen = useRef(f.models);
  chosen.current = f.models;
  const opened = useRef(false);

  const at = editing ? probeDevice(editing) : target;
  const atName = at && plainName(props.devices, at);
  const where = useRef(at);
  where.current = at;
  const saved: SavedProvider | null = editing
    ? {
        id: editing.provider.id,
        baseUrl: editing.provider.base_url,
        // Another device knows best whether it has the key.
        hasKey: editing.has_key || !!at,
      }
    : null;
  const ready = probeReady(f, saved);
  const canProbe = ready === 'ok';
  const problem = (r: { status: number; error: string }, device: string) => {
    if (!device) return r.error;
    const p = setupProblem(plainName(props.devices, device), r);
    if (p.old) setTooOld(p.error);
    return p.error;
  };

  const fetchModels = async (
    form: ProviderForm,
    force: boolean,
    device = at,
  ) => {
    if (probeReady(form, saved) !== 'ok') return;
    const full = probeRequest(form, saved);
    const req = web ? keyless(full) : full;
    const sig = device + JSON.stringify(req);
    if (!force && sig === lastProbe.current) return;
    lastProbe.current = sig;
    const n = ++seq.current;
    setFetch((p) => startFetch(p, hostOf(form.baseUrl)));
    const r = await window.rift.listProviderModels(device, req);
    if (n !== seq.current) return;
    if (!r.ok) {
      setFetch({ state: 'error', message: problem(r, device) });
      return;
    }
    if (r.data.unsupported) {
      setFetch({ state: 'unsupported' });
      return;
    }
    const models = r.data.models;
    setFetch({ state: 'done', models, truncated: !!r.data.truncated });
    const picked = pickFetched(chosen.current, models);
    setCapped(picked.capped);
    setF((x) => ({ ...x, models: picked.models }));
  };

  // Editing a provider this device reaches with its saved key lists its models once, on opening.
  useEffect(() => {
    if (opened.current) return;
    opened.current = true;
    if (editing) void fetchModels(f, false);
  });

  const set = (p: Partial<ProviderForm>) => {
    setF((x) => ({ ...x, ...p }));
    if (
      'baseUrl' in p ||
      'apiKey' in p ||
      'kind' in p ||
      'keyHeader' in p ||
      'proxy' in p
    )
      setTest(null);
  };

  // A new provider may need a proxy to be reached at all; a saved one has its own in the list.
  const creating = !editing && !web;
  useEffect(() => {
    if (!creating) return;
    let live = true;
    void window.rift.deviceSettings(target).then((r) => {
      if (!live) return;
      const knows = r.ok && knowsProxies(r.data);
      setF((x) => ({
        ...x,
        proxy: knows ? (x.proxy ?? { mode: 'follow', url: '' }) : undefined,
      }));
    });
    return () => {
      live = false;
    };
  }, [creating, target]);

  // What the last device listed means nothing on the next one; names typed in by hand stay.
  const move = (device: string) => {
    const listed = new Set(
      fetching.state === 'done' ? fetching.models.map((m) => m.id) : [],
    );
    // Another device has its own way out.
    const next = {
      ...f,
      models: f.models.filter((m) => !listed.has(m)),
      proxy: undefined,
    };
    seq.current++;
    lastProbe.current = '';
    chosen.current = next.models;
    setTarget(device);
    setTooOld('');
    setError('');
    setTest(null);
    setCapped(false);
    setFetch({ state: 'idle' });
    setF(next);
    void fetchModels(next, true, device);
  };

  const save = async () => {
    const msg = checkProviderForm(f, !editing);
    if (msg) {
      setError(msg);
      return;
    }
    setBusy(true);
    setError('');
    let id = added;
    if (!id) {
      const full = providerRequest(f, editing?.provider.revision ?? 0);
      const req = web ? keyless(full) : full;
      const r = editing
        ? await window.rift.updateProvider('', editing.provider.id, req)
        : await window.rift.createProvider(target, req);
      if (!r.ok) {
        setBusy(false);
        setError(problem(r, editing ? '' : target));
        return;
      }
      id = r.data.provider.id;
    }
    if (f.proxy && f.proxy.mode !== 'follow') {
      const r = await window.rift.setDeviceSettings(target, {
        proxies: { [id]: proxySetting(f.proxy) },
      });
      if (!r.ok) {
        setBusy(false);
        setAdded(id);
        setError(`供应商已经添加，但代理没存上：${r.error}`);
        return;
      }
    }
    setBusy(false);
    props.onDone();
  };

  const remove = async () => {
    if (!editing) return;
    const r = await window.rift.deleteProvider(
      '',
      editing.provider.id,
      editing.provider.revision,
    );
    setDeleting(false);
    if (!r.ok) {
      setError(r.error);
      return;
    }
    props.onDone();
  };

  const chosenModel = f.models.includes(testModel) ? testModel : f.models[0];
  const runTest = async () => {
    if (!chosenModel) return;
    setTesting(true);
    const full = probeRequest(f, saved, chosenModel);
    const r = await window.rift.testProvider(at, web ? keyless(full) : full);
    setTesting(false);
    // Moved to another device meanwhile.
    if (where.current !== at) return;
    setTest({
      model: chosenModel,
      r: r.ok ? r.data : { ok: false, message: problem(r, at) },
    });
  };

  const add = () => {
    const r = addModel(f.models, typed);
    setAddError(r.error);
    if (!r.error) {
      set({ models: r.models });
      setTyped('');
    }
  };

  // The user's own computers and servers a new provider can be set up on; only this one while logged out.
  const choices = editing || web || props.kept ? [] : ownDevices(props.devices);
  const setupName =
    atName || (choices.find((c) => !c.id)?.d.info.name ?? '本机');
  // Whose provider it is: away is set when that is another device than this one.
  const home = editing?.provider.home_device_id ?? target;
  const away =
    home && home !== editing?.self.device_id
      ? plainName(props.devices, home)
      : '';
  const homeName = away || (web ? plainName(props.devices, home) : '这台电脑');
  const homeOnly = f.sharing === 'private' || f.sharing === 'relay';

  const local = f.kind === 'local_model';
  const fetch = shownFetch(fetching);
  const refetching = fetching.state === 'fetching' && fetch !== fetching;
  const fetched =
    fetch.state === 'done'
      ? fetch.models
      : fetch.state === 'unsupported'
        ? []
        : null;
  const rows = modelRows(f.models, fetched);
  const visible = filterRows(rows, filter);
  const listed = fetch.state === 'done' && fetch.models.length > 0;
  const count = refetching
    ? '正在重新获取…'
    : fetch.state === 'fetching' || fetch.state === 'error' || rows.length === 0
      ? ''
      : fetch.state === 'unsupported'
        ? `已选 ${f.models.length}`
        : `已选 ${f.models.length} / ${rows.length}`;
  // Not off while a list loads or failed: leaving the key field to click 测试 starts a fetch, and the click must still land.
  const testOff = !canProbe || testing || !chosenModel;

  const keyPlaceholder = web
    ? '请在桌面端填写'
    : !editing
      ? local
        ? '本地模型一般不用填'
        : '填写这个服务的密钥'
      : editing.has_key
        ? '这台设备已有密钥（留空不改）'
        : homeOnly && away
          ? `密钥在 ${away} 上（留空不改）`
          : at
            ? `还没收到密钥（留空，继续经 ${atName} 转发）`
            : '这台设备还没有密钥';

  const row = (r: (typeof rows)[number]) => (
    <label key={r.id} className={`pv-mrow${r.manual ? ' manual' : ''}`}>
      <input
        type="checkbox"
        className="pv-cbin"
        aria-label={r.id}
        checked={r.checked}
        onChange={(e) =>
          set({ models: toggleModel(f.models, r.id, e.target.checked) })
        }
      />
      <span className={`pv-cb${r.checked ? ' on' : ''}`}>
        {r.checked && <Icon name="check" size={11} />}
      </span>
      <span className="pv-id">{r.id}</span>
      {r.name && r.name !== r.id && <span className="pv-mdn">{r.name}</span>}
      {r.manual && <span className="pv-tag">手动添加</span>}
    </label>
  );

  const addRow = (hint: string) => (
    <div className="pv-madd">
      <Icon name="plus" size={14} />
      <input
        className="pv-addin mono"
        aria-label="手动添加模型"
        placeholder={hint}
        value={typed}
        spellCheck={false}
        onChange={(e) => {
          setTyped(e.target.value);
          setAddError('');
        }}
        onKeyDown={(e) => {
          if (e.key === 'Enter') {
            e.preventDefault();
            add();
          }
        }}
      />
      {typed.trim() && <span className="pv-tag">回车添加</span>}
    </div>
  );

  let box;
  if (fetch.state === 'fetching')
    box = (
      <div className="pv-mstate" role="status">
        <span className="pv-spin" />
        <div>
          正在获取模型列表…
          <div className="pv-sub">
            {at && `由 ${atName} `}从 {fetch.host} 读取，通常一两秒
          </div>
        </div>
      </div>
    );
  else {
    const msg = fetch.state === 'error' ? splitMessage(fetch.message) : null;
    box = (
      <>
        {msg && (
          <div className="pv-mstate err" role="alert">
            <Icon name="alert" size={16} />
            <div>
              {msg.main}
              {msg.detail && <div className="pv-sub">{msg.detail}</div>}
            </div>
          </div>
        )}
        {fetch.state === 'unsupported' && (
          <div className="pv-mstate" role="status">
            <Icon name="info" size={16} />
            <div>
              这个服务不提供模型列表，请手动填写
              <div className="pv-sub">
                模型名一般写在供应商的接入文档里，例如 kimi-k2.5
              </div>
            </div>
          </div>
        )}
        {fetch.state === 'idle' && rows.length === 0 && (
          <div className="pv-mstate">
            <Icon name="info" size={16} />
            <div>
              {local ? '填好服务地址后' : '填好服务地址和密钥后'}
              会自动获取模型列表
              <div className="pv-sub">也可以直接写模型名，按回车添加</div>
            </div>
          </div>
        )}
        {listed && (
          <div className="pv-mfilter">
            <Icon name="search" size={14} />
            <input
              className="pv-filterin"
              aria-label="筛选模型"
              placeholder={`筛选 ${rows.length} 个模型`}
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
            />
            <button
              type="button"
              className="pv-all"
              onClick={() => set({ models: toggleAll(f.models, visible) })}
            >
              {allChecked(visible) ? '全不选' : '全选'}
            </button>
          </div>
        )}
        {visible.length > 0 && (
          <div className="pv-mlist" role="group" aria-label="模型列表">
            {visible.map(row)}
          </div>
        )}
        {addRow(
          fetch.state === 'error'
            ? '也可以直接写模型名，按回车添加'
            : listed
              ? '列表里没有？写模型名，按回车添加'
              : '写模型名，按回车添加',
        )}
      </>
    );
  }

  const testLine = (() => {
    if (test?.r.ok)
      return (
        <div className="pv-tres" role="status">
          <span className="pv-stat ok">
            <i className="nd" />
            可用 · {test.model} 回复用时 {latencyText(test.r.latency_ms ?? 0)}
            {at && ` · 由 ${atName} 测试`}
          </span>
        </div>
      );
    if (test) {
      const m = splitMessage(test.r.message ?? '');
      return (
        <div className="pv-tres bad" role="status">
          <span className="pv-stat bad">
            <i className="nd" />
            {m.main}
          </span>
          {m.detail && <div className="pv-raw">{m.detail}</div>}
        </div>
      );
    }
    if (testOff || testing) return null;
    return (
      <div className="pv-tres">
        <span className="pv-stat">
          <i className="nd off" />
          保存前可以先测试一下
        </span>
      </div>
    );
  })();

  return (
    <form
      className="grp"
      aria-label={editing ? '编辑供应商' : '添加供应商'}
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <div className="pv-form">
        {editing && at && (
          <div className="pv-banner" role="note">
            <Icon name="info" size={15} />
            <div>
              {editing.self.mode === 'off'
                ? '这台设备不使用它。'
                : `这台设备不直接连它：模型请求经 ${atName} 转发，Agent 在本机运行。`}
              获取模型列表和测试连接都在 {atName} 上进行。
            </div>
          </div>
        )}
        <div className="pv-f">
          <span className="pv-lb" id="pv-kind">
            类型
          </span>
          <div>
            <div className="pv-seg" role="radiogroup" aria-labelledby="pv-kind">
              {(Object.keys(providerKindLabel) as ProviderKind[]).map((k) => (
                <button
                  key={k}
                  type="button"
                  role="radio"
                  aria-checked={f.kind === k}
                  className={f.kind === k ? 'on' : ''}
                  disabled={!!editing}
                  onClick={() => {
                    if (f.kind === k) return;
                    const next = { ...f, kind: k };
                    set({ kind: k });
                    void fetchModels(next, false);
                  }}
                >
                  {providerKindLabel[k]}
                </button>
              ))}
            </div>
          </div>
        </div>
        {choices.length > 1 && (
          <div className="pv-f">
            <label htmlFor="pv-device">在哪台设备上设置</label>
            <select
              id="pv-device"
              className="pv-fi"
              value={target}
              disabled={busy}
              onChange={(e) => move(e.target.value)}
            >
              {choices.map((c) => (
                <option key={c.id} value={c.id} disabled={!c.d.online}>
                  {c.name}
                  {c.d.online ? '' : '（离线）'}
                </option>
              ))}
            </select>
            {tooOld ? (
              <div className="pv-help err" role="alert">
                {tooOld}
              </div>
            ) : (
              target && (
                <div className="pv-help">
                  获取模型列表和测试连接都在 {atName} 上进行。
                </div>
              )
            )}
          </div>
        )}
        <div className="pv-two">
          <div className="pv-f">
            <label htmlFor="pv-name">名称</label>
            <input
              id="pv-name"
              className="pv-fi"
              value={f.name}
              maxLength={40}
              placeholder="例如：智谱 glm"
              onChange={(e) => set({ name: e.target.value })}
            />
          </div>
          <div className="pv-f">
            <label htmlFor="pv-url">服务地址</label>
            <input
              id="pv-url"
              className="pv-fi mono"
              value={f.baseUrl}
              spellCheck={false}
              placeholder={
                local ? 'http://127.0.0.1:11434' : 'https://api.example.com'
              }
              onChange={(e) => set({ baseUrl: e.target.value })}
              onBlur={() => void fetchModels(f, false)}
            />
            {choices.length > 1 && onLoopback(f.baseUrl) && (
              <div className="pv-help">
                {new URL(f.baseUrl.trim()).hostname} 指 {setupName}{' '}
                自己，其他设备要用只能经 {setupName} 转发。
              </div>
            )}
          </div>
        </div>
        <div className="pv-f">
          <label htmlFor="pv-key">密钥{local ? '（可不填）' : ''}</label>
          <div className="pv-fi pv-keybox">
            <input
              id="pv-key"
              className="mono"
              type={showKey ? 'text' : 'password'}
              autoComplete="off"
              spellCheck={false}
              value={f.apiKey}
              disabled={web || f.clearKey}
              placeholder={keyPlaceholder}
              onChange={(e) => set({ apiKey: e.target.value })}
              onBlur={() => void fetchModels(f, false)}
            />
            <button
              type="button"
              className="pv-eye"
              aria-label={showKey ? '隐藏密钥' : '显示密钥'}
              onClick={() => setShowKey((s) => !s)}
            >
              <Icon name={showKey ? 'eye-off' : 'eye'} size={14} />
            </button>
          </div>
          {ready === 'moved' ? (
            <div className="pv-help err">
              改了服务地址，请重新填写密钥再获取模型或测试——已保存的密钥不会发到新地址。
            </div>
          ) : (
            <div className="pv-help">
              {web
                ? webKeyNote
                : props.kept
                  ? keptKeyHelp
                  : keyHelp(f.sharing, away)}
            </div>
          )}
          {editing?.has_key && !web && (
            <label className="init-opt">
              <input
                type="checkbox"
                checked={f.clearKey}
                onChange={(e) => set({ clearKey: e.target.checked })}
              />
              清除密钥（你的所有设备一起清除）
            </label>
          )}
        </div>
        {!props.kept && (
          <div className="pv-f">
            <span className="pv-lb">谁能用</span>
            <div>
              <SharingPick
                value={f.sharing}
                sharable={canShare(f.kind, f.baseUrl)}
                disabled={busy}
                onPick={(c) =>
                  set({ sharing: pickSharing(editing?.provider.sharing, c) })
                }
              />
            </div>
            <div className="pv-help">
              {sharingUse(f.sharing, homeName)}。
              {perDevice(f.sharing) &&
                (editing && perDevice(editing.provider.sharing)
                  ? '在供应商列表里逐台设置。'
                  : '保存后在供应商列表里逐台设置。')}
            </div>
          </div>
        )}
        {f.proxy && (
          <div className="pv-f">
            <span className="pv-lb">代理</span>
            <ProxyFields
              value={f.proxy}
              disabled={busy}
              onChange={(proxy) => {
                const moded = proxy.mode !== f.proxy?.mode;
                set({ proxy });
                if (moded && !proxyProblem(proxy))
                  void fetchModels({ ...f, proxy }, false);
              }}
              onBlur={() => {
                if (f.proxy && !proxyProblem(f.proxy))
                  void fetchModels(f, false);
              }}
            />
          </div>
        )}
        <div className="pv-f">
          <label htmlFor="pv-keyheader">密钥发送方式</label>
          <div>
            <select
              id="pv-keyheader"
              className="pv-sel"
              value={f.keyHeader}
              onChange={(e) => {
                const keyHeader = e.target.value as KeyHeader;
                set({ keyHeader });
                void fetchModels({ ...f, keyHeader }, false);
              }}
            >
              {keyHeaderChoices.map((k) => (
                <option key={k} value={k}>
                  {keyHeaderLabel[k]}
                </option>
              ))}
            </select>
          </div>
          <div className="pv-help">{keyHeaderHelp}</div>
        </div>
        <div className="pv-f">
          <div className="pv-lb pv-mhead">
            模型
            {count && <span className="pv-count">{count}</span>}
            <span className="grow" />
            {canProbe && (
              <button
                type="button"
                className="pv-lnk"
                disabled={fetching.state === 'fetching'}
                onClick={() => void fetchModels(f, true)}
              >
                <Icon name="refresh" size={13} />
                重新获取
              </button>
            )}
          </div>
          <div className="pv-mbox">{box}</div>
          {addError && <div className="pv-help err">{addError}</div>}
          {capped && (
            <div className="pv-help">
              最多选 {maxProviderModels} 个模型，后面的没有勾选。
            </div>
          )}
          {fetch.state === 'done' && fetch.truncated && (
            <div className="pv-help">
              这个服务的模型太多，只列出了前 {fetch.models.length} 个。
            </div>
          )}
          <div className="pv-help">
            勾选的模型会出现在新建任务的模型选择里。
          </div>
        </div>
        <div>
          <div className="pv-tbar">
            <span className="pv-tlbl">测试连接</span>
            <select
              className="pv-sel"
              aria-label="测试用的模型"
              value={chosenModel ?? ''}
              disabled={f.models.length === 0}
              onChange={(e) => setTestModel(e.target.value)}
            >
              {f.models.map((m) => (
                <option key={m} value={m}>
                  {m}
                </option>
              ))}
            </select>
            <button
              type="button"
              className="btn secondary"
              disabled={testOff}
              onClick={() => void runTest()}
            >
              <Icon name="zap" size={13} />
              {testing ? '测试中…' : '测试'}
            </button>
            <span className="pv-cost">会发一条很短的消息，消耗少量额度</span>
          </div>
          {testLine}
        </div>
        <Err text={error} />
      </div>
      <div className="pv-foot">
        <button
          type="submit"
          className="btn primary"
          disabled={busy || (!editing && !!tooOld)}
        >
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
        {editing ? (
          <button
            type="button"
            className="btn ghost danger pv-push"
            onClick={() => setDeleting(true)}
          >
            删除供应商
          </button>
        ) : (
          <span className="pv-foot-note">不测试也能保存</span>
        )}
      </div>
      {deleting && editing && (
        <ConfirmDialog
          title={`删除「${editing.provider.name}」？`}
          body="你所有的设备都不能再用它，正在用它的任务会出错。"
          confirmLabel="删除"
          onConfirm={() => void remove()}
          onCancel={() => setDeleting(false)}
        />
      )}
    </form>
  );
}
