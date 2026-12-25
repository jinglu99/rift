import { agentName } from '../../shared/format';
import type { LocalSettings } from '../../shared/types';

const KEY = 'rift.localUse';

// LocalUse is whether this computer is used without an account (decision 0187): 'on' when the user chose to, 'login'
// once they went to log in after that, '' otherwise.
export type LocalUse = 'on' | 'login' | '';

type Store = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>;

export function readLocalUse(s: Store): LocalUse {
  try {
    const v = s.getItem(KEY);
    return v === 'on' || v === 'login' ? v : '';
  } catch {
    return '';
  }
}

export function saveLocalUse(s: Store, v: LocalUse): LocalUse {
  try {
    if (v) s.setItem(KEY, v);
    else s.removeItem(KEY);
  } catch {
    // It still works for this run when storage is unavailable.
  }
  return v;
}

export const nothingKept = (k: LocalSettings) =>
  k.providers.length + k.agents.length === 0;

// keptText names what this computer keeps from being used without an account.
export function keptText(k: LocalSettings): string {
  const parts = [];
  if (k.providers.length > 0)
    parts.push(`模型供应商「${k.providers.join('」「')}」`);
  if (k.agents.length > 0)
    parts.push(`${k.agents.map((a) => agentName[a]).join('、')} 的模型设置`);
  return parts.join('和 ');
}
