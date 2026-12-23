import { efforts, type ModelPick } from '@shared/agentpick';

import { local } from './local';

const KEY = 'rift.newTask.pick';

// readPick is the model the last new task on this phone started with, so that the next one starts the same way.
export function readPick(): ModelPick | null {
  try {
    const v = JSON.parse(local.getItem(KEY) ?? 'null') as ModelPick | null;
    const known =
      v &&
      (v.agent === 'claude-code' || v.agent === 'agy') &&
      typeof v.host === 'string' &&
      typeof v.provider_id === 'string' &&
      typeof v.model === 'string' &&
      efforts.includes(v.effort);
    return known ? v : null;
  } catch {
    return null;
  }
}

export const rememberPick = (p: ModelPick) =>
  local.setItem(KEY, JSON.stringify(p));
