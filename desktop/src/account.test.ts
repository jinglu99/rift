import { describe, expect, it } from 'vitest';
import {
  accountDeviceFor,
  checkNewPassword,
  defaultShareDir,
  shareDirs,
} from '../../shared/account';
import {
  banner,
  checkLoginForm,
  emptyLoginForm,
  kindLabel,
  loginRequest,
  switchFrom,
} from './account';
import { checkServerURL } from '../../shared/serverurl';
import type { AccountDevice, Device, LocalAccount } from '../../shared/types';

const bad = '服务端地址要以 https:// 开头（局域网地址可以用 http://）';

describe('checkServerURL', () => {
  it.each([
    ['https://rift.example.com', null],
    ['https://8.8.8.8', null],
    ['http://localhost:8080', null],
    ['http://127.0.0.1:9', null],
    ['http://[::1]:9', null],
    ['http://10.0.0.1', null],
    ['http://172.16.0.1:8090', null],
    ['http://172.31.255.254', null],
    ['http://192.168.0.8:8090', null],
    ['http://[fd00::1]:8090', null],
    ['http://[fc00::1]', null],
    ['http://172.15.0.1', bad],
    ['http://172.32.0.1', bad],
    ['http://8.8.8.8', bad],
    ['http://[fe80::1]', bad],
    ['http://[2001:db8::1]', bad],
    ['http://rift.example.com', bad],
    ['http://foo.local', bad],
    ['http://10.0.0.1.nip.io', bad],
    ['ftp://rift.example.com', bad],
    ['rift.example.com', '服务端地址格式不对，应为 https://…'],
  ])('%s', (url, want) => {
    expect(checkServerURL(url)).toBe(want);
  });
});

describe('login form', () => {
  const pw = {
    ...emptyLoginForm,
    server: 'https://r.example.com',
    login: ' jinglu ',
    password: 'secret 12',
  };
  const inv = {
    ...emptyLoginForm,
    mode: 'invite' as const,
    link: 'https://r.example.com/invite/ABC',
    login: 'amy',
    password: 'pw',
  };

  it('accepts complete forms', () => {
    expect(checkLoginForm(pw)).toBeNull();
    expect(checkLoginForm(inv)).toBeNull();
  });

  it.each([
    [{ ...pw, server: '' }, '请填写服务端地址'],
    [{ ...pw, server: 'http://r.example.com' }, bad],
    [{ ...pw, login: '  ' }, '请填写登录名'],
    [{ ...pw, password: '' }, '请填写密码'],
    [
      { ...inv, link: 'https://r.example.com#CODE' },
      '邀请链接格式不对，请粘贴管理员发给你的整条链接',
    ],
    [
      { ...inv, link: 'https://r.example.com/invite/' },
      '邀请链接格式不对，请粘贴管理员发给你的整条链接',
    ],
    [
      { ...inv, link: 'https://r.example.com/invite/ABC/x' },
      '邀请链接格式不对，请粘贴管理员发给你的整条链接',
    ],
  ])('refuses %#', (f, want) => {
    expect(checkLoginForm(f)).toBe(want);
  });

  it('builds the request for each mode, with the switch confirmation only when asked', () => {
    expect(loginRequest(pw)).toEqual({
      server_url: 'https://r.example.com',
      login: 'jinglu',
      password: 'secret 12',
    });
    expect(loginRequest(inv, true)).toEqual({
      invite_link: 'https://r.example.com/invite/ABC',
      login: 'amy',
      password: 'pw',
      confirm_switch: true,
    });
  });

  it('reads the previous account from a 409 only', () => {
    expect(
      switchFrom({
        ok: false,
        status: 409,
        data: { error: 'x', switch_from: 'bob' },
      }),
    ).toBe('bob');
    expect(
      switchFrom({ ok: false, status: 409, data: { error: '已经登录' } }),
    ).toBeNull();
    expect(
      switchFrom({ ok: false, status: 401, data: { switch_from: 'bob' } }),
    ).toBeNull();
    expect(
      switchFrom({ ok: true, status: 200, data: { switch_from: 'bob' } }),
    ).toBeNull();
  });
});

describe('checkNewPassword', () => {
  it('needs 8 characters typed twice the same', () => {
    expect(checkNewPassword('12345678', '12345678')).toBeNull();
    expect(checkNewPassword('1234567', '1234567')).toBe('新密码至少 8 位');
    expect(checkNewPassword('12345678', '12345679')).toBe(
      '两次输入的新密码不一样',
    );
  });
});

describe('banner', () => {
  const now = new Date(2026, 11, 15, 10, 0);
  const offline = (expires?: Date): LocalAccount => ({
    logged_in: true,
    server_online: false,
    token_expires_at: expires?.toISOString(),
  });

  it('stays quiet while the server answers or the device is logged out', () => {
    expect(banner(null, now)).toBeNull();
    expect(banner({ logged_in: true, server_online: true }, now)).toBeNull();
    expect(banner({ logged_in: false, server_online: false }, now)).toBeNull();
  });

  it('says until when the devices keep working', () => {
    expect(banner(offline(new Date(2026, 11, 15, 20, 5)), now)).toEqual({
      level: 'info',
      text: '服务端暂时连不上：已登录的设备还能用到 20:05；现在不能登录新设备、改分享或移除设备',
    });
    expect(banner(offline(new Date(2026, 11, 16, 9, 30)), now)?.text).toContain(
      '12月16日 09:30',
    );
  });

  it('warns under two hours and once expired', () => {
    expect(banner(offline(new Date(2026, 11, 15, 11, 59)), now)?.level).toBe(
      'warn',
    );
    expect(banner(offline(new Date(2026, 11, 15, 12, 0)), now)?.level).toBe(
      'info',
    );
    expect(banner(offline(new Date(2026, 11, 15, 9, 0)), now)).toEqual({
      level: 'warn',
      text: '服务端暂时连不上：其他设备暂时用不了这台设备；现在不能登录新设备、改分享或移除设备',
    });
    expect(banner(offline(), now)?.level).toBe('warn');
  });

  it('mentions relay-only devices when a relay device or relay-only account is present', () => {
    expect(banner(offline(new Date(2026, 11, 15, 20, 5)), now, true)).toEqual({
      level: 'warn',
      text: '服务端暂时连不上：只能经服务端中转的设备暂时用不了；已登录的设备还能用到 20:05；现在不能登录新设备、改分享或移除设备',
    });
    expect(
      banner(
        {
          ...offline(new Date(2026, 11, 15, 20, 5)),
          server_relay: true,
          tailnet: false,
        },
        now,
      )?.text,
    ).toContain('只能经服务端中转的设备暂时用不了');
  });
});

describe('labels and share directories', () => {
  it('names device kinds', () => {
    expect([
      kindLabel('computer'),
      kindLabel('server'),
      kindLabel('phone'),
      kindLabel(undefined),
    ]).toEqual(['电脑', '服务器', '手机', '电脑']);
  });
  it('suggests a directory named after the person', () => {
    expect(defaultShareDir('amy', 'Rift')).toBe('~/Rift/amy');
  });
  it('reads one directory per line', () => {
    expect(shareDirs(' ~/Rift/amy \n\n/srv/data\n~/Rift/amy')).toEqual([
      '~/Rift/amy',
      '/srv/data',
    ]);
  });
});

describe('accountDeviceFor', () => {
  const acct = (id: string, node: string, current = false): AccountDevice => ({
    device_id: id,
    name: id,
    kind: 'computer',
    platform: 'darwin',
    node_id: node,
    created_at: '',
    last_seen_at: '',
    current,
  });
  const list = [acct('d_desk', 'n1', true), acct('d_box', 'n2')];
  const dev = (id: string, local = false) =>
    ({ info: { device_id: id }, local }) as Device;

  it('finds this computer by current', () => {
    expect(accountDeviceFor(list, dev('d_desk', true))?.device_id).toBe(
      'd_desk',
    );
  });
  it('finds another device by its server device id', () => {
    expect(accountDeviceFor(list, dev('d_box'))?.device_id).toBe('d_box');
  });
  it('finds nothing for a device not in the account', () => {
    expect(accountDeviceFor(list, dev('d_other'))).toBeUndefined();
    expect(accountDeviceFor(null, dev('d_box'))).toBeUndefined();
  });
});

describe('checkLoginForm on the web', () => {
  const f = { ...emptyLoginForm, login: 'mom', password: 'pw' };
  it('needs no server address, only a login and password', () => {
    expect(checkLoginForm(f)).toBe('请填写服务端地址');
    expect(checkLoginForm(f, true)).toBeNull();
    expect(checkLoginForm({ ...f, login: ' ' }, true)).toBe('请填写登录名');
    expect(checkLoginForm({ ...f, password: '' }, true)).toBe('请填写密码');
  });
});
