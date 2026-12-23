import type { PermissionMode } from '../../shared/types';

// The permission mode a new task starts with on this computer, kept in localStorage.
const KEY = 'rift.permission_mode';
const modes: readonly string[] = [
  'ask',
  'auto',
  'all',
] satisfies PermissionMode[];

export function loadDefaultMode(s: Pick<Storage, 'getItem'>): PermissionMode {
  try {
    const v = s.getItem(KEY);
    return v !== null && modes.includes(v) ? (v as PermissionMode) : 'auto';
  } catch {
    return 'auto';
  }
}

export function saveDefaultMode(
  s: Pick<Storage, 'setItem'>,
  m: PermissionMode,
): void {
  try {
    s.setItem(KEY, m);
  } catch {
    // The choice still holds for this session when storage is full or unavailable.
  }
}

export const modeDesc: Record<PermissionMode, string> = {
  ask: '读写文件、运行命令之前都先问你',
  auto: '读写项目里的文件直接做，运行命令先问你',
  all: '都直接做，不再问你，项目以外的文件也能读写',
};
