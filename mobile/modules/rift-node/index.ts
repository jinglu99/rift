import { requireNativeModule } from 'expo';

type RiftNodeModule = {
  // Resolves with JSON {"url","secret"} once the local API is serving, logged in or not.
  start(): Promise<string>;
  resume(): void;
  stop(): Promise<void>;
  // Shows notifications of tasks until unwatch; in the background too when asked, which keeps one of its own in sight.
  watch(scheme: string, background: boolean): Promise<void>;
  unwatch(): Promise<void>;
  // mobilenode.WatchSettings as JSON.
  setWatch(settings: string): void;
  dismiss(taskKey: string): void;
  mayNotify(): boolean | Promise<boolean>;
  // iOS only; Android's question comes with React Native.
  askToNotify?(): Promise<boolean>;
  // Android only: whether the system lets the app work on while the phone sleeps.
  mayRunFreely?(): boolean;
  askToRunFreely?(): void;
  openNotificationSettings(): void | Promise<void>;
  // Android only: whether the user lets the app install apps, and the system's page to allow it.
  mayInstall?(): boolean;
  askToInstall?(): void;
  // Installs the downloaded version, which ends the app; resolves with false when the user said no to the system.
  installUpdate?(): Promise<boolean>;
};

export default requireNativeModule<RiftNodeModule>('RiftNode');
