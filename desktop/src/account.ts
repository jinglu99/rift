import type {
  DeviceKind,
  LocalAccount,
  LocalLoginRequest,
} from '../../shared/types';

export type LoginForm = {
  mode: 'password' | 'invite';
  server: string;
  link: string;
  login: string;
  password: string;
};

export const emptyLoginForm: LoginForm = {
  mode: 'password',
  server: '',
  link: '',
  login: '',
  password: '',
};

const localHosts = ['localhost', '127.0.0.1', '[::1]'];

// checkServerURL mirrors riftd's rule so the user hears it before waiting on a request.
export function checkServerURL(raw: string): string | null {
  let u: URL;
  try {
    u = new URL(raw.trim());
  } catch {
    return '服务端地址格式不对，应为 https://…';
  }
  if (u.protocol === 'https:') return null;
  if (u.protocol === 'http:' && localHosts.includes(u.hostname)) return null;
  return '服务端地址必须以 https:// 开头';
}

export function checkLoginForm(f: LoginForm): string | null {
  if (f.mode === 'password') {
    if (!f.server.trim()) return '请填写服务端地址';
    const bad = checkServerURL(f.server);
    if (bad) return bad;
  } else if (!/^https?:\/\/[^\s]+\/invite\/[^\s/]+$/.test(f.link.trim())) {
    return '邀请链接格式不对，请粘贴管理员发给你的整条链接';
  }
  if (!f.login.trim()) return '请填写登录名';
  if (!f.password) return '请填写密码';
  return null;
}

export function loginRequest(
  f: LoginForm,
  confirmSwitch = false,
): LocalLoginRequest {
  const req: LocalLoginRequest =
    f.mode === 'password'
      ? {
          server_url: f.server.trim(),
          login: f.login.trim(),
          password: f.password,
        }
      : {
          invite_link: f.link.trim(),
          login: f.login.trim(),
          password: f.password,
        };
  if (confirmSwitch) req.confirm_switch = true;
  return req;
}

// switchFrom is the previous account's login when riftd wants the user to confirm an account switch.
export function switchFrom(r: {
  ok: boolean;
  status: number;
  data?: unknown;
}): string | null {
  if (r.ok || r.status !== 409) return null;
  const from = (r.data as { switch_from?: unknown } | undefined)?.switch_from;
  return typeof from === 'string' && from ? from : null;
}

export function checkNewPassword(next: string, again: string): string | null {
  if (next.length < 8) return '新密码至少 8 位';
  if (next !== again) return '两次输入的新密码不一样';
  return null;
}

const twoHours = 2 * 60 * 60 * 1000;

function clock(d: Date, now: Date): string {
  const hm = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
  return d.toDateString() === now.toDateString()
    ? hm
    : `${d.getMonth() + 1}月${d.getDate()}日 ${hm}`;
}

export type Banner = { level: 'info' | 'warn'; text: string };

// banner tells a logged-in device that rift-server is unreachable, and how long it can still work.
export function banner(a: LocalAccount | null, now: Date): Banner | null {
  if (!a?.logged_in || a.server_online) return null;
  const tail = '现在不能登录新设备、改分享或移除设备';
  const until = a.token_expires_at ? new Date(a.token_expires_at) : null;
  if (!until || Number.isNaN(until.getTime()))
    return { level: 'warn', text: `服务端暂时连不上：${tail}` };
  const left = until.getTime() - now.getTime();
  if (left <= 0)
    return {
      level: 'warn',
      text: `服务端暂时连不上：其他设备暂时用不了这台设备；${tail}`,
    };
  return {
    level: left < twoHours ? 'warn' : 'info',
    text: `服务端暂时连不上：已登录的设备还能用到 ${clock(until, now)}；${tail}`,
  };
}

export function kindLabel(kind: DeviceKind | string | undefined): string {
  return kind === 'server' ? '服务器' : kind === 'phone' ? '手机' : '电脑';
}

export const defaultShareDir = (login: string) => `~/Rift/${login}`;

// shareDirs reads one directory per line, dropping blanks and repeats.
export function shareDirs(text: string): string[] {
  return [
    ...new Set(
      text
        .split('\n')
        .map((l) => l.trim())
        .filter(Boolean),
    ),
  ];
}
