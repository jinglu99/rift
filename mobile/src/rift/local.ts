import AsyncStorage from '@react-native-async-storage/async-storage';

// What the user chose on this phone, read at once like a browser's localStorage, which the shared rules are made for.
const PREFIX = 'rift.local:';
const cache = new Map<string, string>();
let loading: Promise<void> | undefined;

// loadLocal reads it all once, before the first page shows; what cannot be read starts over.
export function loadLocal(): Promise<void> {
  loading ??= (async () => {
    try {
      const keys = await AsyncStorage.getAllKeys();
      const mine = keys.filter((k) => k.startsWith(PREFIX));
      for (const [k, v] of await AsyncStorage.multiGet(mine))
        if (v !== null && !cache.has(k.slice(PREFIX.length)))
          cache.set(k.slice(PREFIX.length), v);
    } catch {}
  })();
  return loading;
}

export const local = {
  getItem: (key: string) => cache.get(key) ?? null,
  setItem: (key: string, value: string) => {
    cache.set(key, value);
    AsyncStorage.setItem(PREFIX + key, value).catch(() => {});
  },
  removeItem: (key: string) => {
    cache.delete(key);
    AsyncStorage.removeItem(PREFIX + key).catch(() => {});
  },
};

// How the app looks and asks is the phone's; the rest names devices and folders of whoever was logged in.
const stays = new Set([
  'rift.permission_mode',
  'rift.look',
  'rift.notify.enabled',
  'rift.notify.background',
  'rift.notify.asked',
  'rift.pages.server',
]);

export function forgetLocal() {
  for (const k of Array.from(cache.keys()))
    if (!stays.has(k)) local.removeItem(k);
}
export function resetLocal() {
  cache.clear();
  loading = undefined;
}
