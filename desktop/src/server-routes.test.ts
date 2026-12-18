import { describe, expect, it } from 'vitest';
import { loginBody, serverPath } from './server-routes';

describe('serverPath', () => {
  it.each([
    ['GET', 'devices'],
    ['GET', 'admin/users'],
    ['PUT', 'password'],
    ['POST', 'login-codes'],
    ['POST', 'admin/invites'],
    ['POST', 'admin/users/u_1/reset-password'],
    ['DELETE', 'devices/d_1'],
    ['PATCH', 'devices/d_1'],
    ['GET', 'devices/d_1/shares'],
    ['PUT', 'devices/d_1/shares'],
    ['DELETE', 'devices/d_1/shares?user_id=u_2'],
    ['GET', 'agent-profiles'],
    ['POST', 'agent-profiles'],
    ['PUT', 'agent-profiles/ap_1'],
    ['DELETE', 'agent-profiles/ap_1?revision=3'],
    ['GET', 'providers'],
    ['GET', 'agent-prefs'],
    ['PUT', 'agent-prefs/claude-code'],
  ])('forwards %s %s', (m, rest) => {
    expect(serverPath(m, rest)).toBe(`/v1/account/server/${rest}`);
  });

  it.each([
    ['GET', 'trust'],
    ['POST', 'devices/register'],
    ['GET', 'token'],
    ['DELETE', 'devices'],
    ['PATCH', 'devices'],
    ['PATCH', 'devices/d_1/shares'],
    ['PATCH', 'devices/../trust'],
    ['POST', 'password'],
    ['GET', 'devices/../trust'],
    ['GET', 'devices/d_1/shares?x=1'],
    ['DELETE', 'devices/d_1/shares'],
    ['POST', 'admin/users/u_1/delete'],
    ['GET', 'account?x'],
    ['PUT', 'agent-profiles'],
    ['DELETE', 'agent-profiles/ap_1'],
    ['DELETE', 'agent-profiles/ap_1?revision=x'],
    ['PUT', 'agent-profiles/../password'],
    ['PUT', 'providers/p_1'],
    ['PUT', 'agent-prefs'],
    ['GET', 'agent-prefs/claude-code'],
    ['DELETE', 'agent-prefs/claude-code'],
    ['PUT', 'agent-prefs/../password'],
    ['POST', 'providers'],
    ['DELETE', 'providers/p_1?revision=3'],
    ['GET', 'providers/p_1/route'],
    [1, 'devices'],
    ['GET', null],
  ])('refuses %s %s', (m, rest) => {
    expect(serverPath(m, rest)).toBeNull();
  });
});

describe('loginBody', () => {
  it('keeps the known string fields and an explicit switch confirmation', () => {
    expect(
      loginBody({
        server_url: 'https://r',
        login: 'a',
        password: 'p',
        confirm_switch: true,
        kind: 'phone',
        extra: 1,
      }),
    ).toEqual({
      server_url: 'https://r',
      login: 'a',
      password: 'p',
      confirm_switch: true,
    });
    expect(loginBody({ login: 3, confirm_switch: 'yes' })).toEqual({});
    expect(loginBody(null)).toEqual({});
  });
});
