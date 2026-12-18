import type { LocalLoginRequest } from '../../shared/types';

// The account routes the window may reach through riftd; anything else is refused before it leaves
// the main process. Keep in step with serverclient.Forward's allowlist.
const id = '[A-Za-z0-9_-]+';
const rules: [string, RegExp][] = [
  [
    'GET',
    /^(account|users|accessible-devices|devices|admin\/users|providers)$/,
  ],
  ['PUT', /^password$/],
  [
    'POST',
    new RegExp(
      `^(login-codes|admin/invites|admin/users/${id}/(disable|enable|reset-password))$`,
    ),
  ],
  ['DELETE', new RegExp(`^devices/${id}$`)],
  ['PATCH', new RegExp(`^devices/${id}$`)],
  ['GET', new RegExp(`^devices/${id}/shares$`)],
  ['PUT', new RegExp(`^devices/${id}/shares$`)],
  ['DELETE', new RegExp(`^devices/${id}/shares\\?user_id=${id}$`)],
  ['GET', /^agent-prefs$/],
  ['PUT', new RegExp(`^agent-prefs/${id}$`)],
  ['GET', /^agent-profiles$/],
  ['POST', /^agent-profiles$/],
  ['PUT', new RegExp(`^agent-profiles/${id}$`)],
  ['DELETE', new RegExp(`^agent-profiles/${id}\\?revision=\\d+$`)],
];

export function serverPath(method: unknown, rest: unknown): string | null {
  if (typeof method !== 'string' || typeof rest !== 'string') return null;
  for (const [m, re] of rules)
    if (m === method && re.test(rest)) return `/v1/account/server/${rest}`;
  return null;
}

const loginFields = [
  'server_url',
  'login',
  'password',
  'invite_link',
  'code_link',
] as const;

// loginBody keeps only the login fields riftd knows, as strings, whatever the renderer sent.
export function loginBody(req: unknown): LocalLoginRequest {
  const r = (req ?? {}) as Record<string, unknown>;
  const out: LocalLoginRequest = {};
  for (const k of loginFields) if (typeof r[k] === 'string') out[k] = r[k];
  if (r.confirm_switch === true) out.confirm_switch = true;
  return out;
}
