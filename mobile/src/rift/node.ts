import Constants from 'expo-constants';
import { PermissionsAndroid, Platform } from 'react-native';

export type NodeAddress = { url: string; secret: string };

// The Rift node embedded in the app (decision 0025); a fake one is used in tests.
export type RiftNode = {
  // Resolves once the local API is serving; login state is read from GET /v1/account.
  start(): Promise<NodeAddress>;
  resume(): void;
  notifier?: Notifier;
  updater?: Updater;
};

// Updater installs the version of the app the node has downloaded; only Android lets an app do that.
export type Updater = {
  mayInstall(): boolean;
  // Opens the system's page to allow it.
  askToInstall(): void;
  // Ends the app when it works. Resolves when the user said no to the system, rejects with why it did not work.
  install(): Promise<void>;
};

export type WatchSettings = {
  enabled: boolean;
  // Projects by placeKey, and the task on screen by its key.
  muted: string[];
  // What each project goes by on all devices, by placeKey: what the user said there counts for more than muted.
  projects: Record<string, string>;
  viewing: string;
};

// Notifier tells of tasks that wait for the user or came to an end. The node does it, not the screens: those are gone
// when the system ends the app and starts only its service again (decision 0151).
export type Notifier = {
  // Whether it can go on while the app is put away, which iOS does not let it.
  background: boolean;
  watch(background: boolean): Promise<void>;
  unwatch(): Promise<void>;
  set(s: WatchSettings): void;
  dismiss(taskKey: string): void;
  mayNotify(): Promise<boolean>;
  // Resolves once the user has answered; only asks where the system has such a question.
  askToNotify(): Promise<void>;
  mayRunFreely(): boolean;
  askToRunFreely(): void;
  openSettings(): void;
};

// Expo wraps native rejections as "Call to function ... has been rejected.\n→ Caused by: <message>".
export function nodeErrorMessage(e: unknown): string {
  const msg = e instanceof Error ? e.message : String(e);
  const i = msg.lastIndexOf('Caused by: ');
  return (i >= 0 ? msg.slice(i + 'Caused by: '.length) : msg).trim();
}

export function nativeNode(): RiftNode {
  // Loaded lazily: the native module only exists in the Android build, not in Jest or on the web.
  const mod = (
    require('../../modules/rift-node') as typeof import('../../modules/rift-node')
  ).default;
  const { scheme } = Constants.expoConfig ?? {};
  return {
    start: async () => JSON.parse(await mod.start()) as NodeAddress,
    resume: () => mod.resume(),
    notifier: {
      background: Platform.OS === 'android',
      watch: (background) =>
        mod.watch(
          Array.isArray(scheme) ? scheme[0] : (scheme ?? 'rift'),
          background,
        ),
      unwatch: () => mod.unwatch(),
      set: (s) => mod.setWatch(JSON.stringify(s)),
      dismiss: (key) => mod.dismiss(key),
      mayNotify: async () => mod.mayNotify(),
      askToNotify: async () => {
        await mod.askToNotify?.();
        // Before Android 13 notifications are allowed from the start.
        if (Platform.OS === 'android' && Number(Platform.Version) >= 33)
          await PermissionsAndroid.request(
            PermissionsAndroid.PERMISSIONS.POST_NOTIFICATIONS,
          );
      },
      mayRunFreely: () => mod.mayRunFreely?.() ?? true,
      askToRunFreely: () => mod.askToRunFreely?.(),
      openSettings: () => void mod.openNotificationSettings(),
    },
    updater: mod.installUpdate && {
      mayInstall: () => mod.mayInstall?.() ?? false,
      askToInstall: () => mod.askToInstall?.(),
      install: async () => void (await mod.installUpdate?.()),
    },
  };
}
