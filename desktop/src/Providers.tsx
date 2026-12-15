import { useCallback, useEffect, useState } from 'react';
import { ConfirmDialog } from './ConfirmDialog';
import { isWeb } from './platform';
import {
  checkProviderForm,
  emptyProviderForm,
  formOf,
  type ProviderForm,
  providerKindLabel,
  providerRequest,
  routeLabel,
  routeOf,
  routeValue,
} from '../../shared/providers';
import type {
  Device,
  Info,
  ProviderDeviceRoute,
  ProviderDeviceState,
  ProviderKind,
  ProviderView,
  ProvidersView,
} from '../../shared/types';

function Err({ text }: { text: string }) {
  return text ? (
    <div className="form-err" role="alert">
      {text}
    </div>
  ) : null;
}

// ProviderEditor adds a provider or edits one; the key field is never filled in from riftd.
function ProviderEditor(props: {
  editing: ProviderView | null;
  onSaved: () => void;
  onCancel: () => void;
}) {
  const { editing } = props;
  const [f, setF] = useState<ProviderForm>(
    editing ? formOf(editing) : emptyProviderForm(),
  );
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const set = (p: Partial<ProviderForm>) => setF((x) => ({ ...x, ...p }));

  const save = async () => {
    const msg = checkProviderForm(f, !editing);
    if (msg) {
      setError(msg);
      return;
    }
    setBusy(true);
    setError('');
    const req = providerRequest(f, editing?.provider.revision ?? 0);
    const r = editing
      ? await window.rift.updateProvider(editing.provider.id, req)
      : await window.rift.createProvider(req);
    setBusy(false);
    if (!r.ok) {
      setError(r.error);
      return;
    }
    props.onSaved();
  };

  const local = f.kind === 'local_model';
  return (
    <form
      className="gr stack"
      aria-label={editing ? '编辑供应商' : '添加供应商'}
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <div className="pfield">
        <label htmlFor="pv-kind">类型</label>
        <select
          id="pv-kind"
          className="inp"
          value={f.kind}
          disabled={!!editing}
          onChange={(e) => set({ kind: e.target.value as ProviderKind })}
        >
          {(Object.keys(providerKindLabel) as ProviderKind[]).map((k) => (
            <option key={k} value={k}>
              {providerKindLabel[k]}
            </option>
          ))}
        </select>
      </div>
      <div className="pfield">
        <label htmlFor="pv-name">名称</label>
        <input
          id="pv-name"
          className="inp"
          value={f.name}
          maxLength={40}
          placeholder="例如：公司网关"
          onChange={(e) => set({ name: e.target.value })}
        />
      </div>
      <div className="pfield">
        <label htmlFor="pv-url">服务地址</label>
        <input
          id="pv-url"
          className="inp mono"
          value={f.baseUrl}
          spellCheck={false}
          placeholder={
            local ? 'http://127.0.0.1:11434' : 'https://api.example.com'
          }
          onChange={(e) => set({ baseUrl: e.target.value })}
        />
        <div className="meta">
          {local
            ? '只能是这台电脑上的地址。其他设备会借用这台电脑来用它。'
            : '要兼容 Anthropic Messages 接口。'}
        </div>
      </div>
      <div className="pfield">
        <label htmlFor="pv-models">模型</label>
        <textarea
          id="pv-models"
          className="inp mono"
          value={f.models}
          spellCheck={false}
          placeholder="每行一个模型名"
          onChange={(e) => set({ models: e.target.value })}
        />
      </div>
      <div className="pfield">
        <label htmlFor="pv-key">密钥{local ? '（可不填）' : ''}</label>
        <input
          id="pv-key"
          className="inp mono"
          type="password"
          autoComplete="off"
          value={f.apiKey}
          disabled={f.clearKey}
          placeholder={
            editing?.has_key ? '已填写，留空表示不修改' : '只保存在这台电脑上'
          }
          onChange={(e) => set({ apiKey: e.target.value })}
        />
        <div className="meta">
          密钥只保存在这台电脑上，不会上传到服务端，也不会发给其他设备。
        </div>
        {editing?.has_key && (
          <label className="init-opt">
            <input
              type="checkbox"
              checked={f.clearKey}
              onChange={(e) => set({ clearKey: e.target.checked })}
            />
            从这台电脑上删掉密钥
          </label>
        )}
      </div>
      <Err text={error} />
      <div className="acts">
        <button type="submit" className="btn primary" disabled={busy}>
          保存
        </button>
        <button
          type="button"
          className="btn secondary"
          disabled={busy}
          onClick={props.onCancel}
        >
          取消
        </button>
      </div>
    </form>
  );
}

// RouteRow picks how one device uses the provider: automatic, direct, borrowing another device, or not at all.
function RouteRow(props: {
  v: ProviderView;
  st: ProviderDeviceState;
  name: (id: string) => string;
  onChanged: (v: ProviderView) => void;
  onError: (msg: string) => void;
}) {
  const { v, st, name } = props;
  const others = v.devices.filter((d) => d.device_id !== st.device_id);
  const change = async (value: string) => {
    const r = await window.rift.setProviderRoute(v.provider.id, {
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
      <span>{name(st.device_id)}</span>
      <span className="meta">
        {routeLabel(st, name)}
        {self && !st.ready && st.reason ? ` · ${st.reason}` : ''}
      </span>
      <span className="push" />
      <select
        className="inp"
        aria-label={`${name(st.device_id)} 怎么使用`}
        value={routeValue(st)}
        onChange={(e) => void change(e.target.value)}
      >
        <option value="">自动</option>
        <option value="direct">直接连接</option>
        {others.map((o) => (
          <option key={o.device_id} value={`via:${o.device_id}`}>
            借用 {name(o.device_id)}
          </option>
        ))}
        <option value="off">不使用</option>
      </select>
    </div>
  );
}

export function ProvidersSection(props: {
  info: Info | null;
  devices: Device[];
}) {
  const [list, setList] = useState<ProvidersView | null>(null);
  const [error, setError] = useState('');
  const [editing, setEditing] = useState<ProviderView | 'new' | null>(null);
  const [deleting, setDeleting] = useState<ProviderView | null>(null);

  const web = isWeb();
  const load = useCallback(async () => {
    if (web) return;
    const r = await window.rift.providers('');
    if (r.ok) {
      setList(r.data);
      setError('');
    } else setError(r.error);
  }, [web]);
  useEffect(() => {
    void load();
  }, [load]);

  if (web)
    return (
      <section aria-label="模型供应商">
        <div className="gh">模型供应商</div>
        <div className="gh-note">
          模型供应商的密钥只保存在你自己的设备上，不经过服务端，所以网页版不能查看或修改。请在任意一台设备的
          Rift 桌面端里管理，改动会同步到你所有的设备。
        </div>
      </section>
    );

  const name = (id: string) => {
    if (id && id === list?.self_device_id)
      return `${props.info?.name ?? '这台电脑'}（本机）`;
    return (
      props.devices.find((d) => d.info.device_id === id)?.info.name ??
      '另一台设备'
    );
  };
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
  const remove = async (v: ProviderView) => {
    const r = await window.rift.deleteProvider(
      v.provider.id,
      v.provider.revision,
    );
    setDeleting(null);
    if (!r.ok) setError(r.error);
    await load();
  };

  return (
    <section aria-label="模型供应商">
      <div className="gh">模型供应商</div>
      <div className="gh-note">
        除了设备上登录的 Agent 账号，还可以接入第三方 API
        或这台电脑上的本地模型。没填密钥的设备会自动借用填了密钥的设备来用。
      </div>
      {list && !list.synced && (
        <div className="gh-note">
          暂时连不上服务端，显示的是上次同步的内容。
        </div>
      )}
      <Err text={error} />
      {list?.providers.map((v) =>
        editing !== 'new' && editing?.provider.id === v.provider.id ? (
          <div className="grp" key={v.provider.id}>
            <ProviderEditor
              editing={v}
              onSaved={() => {
                setEditing(null);
                void load();
              }}
              onCancel={() => setEditing(null)}
            />
          </div>
        ) : (
          <div
            className="grp"
            key={v.provider.id}
            aria-label={`供应商 ${v.provider.name}`}
          >
            <div className="gr">
              <span>{v.provider.name}</span>
              <span className="meta">
                {providerKindLabel[v.provider.kind]} ·{' '}
                {v.provider.models.length} 个模型 ·{' '}
                {v.has_key ? '这台电脑已填写密钥' : '这台电脑没有密钥'}
              </span>
              <span className="push" />
              <button className="btn ghost" onClick={() => setEditing(v)}>
                编辑
              </button>
              <button
                className="btn ghost danger"
                onClick={() => setDeleting(v)}
              >
                删除
              </button>
            </div>
            <div className="gr">
              <span className="meta mono">{v.provider.base_url}</span>
            </div>
            {v.devices.map((st) => (
              <RouteRow
                key={st.device_id}
                v={v}
                st={st}
                name={name}
                onChanged={replace}
                onError={setError}
              />
            ))}
          </div>
        ),
      )}
      <div className="grp">
        {editing === 'new' ? (
          <ProviderEditor
            editing={null}
            onSaved={() => {
              setEditing(null);
              void load();
            }}
            onCancel={() => setEditing(null)}
          />
        ) : (
          <button className="gr prow" onClick={() => setEditing('new')}>
            添加供应商
          </button>
        )}
      </div>
      {deleting && (
        <ConfirmDialog
          title={`删除「${deleting.provider.name}」？`}
          body="你所有的设备都不能再用它，正在用它的任务会出错。"
          confirmLabel="删除"
          onConfirm={() => void remove(deleting)}
          onCancel={() => setDeleting(null)}
        />
      )}
    </section>
  );
}
