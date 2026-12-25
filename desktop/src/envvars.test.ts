import { describe, expect, it, vi } from 'vitest';
import {
  asksForEnvVar,
  checkEnvName,
  codeToCheck,
  deviceStateText,
  envVarRows,
  everywhere,
  formSave,
  isShortValue,
  keepsValue,
  kindOf,
  mayBeSaved,
  looksSecret,
  nobodyHolds,
  pickedByDefault,
  requestSave,
  saveMark,
  saveNote,
  waitForValue,
} from '../../shared/envvars';
import { answerInTask, toolLabel } from '../../shared/state';
import type { Device, EnvVarRef, EnvVarView, Event } from '../../shared/types';

const dev = (id: string, extra: Partial<Device> = {}): Device =>
  ({
    info: { device_id: id, name: `n-${id}` },
    online: true,
    local: false,
    mine: true,
    kind: 'computer',
    ...extra,
  }) as Device;

const view = (extra: Partial<EnvVarView> = {}): EnvVarView => ({
  var: {
    id: 'ev_1',
    name: 'TOKEN',
    note: '查数用',
    device_ids: ['a'],
    revision: 3,
    write_id: 'w',
    held: { a: 3 },
  },
  has_value: true,
  devices: [{ device_id: 'a', state: 'ready' }],
  picked: ['a'],
  ...extra,
});

describe('checkEnvName', () => {
  // The same names as TestCheckName in internal/envvars.
  it.each([
    'ACME_APP_KEY',
    '_x',
    'a1',
    'PATHS',
    'HOMEPAGE',
    'LDAP_PASSWORD',
    'MY_ANTHROPIC_KEY',
    'A'.repeat(64),
  ])('takes %s', (n) => expect(checkEnvName(n)).toBe(''));
  it.each([
    '',
    '1A',
    'A-B',
    'A B',
    'A=B',
    '变量',
    'A\n',
    'A'.repeat(65),
    'PATH',
    'path',
    'HOME',
    'SHELL',
    'LD_PRELOAD',
    'DYLD_INSERT_LIBRARIES',
    'ANTHROPIC_BASE_URL',
    'anthropic_base_url',
    'CLAUDE_CODE_OAUTH_TOKEN',
    'RIFT_TASK_FILE',
  ])('refuses %j', (n) => expect(checkEnvName(n)).not.toBe(''));
});

describe('the name of a plain variable', () => {
  // The same names as TestCheckPlainName in internal/envvars.
  it.each([
    'HTTP_PROXY',
    'https_proxy',
    'ALL_PROXY',
    'no_proxy',
    'NODE_OPTIONS',
    'NODE_EXTRA_CA_CERTS',
    'SSL_CERT_FILE',
    'GEMINI_API_KEY',
    'BASH_ENV',
    'ENV',
    'TMPDIR',
    'USER',
    'LOGNAME',
    'PATH',
    '1A',
  ])('refuses %s', (n) => expect(checkEnvName(n, 'plain')).not.toBe(''));
  it.each(['DB_HOST', 'ENVIRONMENT', 'USER_NAME', 'REGION', 'PROXY_HOST'])(
    'takes %s',
    (n) => expect(checkEnvName(n, 'plain')).toBe(''),
  );
  it('leaves secrets alone and says where a proxy goes', () => {
    expect(checkEnvName('HTTP_PROXY')).toBe('');
    expect(checkEnvName('HTTP_PROXY', 'plain')).toContain('启动环境');
  });
});

describe('what saving the form does', () => {
  const form = {
    name: ' DB_HOST ',
    note: '测试库',
    value: 'db.example.com',
    picked: ['me', 'b'],
    self: 'me',
  };
  const plain = (extra: Partial<EnvVarView> = {}) => {
    const v = view({ value: 'old', picked: undefined, ...extra });
    v.var = { ...v.var, kind: 'plain', device_ids: [] };
    return v;
  };
  it('creates a plain one without devices, and a secret as before', () => {
    expect(formSave(undefined, { ...form, kind: 'plain' })).toEqual({
      do: 'create',
      req: {
        name: 'DB_HOST',
        note: '测试库',
        kind: 'plain',
        value: 'db.example.com',
        device_ids: [],
        revision: 0,
      },
    });
    const made = formSave(undefined, form);
    expect(made).toEqual({
      do: 'create',
      req: {
        name: 'DB_HOST',
        note: '测试库',
        value: 'db.example.com',
        device_ids: ['me', 'b'],
        revision: 0,
      },
    });
    // An older server refuses a field it does not know.
    expect(made).not.toHaveProperty('req.kind');
  });
  it('edits one of the same kind and replaces one of the other', () => {
    expect(formSave(plain(), { ...form, kind: 'plain' })).toMatchObject({
      do: 'update',
      id: 'ev_1',
      req: { kind: 'plain', revision: 3 },
    });
    expect(formSave(view(), { ...form, value: '' })).toMatchObject({
      do: 'update',
      req: { value: '' },
    });
    expect(formSave(view(), { ...form, kind: 'plain' })).toMatchObject({
      do: 'replace',
      req: { kind: 'plain', device_ids: [] },
    });
    expect(
      formSave(plain({ behind: true }), { ...form, kind: 'plain' }),
    ).toMatchObject({ do: 'replace' });
  });
  it('keeps the value only of a plain one that becomes a secret', () => {
    expect(formSave(plain(), { ...form, value: '' })).toMatchObject({
      do: 'replace',
      req: { value: '', device_ids: ['me', 'b'] },
    });
    expect(keepsValue(plain(), undefined)).toBe(true);
    expect(keepsValue(view(), undefined)).toBe(true);
    expect(keepsValue(view(), 'plain')).toBe(false);
    expect(keepsValue(plain({ behind: true }), undefined)).toBe(false);
    for (const [v, kind] of [
      [view(), 'plain'],
      [plain(), 'plain'],
      [plain({ has_value: false }), undefined],
      [undefined, undefined],
    ] as const)
      expect(formSave(v, { ...form, value: ' ', kind })).toBe('请填写值');
  });
  it('has the user say what one is that only the server calls plain', () => {
    const away = plain({ has_value: false });
    expect(kindOf(undefined, null)).toBe('secret');
    expect(kindOf(view(), null)).toBe('secret');
    expect(kindOf(view({ has_value: false }), null)).toBe('secret');
    expect(kindOf(plain(), null)).toBe('plain');
    expect(kindOf(plain({ behind: true }), null)).toBe('plain');
    expect(kindOf(away, null)).toBeNull();
    expect(kindOf(away, 'plain')).toBe('plain');
    // Chosen, or typed for, it stays, whatever the variable has become.
    expect(kindOf(plain(), 'secret')).toBe('secret');
    expect(formSave(away, { ...form, undecided: true })).toContain('类型');
  });
  it('minds the devices of a secret only', () => {
    expect(formSave(undefined, { ...form, picked: [] })).toContain('一台');
    expect(formSave(undefined, { ...form, picked: ['b'] })).toContain('本机');
    expect(formSave(plain(), { ...form, picked: ['b'] })).toContain('本机');
    expect(formSave(view(), { ...form, picked: ['b'] })).toMatchObject({
      do: 'update',
    });
    expect(
      formSave(undefined, { ...form, kind: 'plain', picked: [] }),
    ).toMatchObject({ do: 'create' });
  });
});

it('sums up a plain variable that is everywhere', () => {
  const v = view({
    devices: [
      { device_id: 'a', state: 'ready' },
      { device_id: 'b', state: 'ready' },
    ],
  });
  expect(everywhere(v)).toBe(false);
  v.var.kind = 'plain';
  expect(everywhere(v)).toBe(true);
  v.devices[1].state = 'waiting';
  expect(everywhere(v)).toBe(false);
});

it('tells a save that may have gone through from one that was refused', () => {
  expect(mayBeSaved({ status: 502 })).toBe(true);
  expect(mayBeSaved({ status: 0 })).toBe(true);
  expect(mayBeSaved({ status: 409 })).toBe(false);
  expect(mayBeSaved({ status: 400 })).toBe(false);
});

it('knows riftd asking about a value that looks like a credential', () => {
  const said = (data: unknown) =>
    looksSecret({ ok: false, status: 409, error: 'x', data });
  expect(said({ error: 'x', code: 'looks_secret' })).toBe(true);
  expect(said({ error: 'x' })).toBe(false);
  expect(said(undefined)).toBe(false);
  expect(looksSecret({ ok: true, status: 200, data: {} })).toBe(false);
});

it('knows which values are too short to be hidden in output', () => {
  expect(isShortValue('1234567')).toBe(true);
  expect(isShortValue(' 1234567\n')).toBe(true);
  expect(isShortValue('12345678')).toBe(false);
  expect(isShortValue('')).toBe(false);
});

it('says how each device stands', () => {
  const text = (state: 'ready' | 'waiting' | 'removing', online: boolean) =>
    deviceStateText({ device_id: 'a', state }, online);
  expect(text('ready', false)).toBe('');
  expect(text('waiting', true)).toBe('正在送达');
  expect(text('waiting', false)).toBe('上线后送达');
  expect(text('removing', true)).toBe('正在删除');
  expect(text('removing', false)).toBe('上线后删除');
  expect(
    deviceStateText(
      { device_id: 'a', state: 'waiting', needs_update: true },
      true,
    ),
  ).toBe('需要更新 Rift');
});

it('notices a variable whose value is nowhere', () => {
  expect(nobodyHolds(view())).toBe(false);
  const gone = view({ has_value: false });
  expect(nobodyHolds(gone)).toBe(false);
  gone.var.held = {};
  expect(nobodyHolds(gone)).toBe(true);
  expect(nobodyHolds({ ...gone, has_value: true })).toBe(false);
});

it('shows the check code of a device ticked for the first time', () => {
  const codes = { me: 'M', a: 'A', b: 'B' };
  const show = (id: string, on: boolean) =>
    codeToCheck(codes, id, on, { self: 'me', known: ['a'] });
  expect(show('b', true)).toBe('B');
  expect(show('b', false)).toBe('');
  expect(show('a', true)).toBe('');
  expect(show('me', true)).toBe('');
  expect(show('nokey', true)).toBe('');
});

it('offers the account’s own computers and servers, this one first', () => {
  const rows = envVarRows([
    dev('b'),
    dev('p', { kind: 'phone' }),
    dev('s', { mine: false }),
    dev('off', { online: false, kind: 'server' }),
    dev('me', { local: true }),
  ]);
  expect(rows.map((r) => r.id)).toEqual(['me', 'b', 'off']);
  expect(rows[0].name).toBe('n-me（本机）');
  expect(rows[2].online).toBe(false);
});

it('ticks this device, and the one the task runs on', () => {
  expect(pickedByDefault('me', '')).toEqual(['me']);
  expect(pickedByDefault('me', 'box')).toEqual(['me', 'box']);
  expect(pickedByDefault('me', 'me')).toEqual(['me']);
});

describe('requestSave', () => {
  const ask = { name: 'TOKEN', note: '部署', value: 'v', picked: ['me'] };
  it('creates one there is none of', () => {
    expect(requestSave(undefined, ask)).toEqual({
      do: 'create',
      req: {
        name: 'TOKEN',
        note: '部署',
        value: 'v',
        device_ids: ['me'],
        revision: 0,
      },
    });
  });
  it('types a value anew when it is on another device only', () => {
    expect(requestSave(view({ has_value: false }), ask)).toMatchObject({
      do: 'replace',
      id: 'ev_1',
      req: { note: '查数用', revision: 3, value: 'v' },
    });
  });
  it('sends a value this computer has on to the task’s device', () => {
    expect(
      requestSave(view(), { ...ask, value: '', picked: ['a', 'box'] }),
    ).toEqual({
      do: 'update',
      id: 'ev_1',
      req: {
        name: 'TOKEN',
        note: '查数用',
        value: '',
        device_ids: ['a', 'box'],
        revision: 3,
      },
    });
  });
  it('goes by what this computer recorded, not by the server’s list', () => {
    const v = view();
    v.var.device_ids = ['a', 'evil'];
    expect(
      requestSave(v, { ...ask, value: 'new', picked: ['a'] })?.req.device_ids,
    ).toEqual(['a']);
  });
  it('types it anew when the value here is outdated', () => {
    expect(requestSave(view({ behind: true }), ask)?.do).toBe('replace');
    expect(() =>
      requestSave(view({ behind: true }), { ...ask, value: '' }),
    ).toThrow('值');
  });
  it('saves nothing when it is all there', () => {
    expect(
      requestSave(view(), { ...ask, value: '', picked: ['a'] }),
    ).toBeNull();
  });
  it('never puts what is typed on the card into a plain variable', () => {
    // An agent asks for credentials, and that this one is plain may be the server's word alone.
    const v = view({ has_value: false });
    v.var.kind = 'plain';
    const typed = requestSave(v, ask);
    expect(typed).toMatchObject({
      do: 'replace',
      id: 'ev_1',
      req: { value: 'v', device_ids: ['me'] },
    });
    expect(typed).not.toHaveProperty('req.kind');
    // One that is here is on its way to the other device by itself.
    v.has_value = true;
    expect(
      requestSave(v, { ...ask, value: '', picked: ['a', 'box'] }),
    ).toBeNull();
  });
  it('wants a value when there is none here', () => {
    expect(() => requestSave(undefined, { ...ask, value: ' ' })).toThrow('值');
    expect(() =>
      requestSave(view({ has_value: false }), { ...ask, value: '' }),
    ).toThrow('值');
  });
});

describe('waitForValue', () => {
  const wait = vi.fn(async () => {});
  it('returns once the device has it', async () => {
    let n = 0;
    const list = async () => ({
      ok: true as const,
      data: { vars: [view({ has_value: ++n > 2 })] },
    });
    expect(await waitForValue(list, 'TOKEN', wait, 5)).toBe(true);
    expect(n).toBe(3);
  });
  it('gives up, also on a device that does not answer', async () => {
    const list = async () => ({ ok: false as const });
    expect(await waitForValue(list, 'TOKEN', wait, 3)).toBe(false);
  });
});

it('says where a saved value goes', () => {
  const ref = (x: Partial<EnvVarRef>): EnvVarRef => ({
    name: 'A',
    has_value: false,
    ...x,
  });
  expect(saveNote(ref({}))).toBe('新变量，只保存在这台设备');
  expect(saveNote(ref({ has_value: true, note: '旧' }))).toBe('旧');
  expect(saveMark(ref({}))).toBe('');
  expect(saveMark(ref({ has_value: true }))).toBe('会替换现有的值');
  expect(saveMark(ref({ has_value: true, sends_to: ['Astra', 'Air'] }))).toBe(
    '会替换现有的值，并送到 Astra、Air',
  );
});

it('names the steps about variables', () => {
  expect(toolLabel('mcp__rift__request_env', { name: 'A' }, '/w')).toBe(
    '申请环境变量 A',
  );
  expect(toolLabel('mcp__rift__list_env', {}, '/w')).toBe('查看有哪些环境变量');
});

it('leads to the task for what a list cannot show', () => {
  const ev = (x: Partial<Event>) =>
    ({ type: 'permission_request', tool: 'Bash', ...x }) as unknown as Event;
  const ref = [{ name: 'A', has_value: true }];
  expect(answerInTask(undefined)).toBe('');
  expect(answerInTask(ev({}))).toBe('');
  expect(answerInTask(ev({ tool: 'AskUserQuestion' }))).toBe('去回答');
  expect(answerInTask(ev({ tool: 'ExitPlanMode' }))).toBe('去确认');
  expect(answerInTask(ev({ tool: 'mcp__rift__request_env' }))).toBe('去看看');
  expect(answerInTask(ev({ env_vars: ref }))).toBe('去看看');
  expect(answerInTask(ev({ env_saves: ref }))).toBe('去看看');
});

it('recognises the agent asking for a variable', () => {
  const ev = (tool: string): Event =>
    ({
      type: 'permission_request',
      tool,
      input: { name: 'A' },
    }) as unknown as Event;
  expect(asksForEnvVar(ev('mcp__rift__request_env'))).toBe(true);
  expect(asksForEnvVar(ev('Bash'))).toBe(false);
  expect(asksForEnvVar(undefined)).toBe(false);
});
