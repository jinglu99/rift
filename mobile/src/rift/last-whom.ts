import type { Boss } from '@shared/bosses';

import { local } from './local';

const KEY = 'rift.newTask.whom';

// A boss goes by its place: another one may take over there.
export const whomOf = (b: Boss) => `${b.device} ${b.task.category_id}`;

// readWhom is whom the last new conversation on this phone was with, '' for a new agent.
export const readWhom = (): string => local.getItem(KEY) ?? '';

export const rememberWhom = (whom: string) => local.setItem(KEY, whom);
