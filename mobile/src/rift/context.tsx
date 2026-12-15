import { createContext, useContext } from 'react';

import type { RiftClient } from './client';

// null until the app has joined Rift and its node is running.
export const RiftContext = createContext<RiftClient | null>(null);

export function useRiftClient(): RiftClient | null {
  return useContext(RiftContext);
}
