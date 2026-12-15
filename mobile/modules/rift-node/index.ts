import { requireNativeModule } from 'expo';

type RiftNodeModule = {
  // Resolves with JSON {"url","secret"} once the local API is serving, logged in or not.
  start(): Promise<string>;
  resume(): void;
  stop(): Promise<void>;
};

export default requireNativeModule<RiftNodeModule>('RiftNode');
