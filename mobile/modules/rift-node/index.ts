import { requireNativeModule } from 'expo';

type RiftNodeModule = {
  joined(): boolean;
  // Resolves with JSON {"url","secret"} once the node is online.
  start(link: string): Promise<string>;
  resume(): void;
  stop(): Promise<void>;
};

export default requireNativeModule<RiftNodeModule>('RiftNode');
