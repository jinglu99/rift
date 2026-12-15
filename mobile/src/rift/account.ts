import type {
  DeviceKind,
  LocalAccount,
  LocalLoginRequest,
} from '@shared/types';

import { RiftError } from './client';

export type LoginForm = {
  invite: boolean;
  server: string;
  link: string;
  login: string;
  password: string;
};

export const emptyLoginForm: LoginForm = {
  invite: false,
  server: '',
  link: '',
  login: '',
  password: '',
};

const localHosts = ['localhost', '127.0.0.1', '[::1]'];

// Mirrors the node's rule so the user hears it before waiting on a request.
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
  if (!f.invite) {
    if (!f.server.trim()) return '请填写服务端地址';
    const bad = checkServerURL(f.server);
    if (bad) return bad;
  } else if (!/^https?:\/\/[^\s]+\/invite\/[^\s/]+$/.test(f.link.trim())) {
    return '邀请链接格式不对，请粘贴管理员发给你的整条链接';
  }
  if (!f.login.trim()) return f.invite ? '请填写新的登录名' : '请填写登录名';
  if (!f.password) return '请填写密码';
  return null;
}

export function loginRequest(
  f: LoginForm,
  confirmSwitch = false,
): LocalLoginRequest {
  const req: LocalLoginRequest = f.invite
    ? {
        invite_link: f.link.trim(),
        login: f.login.trim(),
        password: f.password,
      }
    : {
        server_url: f.server.trim(),
        login: f.login.trim(),
        password: f.password,
      };
  if (confirmSwitch) req.confirm_switch = true;
  return req;
}

// The previous account's login when the node wants the user to confirm an account switch.
export function switchFrom(e: unknown): string | null {
  if (!(e instanceof RiftError) || e.status !== 409) return null;
  const from = (e.body as { switch_from?: unknown } | undefined)?.switch_from;
  return typeof from === 'string' && from ? from : null;
}

const twoHours = 2 * 60 * 60 * 1000;

function clock(d: Date, now: Date): string {
  const hm = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
  return d.toDateString() === now.toDateString()
    ? hm
    : `${d.getMonth() + 1}月${d.getDate()}日 ${hm}`;
}

export type Banner = { level: 'info' | 'warn'; text: string };

// Tells a logged-in phone that the server is unreachable, and how long its devices still work.
export function banner(a: LocalAccount | null, now: Date): Banner | null {
  if (!a?.logged_in || a.server_online) return null;
  const tail = '现在不能登录新设备或移除设备';
  const until = a.token_expires_at ? new Date(a.token_expires_at) : null;
  if (!until || Number.isNaN(until.getTime()))
    return { level: 'warn', text: `服务端暂时连不上：${tail}` };
  const left = until.getTime() - now.getTime();
  if (left <= 0)
    return {
      level: 'warn',
      text: `服务端暂时连不上：已登录的设备暂时用不了；${tail}`,
    };
  return {
    level: left < twoHours ? 'warn' : 'info',
    text: `服务端暂时连不上：已登录的设备还能用到 ${clock(until, now)}；${tail}`,
  };
}

export function kindLabel(kind: DeviceKind | string | undefined): string {
  return kind === 'server' ? '服务器' : kind === 'phone' ? '手机' : '电脑';
}
