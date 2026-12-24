import type { AccountDevice, Device } from './types';

export function checkNewPassword(next: string, again: string): string | null {
  if (next.length < 8) return '新密码至少 8 位';
  if (next !== again) return '两次输入的新密码不一样';
  return null;
}

export const defaultShareDir = (login: string, filesDir: string) =>
  `~/${filesDir}/${login}`;

// shareDirs reads one directory per line, dropping blanks and repeats.
export function shareDirs(text: string): string[] {
  return [
    ...new Set(
      text
        .split('\n')
        .map((l) => l.trim())
        .filter(Boolean),
    ),
  ];
}

// accountDeviceFor finds the account's record of a reachable device; riftd reports devices by their server device ID.
export const accountDeviceFor = (
  list: AccountDevice[] | null,
  d: Device,
): AccountDevice | undefined =>
  list?.find((a) => (d.local ? a.current : a.device_id === d.info.device_id));
