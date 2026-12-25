import { variant } from './variant';
import { isWeb } from './platform';
import {
  type FormEvent,
  type ReactNode,
  useCallback,
  useEffect,
  useState,
} from 'react';
import {
  type Banner,
  checkLoginForm,
  emptyLoginForm,
  kindLabel,
  type LoginForm,
  loginRequest,
  switchFrom,
} from './account';
import {
  accountDeviceFor,
  checkNewPassword,
  defaultShareDir,
  shareDirs,
} from '../../shared/account';
import { ago, serverCapabilitiesLabel } from '../../shared/devices';
import type {
  Account,
  AccountDevice,
  AdminUser,
  Device,
  InviteResponse,
  LocalAccount,
  LoginCodeResponse,
  ResetPasswordResponse,
  Share,
  UserSummary,
} from '../../shared/types';

function Err({ text }: { text: string }) {
  return text ? (
    <div className="form-err" role="alert">
      {text}
    </div>
  ) : null;
}

function Copyable({ text, label }: { text: string; label: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <div className="cmd" aria-label={label}>
      <span className="mono">{text}</span>
      <button
        className="btn ghost"
        onClick={() => void window.rift.copy(text).then(() => setCopied(true))}
      >
        {copied ? '已复制' : '复制'}
      </button>
    </div>
  );
}

// Confirm asks once more before something that cannot be undone from here.
function Confirm({
  text,
  action,
  busy,
  onYes,
  onNo,
}: {
  text: string;
  action: string;
  busy?: boolean;
  onYes: () => void;
  onNo: () => void;
}) {
  return (
    <div className="confirm" role="alertdialog" aria-label={action}>
      <div className="meta">{text}</div>
      <div className="acts">
        <button className="btn primary" disabled={busy} onClick={onYes}>
          {action}
        </button>
        <button className="btn secondary" disabled={busy} onClick={onNo}>
          取消
        </button>
      </div>
    </div>
  );
}

export function ServerBanner({ banner }: { banner: Banner | null }) {
  if (!banner) return null;
  return (
    <div className={`srv-banner ${banner.level}`} role="status">
      {banner.text}
    </div>
  );
}

// LoginPage fills the window until this device is logged in. Passwords live only in this form's state.
export function LoginPage({
  onDone,
  onLocal,
}: {
  onDone: (switched: boolean) => void;
  // Goes on without an account; the web has no computer to go on with.
  onLocal?: () => void;
}) {
  const [form, setForm] = useState<LoginForm>(emptyLoginForm);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [switching, setSwitching] = useState('');
  const set = (patch: Partial<LoginForm>) =>
    setForm((f) => ({ ...f, ...patch }));
  const invite = form.mode === 'invite';
  const web = isWeb();

  const send = async (confirm: boolean) => {
    setBusy(true);
    setError('');
    const r = await window.rift.login(loginRequest(form, confirm));
    setBusy(false);
    if (r.ok) {
      setForm(emptyLoginForm);
      setSwitching('');
      onDone(confirm);
      return;
    }
    const from = switchFrom(r);
    if (from) {
      setSwitching(from);
      return;
    }
    setForm((f) => ({ ...f, password: '' }));
    setError(r.error);
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const bad = checkLoginForm(form, web);
    if (bad) {
      setError(bad);
      return;
    }
    void send(false);
  };

  return (
    <div className="login">
      <form
        className="login-card"
        aria-label={invite ? '用邀请链接注册' : '登录'}
        onSubmit={submit}
      >
        <h1>{invite ? '用邀请链接注册' : `登录 ${variant.title}`}</h1>
        <p className="meta">
          {invite
            ? '粘贴管理员发给你的邀请链接，设置你的登录名和密码，账号创建后这台电脑同时登录。'
            : web
              ? '登录后，就能在浏览器里使用你账号下的电脑和服务器。'
              : '登录后，你账号下的电脑、服务器和手机可以互相使用。'}
        </p>
        {invite ? (
          <label>
            邀请链接
            <input
              className="inp mono"
              value={form.link}
              placeholder="https://服务端地址/invite/…"
              spellCheck={false}
              autoComplete="off"
              onChange={(e) => set({ link: e.target.value })}
            />
          </label>
        ) : web ? null : (
          <label>
            服务端地址
            <input
              className="inp mono"
              value={form.server}
              placeholder="https://rift.example.com"
              spellCheck={false}
              autoComplete="url"
              onChange={(e) => set({ server: e.target.value })}
            />
          </label>
        )}
        <label>
          {invite ? '设置登录名' : '登录名'}
          <input
            className="inp"
            value={form.login}
            spellCheck={false}
            autoComplete="username"
            onChange={(e) => set({ login: e.target.value })}
          />
        </label>
        <label>
          {invite ? '设置密码' : '密码'}
          <input
            className="inp"
            type="password"
            value={form.password}
            autoComplete={invite ? 'new-password' : 'current-password'}
            onChange={(e) => set({ password: e.target.value })}
          />
        </label>
        <Err text={error} />
        {switching ? (
          <Confirm
            text={`这台设备上次登录的是 ${switching}，换账号会清空本机的任务记录和记忆，包括没登录时建的。`}
            action="清空并登录"
            busy={busy}
            onYes={() => void send(true)}
            onNo={() => {
              setSwitching('');
              setForm((f) => ({ ...f, password: '' }));
            }}
          />
        ) : (
          <div className="acts">
            <button type="submit" className="btn primary" disabled={busy}>
              {busy ? '正在登录…' : invite ? '注册并登录' : '登录'}
            </button>
            {!web && (
              <button
                type="button"
                className="btn ghost"
                onClick={() => {
                  setError('');
                  set({ mode: invite ? 'password' : 'invite', password: '' });
                }}
              >
                {invite ? '用账号密码登录' : '我有邀请链接'}
              </button>
            )}
          </div>
        )}
        {onLocal && !switching && (
          <div className="login-local">
            <button
              type="button"
              className="btn secondary"
              disabled={busy}
              onClick={onLocal}
            >
              先在这台电脑上使用
            </button>
            <p className="meta">
              不需要账号和服务端。之后随时可以登录，这台电脑上的任务会保留。
            </p>
          </div>
        )}
      </form>
    </div>
  );
}

function PasswordForm({ onDone }: { onDone: () => void }) {
  const [old, setOld] = useState('');
  const [next, setNext] = useState('');
  const [again, setAgain] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const bad = !old ? '请填写现在的密码' : checkNewPassword(next, again);
    if (bad) {
      setError(bad);
      return;
    }
    setBusy(true);
    setError('');
    const r = await window.rift.server('PUT', 'password', {
      old_password: old,
      new_password: next,
    });
    setBusy(false);
    setOld('');
    setNext('');
    setAgain('');
    if (!r.ok) {
      setError(r.error);
      return;
    }
    onDone();
  };
  return (
    <form
      className="gr stack"
      aria-label="修改密码"
      onSubmit={(e) => void submit(e)}
    >
      <input
        className="inp"
        type="password"
        aria-label="现在的密码"
        placeholder="现在的密码"
        autoComplete="current-password"
        value={old}
        onChange={(e) => setOld(e.target.value)}
      />
      <input
        className="inp"
        type="password"
        aria-label="新密码"
        placeholder="新密码，至少 8 位"
        autoComplete="new-password"
        value={next}
        onChange={(e) => setNext(e.target.value)}
      />
      <input
        className="inp"
        type="password"
        aria-label="再输一次新密码"
        placeholder="再输一次新密码"
        autoComplete="new-password"
        value={again}
        onChange={(e) => setAgain(e.target.value)}
      />
      <Err text={error} />
      <div>
        <button type="submit" className="btn primary" disabled={busy}>
          {busy ? '正在保存…' : '保存新密码'}
        </button>
      </div>
    </form>
  );
}

// MustChangePassword comes before anything else after an admin reset the password.
export function MustChangePassword({ onDone }: { onDone: () => void }) {
  return (
    <div className="login">
      <div className="login-card">
        <h1>设置新密码</h1>
        <p className="meta">
          管理员重置了你的密码。先设一个只有你知道的新密码，再继续使用。
        </p>
        <div className="grp">
          <PasswordForm onDone={onDone} />
        </div>
      </div>
    </div>
  );
}

function Section({ label, children }: { label: string; children: ReactNode }) {
  return (
    <section aria-label={label}>
      <div className="gh">{label}</div>
      {children}
    </section>
  );
}

export function AccountSection({
  acct,
  onChanged,
}: {
  acct: LocalAccount;
  onChanged: () => void;
}) {
  const a = acct.account;
  const [pw, setPw] = useState(false);
  const [saved, setSaved] = useState(false);
  const [leaving, setLeaving] = useState(false);
  // Values of variables that no other device has: logging out here loses them.
  const [sole, setSole] = useState(0);
  const [busy, setBusy] = useState(false);
  const [directBusy, setDirectBusy] = useState(false);
  const [error, setError] = useState('');
  const toggleDirect = async (on: boolean) => {
    setDirectBusy(true);
    setError('');
    const r = await window.rift.setTryDirect(on);
    setDirectBusy(false);
    if (!r.ok) {
      setError(r.error);
      return;
    }
    onChanged();
  };
  const askLeave = async () => {
    const r = await window.rift.envVarsSole();
    setSole(r.ok ? r.data.count : 0);
    setLeaving(true);
  };
  const logout = async () => {
    setBusy(true);
    const r = await window.rift.logout();
    setBusy(false);
    if (!r.ok) {
      setError(r.error);
      return;
    }
    onChanged();
  };
  return (
    <Section label="账号">
      <div className="grp">
        <div className="gr">
          显示名<span className="v">{a?.display_name || a?.login}</span>
        </div>
        <div className="gr">
          登录名<span className="v mono">{a?.login}</span>
        </div>
        <div className="gr">
          服务端<span className="v mono">{acct.server_url}</span>
        </div>
        {(acct.server_tailnet || acct.server_relay) && (
          <div className="gr">
            连接能力<span className="v">{serverCapabilitiesLabel(acct)}</span>
          </div>
        )}
        {acct.server_tailnet && acct.server_relay && (
          <label className="gr">
            尝试直连
            <input
              className="v"
              type="checkbox"
              disabled={directBusy}
              checked={acct.try_direct ?? true}
              onChange={(e) => void toggleDirect(e.target.checked)}
            />
          </label>
        )}
        <div className="gr">
          {saved ? '密码已修改，已登录的设备不受影响' : '密码'}
          <button className="btn secondary push" onClick={() => setPw(!pw)}>
            {pw ? '收起' : '修改密码'}
          </button>
        </div>
        {pw && (
          <PasswordForm
            onDone={() => {
              setPw(false);
              setSaved(true);
            }}
          />
        )}
        <div className="gr stack">
          {leaving ? (
            <Confirm
              text={
                isWeb()
                  ? '退出后，这个浏览器要重新登录才能使用 Rift；你的设备和任务不受影响。'
                  : '退出后，这台电脑不再和你的其他设备连通，也不能被别人使用；本机的任务记录会保留。用同一个账号重新登录后，设备名和分享会恢复，在这台电脑上填的模型供应商密钥要重新填或从其他设备同步。' +
                    (sole > 0
                      ? `有 ${sole} 个环境变量的值只存在这台电脑上，退出后会删除，不能找回。`
                      : '')
              }
              action={sole > 0 ? '删除并退出' : '退出登录'}
              busy={busy}
              onYes={() => void logout()}
              onNo={() => setLeaving(false)}
            />
          ) : (
            <div>
              <button className="btn secondary" onClick={() => void askLeave()}>
                退出登录
              </button>
            </div>
          )}
          <Err text={error} />
        </div>
      </div>
    </Section>
  );
}

function SharePanel({ device, me }: { device: AccountDevice; me: Account }) {
  const path = `devices/${device.device_id}/shares`;
  const [shares, setShares] = useState<Share[] | null>(null);
  const [users, setUsers] = useState<UserSummary[]>([]);
  const [user, setUser] = useState('');
  const [dirs, setDirs] = useState('');
  const [editing, setEditing] = useState('');
  const [error, setError] = useState('');
  const load = async () => {
    const r = await window.rift.server<Share[]>('GET', path);
    if (r.ok) setShares(r.data);
    else setError(r.error);
  };
  useEffect(() => {
    void load();
    void window.rift
      .server<UserSummary[]>('GET', 'users')
      .then(
        (r) => r.ok && setUsers(r.data.filter((u) => u.user_id !== me.user_id)),
      );
  }, [path]);
  const pick = (id: string) => {
    setUser(id);
    const u = users.find((x) => x.user_id === id);
    setDirs(u ? defaultShareDir(u.login, variant.filesDir) : '');
  };
  const save = async (userID: string, text: string) => {
    setError('');
    const r = await window.rift.server('PUT', path, {
      user_id: userID,
      workdirs: shareDirs(text),
    });
    if (!r.ok) {
      setError(r.error);
      return;
    }
    setUser('');
    setDirs('');
    setEditing('');
    await load();
  };
  const revoke = async (userID: string) => {
    setError('');
    const r = await window.rift.server(
      'DELETE',
      `${path}?user_id=${encodeURIComponent(userID)}`,
    );
    if (!r.ok) setError(r.error);
    await load();
  };
  const name = (s: { display_name: string; login: string }) =>
    s.display_name || s.login;
  const free = users.filter(
    (u) => !shares?.some((s) => s.user_id === u.user_id),
  );
  return (
    <div className="gr stack" aria-label={`分享 ${device.name}`}>
      <div className="meta">
        被分享的人可以在这台{kindLabel(device.kind)}上、用上面已登录的 Agent
        跑任务，只能用下面给他的目录；审批由他自己做。撤销后他正在跑的任务会被中断。
      </div>
      {shares?.length === 0 && <div className="meta">还没有分享给任何人。</div>}
      {shares?.map((s) => (
        <div className="share-row" key={s.user_id} aria-label={name(s)}>
          <b>{name(s)}</b>
          {editing === s.user_id ? (
            <>
              <textarea
                className="inp area mono"
                aria-label="可以访问的目录"
                value={dirs}
                onChange={(e) => setDirs(e.target.value)}
              />
              <button
                className="btn primary"
                onClick={() => void save(s.user_id, dirs)}
              >
                保存
              </button>
            </>
          ) : (
            <>
              <span className="mono dirs">{s.workdirs.join('、')}</span>
              <button
                className="btn ghost"
                onClick={() => {
                  setEditing(s.user_id);
                  setDirs(s.workdirs.join('\n'));
                }}
              >
                改目录
              </button>
              <button
                className="btn ghost"
                onClick={() => void revoke(s.user_id)}
              >
                撤销
              </button>
            </>
          )}
        </div>
      ))}
      {free.length > 0 && (
        <div className="share-row">
          <select
            className="inp"
            aria-label="分享给"
            value={user}
            onChange={(e) => pick(e.target.value)}
          >
            <option value="">选择要分享给谁</option>
            {free.map((u) => (
              <option key={u.user_id} value={u.user_id}>
                {name(u)}
              </option>
            ))}
          </select>
          {user && (
            <>
              <textarea
                className="inp area mono"
                aria-label="可以访问的目录"
                value={dirs}
                onChange={(e) => setDirs(e.target.value)}
              />
              <button
                className="btn primary"
                onClick={() => void save(user, dirs)}
              >
                分享
              </button>
            </>
          )}
        </div>
      )}
      <Err text={error} />
    </div>
  );
}

export type AccountDevices = {
  list: AccountDevice[] | null;
  error: string;
  reload: () => Promise<void>;
};

// useAccountDevices reads the devices logged in to this account from the server, refreshed every 15 seconds.
export function useAccountDevices(loggedIn: boolean): AccountDevices {
  const [list, setList] = useState<AccountDevice[] | null>(null);
  const [error, setError] = useState('');
  const reload = useCallback(async () => {
    const r = await window.rift.server<AccountDevice[]>('GET', 'devices');
    if (r.ok) {
      setList(r.data);
      setError('');
    } else setError(r.error);
  }, []);
  useEffect(() => {
    if (!loggedIn) return;
    void reload();
    const t = setInterval(() => void reload(), 15_000);
    return () => clearInterval(t);
  }, [loggedIn, reload]);
  return { list, error, reload };
}

function RemoveDevice({
  device,
  label,
  onRemoved,
}: {
  device: AccountDevice;
  label: string;
  onRemoved: () => void;
}) {
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const remove = async () => {
    setBusy(true);
    setError('');
    const r = await window.rift.server('DELETE', `devices/${device.device_id}`);
    setBusy(false);
    setAsking(false);
    if (r.ok) onRemoved();
    else setError(r.error);
  };
  return (
    <>
      {asking ? (
        <Confirm
          text={`移除后，${device.name} 马上和你的其他设备断开，需要重新登录才能再用。`}
          action={label}
          busy={busy}
          onYes={() => void remove()}
          onNo={() => setAsking(false)}
        />
      ) : (
        <button className="btn ghost danger" onClick={() => setAsking(true)}>
          {label}
        </button>
      )}
      <Err text={error} />
    </>
  );
}

// DeviceAccountSection is the bottom of one device's page: who it is shared with, and removing it from the account.
export function DeviceAccountSection({
  device,
  me,
  onRemoved,
}: {
  device: AccountDevice;
  me: Account;
  onRemoved: () => void;
}) {
  return (
    <>
      {device.kind !== 'phone' && (
        <section className="dblk" aria-label="分享">
          <h2>分享</h2>
          <div className="grp">
            <SharePanel device={device} me={me} />
          </div>
        </section>
      )}
      {!device.current && (
        <section className="dblk" aria-label="移除">
          <div className="grp">
            <div className="gr">
              <span className="meta">
                从账号里移除，它会退出登录，要再用得重新登录
              </span>
              <span className="push" />
              <RemoveDevice
                device={device}
                label="移除设备"
                onRemoved={onRemoved}
              />
            </div>
          </div>
        </section>
      )}
    </>
  );
}

// MoreDevicesSection lists account devices that have no card above (phones, devices out of reach) and adds a server.
export function MoreDevicesSection({
  acct,
  devices,
  now,
}: {
  acct: AccountDevices;
  devices: Device[];
  now: Date;
}) {
  const [code, setCode] = useState<LoginCodeResponse | null>(null);
  const [error, setError] = useState('');
  const addServer = async () => {
    setError('');
    const r = await window.rift.server<LoginCodeResponse>(
      'POST',
      'login-codes',
    );
    if (r.ok) setCode(r.data);
    else setError(r.error);
  };
  const rest = (acct.list ?? []).filter(
    (a) => !devices.some((d) => accountDeviceFor([a], d)),
  );
  return (
    <section aria-label="我的其他设备">
      {rest.length > 0 && (
        <>
          <div className="gh">其他设备</div>
          <div className="grp">
            {rest.map((d) => (
              <div className="gr" key={d.device_id} aria-label={d.name}>
                <i className="nd off" />
                <span>{d.name}</span>
                <span className="meta">
                  {kindLabel(d.kind)}
                  {d.last_seen_at
                    ? ` · ${ago(d.last_seen_at, now)}在线`
                    : ' · 离线'}
                </span>
                <span className="push" />
                <RemoveDevice
                  device={d}
                  label="移除"
                  onRemoved={() => void acct.reload()}
                />
              </div>
            ))}
          </div>
        </>
      )}
      <div className="grp gap">
        <div className="gr stack" aria-label="添加服务器">
          {code ? (
            <>
              <div className="meta">
                在服务器的终端里运行这条命令，它会装好 Rift 并以你的账号登录。10
                分钟内有效，只能用一次。
              </div>
              <Copyable text={code.command} label="安装命令" />
            </>
          ) : (
            <div>
              <button
                className="btn secondary"
                onClick={() => void addServer()}
              >
                添加服务器
              </button>
            </div>
          )}
          <Err text={error || acct.error} />
        </div>
      </div>
    </section>
  );
}

export function UsersSection({ me }: { me: Account }) {
  const [users, setUsers] = useState<AdminUser[] | null>(null);
  const [error, setError] = useState('');
  const [name, setName] = useState('');
  const [invite, setInvite] = useState<InviteResponse | null>(null);
  const [temp, setTemp] = useState<{ login: string; password: string } | null>(
    null,
  );
  const load = async () => {
    const r = await window.rift.server<AdminUser[]>('GET', 'admin/users');
    if (r.ok) setUsers(r.data);
    else setError(r.error);
  };
  useEffect(() => {
    void load();
  }, []);
  const act = async (
    u: AdminUser,
    what: 'disable' | 'enable' | 'reset-password',
  ) => {
    setError('');
    setTemp(null);
    const r = await window.rift.server<ResetPasswordResponse>(
      'POST',
      `admin/users/${u.user_id}/${what}`,
    );
    if (!r.ok) {
      setError(r.error);
      return;
    }
    if (what === 'reset-password')
      setTemp({ login: u.login, password: r.data.temporary_password });
    await load();
  };
  const sendInvite = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    const r = await window.rift.server<InviteResponse>(
      'POST',
      'admin/invites',
      {
        display_name: name.trim(),
      },
    );
    if (!r.ok) {
      setError(r.error);
      return;
    }
    setInvite(r.data);
    setName('');
  };
  return (
    <Section label="用户">
      <div className="grp">
        {users?.map((u) => (
          <div className="gr" key={u.user_id} aria-label={u.login}>
            <span>{u.display_name || u.login}</span>
            <span className="meta mono">{u.login}</span>
            <span className="meta">
              {[
                u.is_admin && '管理员',
                u.disabled && '已停用',
                `${u.devices} 台设备`,
              ]
                .filter(Boolean)
                .join(' · ')}
            </span>
            <span className="push" />
            {u.user_id !== me.user_id && (
              <>
                <button
                  className="btn ghost"
                  onClick={() => void act(u, 'reset-password')}
                >
                  重置密码
                </button>
                <button
                  className="btn ghost"
                  onClick={() => void act(u, u.disabled ? 'enable' : 'disable')}
                >
                  {u.disabled ? '恢复' : '停用'}
                </button>
              </>
            )}
          </div>
        ))}
        {temp && (
          <div className="gr stack">
            <div className="meta">
              {temp.login}{' '}
              的临时密码，只显示这一次。把它告诉对方，对方登录后要马上改密码。
            </div>
            <Copyable text={temp.password} label="临时密码" />
          </div>
        )}
        <form
          className="gr stack"
          aria-label="邀请"
          onSubmit={(e) => void sendInvite(e)}
        >
          <div className="join-row">
            <input
              className="inp"
              aria-label="对方的显示名"
              placeholder="对方的显示名"
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
            <button
              type="submit"
              className="btn secondary"
              disabled={!name.trim()}
            >
              邀请
            </button>
          </div>
          {invite && (
            <>
              <div className="meta">
                把这条邀请链接发给对方，7
                天内有效，只能用一次。对方打开后设置登录名和密码即可。
              </div>
              <Copyable text={invite.link} label="邀请链接" />
            </>
          )}
        </form>
      </div>
      <Err text={error} />
    </Section>
  );
}
