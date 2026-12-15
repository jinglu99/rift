import type { LocalAccount } from '@shared/types';

import {
  banner,
  checkLoginForm,
  emptyLoginForm,
  kindLabel,
  loginRequest,
  switchFrom,
} from './account';
import { RiftError } from './client';

const pw = {
  ...emptyLoginForm,
  server: 'https://rift.example.com',
  login: 'jinglu',
  password: 'secret12',
};
const inv = {
  ...emptyLoginForm,
  invite: true,
  link: 'https://rift.example.com/invite/abc',
  login: 'amy',
  password: 'secret12',
};

describe('checkLoginForm', () => {
  it.each([
    ['ok', pw, null],
    ['local http ok', { ...pw, server: 'http://127.0.0.1:18080' }, null],
    ['no server', { ...pw, server: ' ' }, '请填写服务端地址'],
    [
      'garbage server',
      { ...pw, server: 'rift' },
      '服务端地址格式不对，应为 https://…',
    ],
    ['lan http ok', { ...pw, server: 'http://192.168.0.8:18080' }, null],
    [
      'public http',
      { ...pw, server: 'http://rift.example.com:18080' },
      '服务端地址要以 https:// 开头（局域网地址可以用 http://）',
    ],
    ['no login', { ...pw, login: '' }, '请填写登录名'],
    ['no password', { ...pw, password: '' }, '请填写密码'],
    ['invite ok', inv, null],
    [
      'bad invite',
      { ...inv, link: 'https://rift.example.com/x' },
      '邀请链接格式不对，请粘贴管理员发给你的整条链接',
    ],
    ['invite no login', { ...inv, login: '' }, '请填写新的登录名'],
  ])('%s', (_name, f, want) => {
    expect(checkLoginForm(f)).toBe(want);
  });
});

describe('loginRequest', () => {
  it('sends the server only for a password login', () => {
    expect(loginRequest({ ...pw, server: ' https://a.b ' })).toEqual({
      server_url: 'https://a.b',
      login: 'jinglu',
      password: 'secret12',
    });
    expect(loginRequest(inv, true)).toEqual({
      invite_link: 'https://rift.example.com/invite/abc',
      login: 'amy',
      password: 'secret12',
      confirm_switch: true,
    });
  });
});

describe('switchFrom', () => {
  it.each([
    [new RiftError(409, 'x', { error: 'x', switch_from: 'amy' }), 'amy'],
    [new RiftError(409, 'x', { error: 'x' }), null],
    [new RiftError(401, 'x', { switch_from: 'amy' }), null],
    [new Error('x'), null],
  ])('%#', (e, want) => {
    expect(switchFrom(e)).toBe(want);
  });
});

describe('banner', () => {
  const now = new Date(2026, 11, 15, 10, 0);
  const off = (expires?: Date): LocalAccount => ({
    logged_in: true,
    server_online: false,
    token_expires_at: expires?.toISOString(),
  });
  const tail = '现在不能登录新设备或移除设备';

  it('says nothing while the server is reachable or the phone is logged out', () => {
    expect(banner(null, now)).toBeNull();
    expect(banner({ logged_in: true, server_online: true }, now)).toBeNull();
    expect(banner({ logged_in: false, server_online: false }, now)).toBeNull();
  });

  it('is calm with hours left and warns under two hours', () => {
    expect(banner(off(new Date(2026, 11, 15, 15, 30)), now)).toEqual({
      level: 'info',
      text: `服务端暂时连不上：已登录的设备还能用到 15:30；${tail}`,
    });
    expect(banner(off(new Date(2026, 11, 15, 11, 59)), now)?.level).toBe(
      'warn',
    );
    expect(banner(off(new Date(2026, 11, 16, 9, 5)), now)?.text).toContain(
      '12月16日 09:05',
    );
  });

  it('warns when the time is up or unknown', () => {
    expect(banner(off(new Date(2026, 11, 15, 9, 0)), now)).toEqual({
      level: 'warn',
      text: `服务端暂时连不上：已登录的设备暂时用不了；${tail}`,
    });
    expect(banner(off(), now)).toEqual({
      level: 'warn',
      text: `服务端暂时连不上：${tail}`,
    });
  });
});

it('kindLabel', () => {
  expect(['computer', 'server', 'phone'].map(kindLabel)).toEqual([
    '电脑',
    '服务器',
    '手机',
  ]);
});
