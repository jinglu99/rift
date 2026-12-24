import type {
  Device,
  EnvVarDeviceState,
  EnvVarRef,
  EnvVarView,
  Event,
  SaveEnvVarRequest,
} from './types';

// The tool an agent asks the user for a variable with; approving it means the value is there (decision 0171).
export const requestEnvTool = 'mcp__rift__request_env';
export const listEnvTool = 'mcp__rift__list_env';

export const asksForEnvVar = (ev: Event | undefined) =>
  ev?.tool === requestEnvTool;

export const envVarsLead =
  '存放 token、密钥这类凭证。Agent 平时只知道名字和说明，运行某条命令时才用到值，第一次用会先问你。';

export const maxNoteLength = 200;

const reserved = ['PATH', 'HOME', 'SHELL'];
const reservedPrefixes = ['LD_', 'DYLD_', 'ANTHROPIC_', 'CLAUDE_', 'RIFT_'];

// checkEnvName is '' for a name riftd takes, else why not; the same rules as internal/envvars.
export function checkEnvName(name: string): string {
  if (!name) return '请填写名字';
  if (name.length > 64) return '名字最长 64 个字符';
  if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(name) || name.endsWith('\n'))
    return '名字只能用英文字母、数字和下划线，并且不能以数字开头';
  const upper = name.toUpperCase();
  if (reserved.includes(upper)) return `${name} 是系统要用的名字，请换一个`;
  const p = reservedPrefixes.find((x) => upper.startsWith(x));
  return p ? `${p} 开头的名字是系统或 Agent 要用的，请换一个` : '';
}

// isShortValue is whether a value is too short to be hidden in what commands print.
export const isShortValue = (value: string) => {
  const n = value.trim().length;
  return n > 0 && n < 8;
};

// deviceStateText is what to say beside a device's name; '' when it has the value.
export function deviceStateText(d: EnvVarDeviceState, online: boolean): string {
  if (d.state === 'ready') return '';
  if (d.state === 'removing') return online ? '正在删除' : '上线后删除';
  if (d.needs_update) return '需要更新 Rift';
  return online ? '正在送达' : '上线后送达';
}

// nobodyHolds is whether no device is known to have the value any more.
export const nobodyHolds = (v: EnvVarView) =>
  !v.has_value && !Object.values(v.var.held ?? {}).some((rev) => rev > 0);

// codeToCheck is the code to show beside a device: one being ticked that this computer has not sent the value to before,
// since its key is known only from the server; '' for the others.
export const codeToCheck = (
  codes: Record<string, string> | undefined,
  id: string,
  on: boolean,
  is: { self: string; known: string[] },
) => (on && id !== is.self && !is.known.includes(id) && codes?.[id]) || '';

export type EnvDevice = { id: string; name: string; online: boolean };

// envVarRows are the devices a value may go to: the account's own computers and servers, this one first.
export function envVarRows(devices: Device[]): EnvDevice[] {
  return devices
    .filter(
      (d) =>
        d.local || (d.mine && (d.kind === 'computer' || d.kind === 'server')),
    )
    .sort((a, b) => Number(b.local) - Number(a.local))
    .map((d) => ({
      id: d.info.device_id ?? '',
      name: d.local
        ? `${d.info.name}（本机）`
        : d.info.name || d.info.device_id || '',
      online: d.online,
    }));
}

// pickedByDefault ticks this device alone, and with it the device of the task that asks.
export const pickedByDefault = (self: string, taskDevice: string) =>
  taskDevice && taskDevice !== self ? [self, taskDevice] : [self];

// canEdit is whether the value here is the latest: any other is typed in anew.
export const canEdit = (v: EnvVarView) => v.has_value && !v.behind;

// saveNote and saveMark are what an approval card says of a variable a command saves.
export const saveNote = (v: EnvVarRef) =>
  v.note || (v.has_value ? '' : '新变量，只保存在这台设备');

export const saveMark = (v: EnvVarRef) =>
  !v.has_value
    ? ''
    : v.sends_to?.length
      ? `会替换现有的值，并送到 ${v.sends_to.join('、')}`
      : '会替换现有的值';

export type EnvSave =
  | { do: 'create'; req: SaveEnvVarRequest }
  | { do: 'update' | 'replace'; id: string; req: SaveEnvVarRequest };

// requestSave is what to do for an agent that asks for a variable, given the one of that name there may be already; null
// when nothing is missing. It throws, in words for the user, when a value has to be typed in first.
export function requestSave(
  have: EnvVarView | undefined,
  ask: { name: string; note: string; value: string; picked: string[] },
): EnvSave | null {
  const typed = ask.value.trim() !== '';
  const latest = !!have && canEdit(have);
  if (!latest && !typed) throw new Error('请填写值');
  const req: SaveEnvVarRequest = {
    name: have?.var.name ?? ask.name,
    note: have?.var.note || ask.note,
    value: typed ? ask.value : '',
    device_ids: ask.picked,
    revision: have?.var.revision ?? 0,
  };
  if (!have) return { do: 'create', req };
  if (!latest) return { do: 'replace', id: have.var.id, req };
  // Devices ticked here are added: the card is no place to take the value off one. Where it goes already is what this
  // computer recorded; the server's list is not asked.
  const now = have.picked ?? [];
  req.device_ids = [...new Set([...now, ...ask.picked])];
  if (!typed && req.device_ids.length === now.length) return null;
  return { do: 'update', id: have.var.id, req };
}

// waitForValue asks a device for its list until it has name's value, at most tries times.
export async function waitForValue(
  list: () => Promise<
    { ok: true; data: { vars: EnvVarView[] } } | { ok: false }
  >,
  name: string,
  wait: () => Promise<void>,
  tries: number,
): Promise<boolean> {
  for (let i = 0; i < tries; i++) {
    const r = await list();
    if (r.ok && r.data.vars.some((v) => v.var.name === name && v.has_value))
      return true;
    await wait();
  }
  return false;
}
