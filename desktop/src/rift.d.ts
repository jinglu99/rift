import type { Info } from './types';

declare global {
  interface Window {
    rift: {
      info(): Promise<Info>;
    };
  }
}
