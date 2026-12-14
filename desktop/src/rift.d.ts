import type { DeviceInfo } from './types';

declare global {
  interface Window {
    rift: {
      info(): Promise<DeviceInfo>;
    };
  }
}
