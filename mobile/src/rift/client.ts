import type { Device, ErrorResponse } from '@shared/types';

// Everything the screens need from the Rift node running inside the app.
export type RiftClient = {
  devices(): Promise<Device[]>;
};

export type Fetch = (url: string, init: RequestInit) => Promise<Response>;

export class RiftError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

// The node listens on a loopback port that other apps can reach too, so every request carries this launch's secret.
export function httpClient(
  base: string,
  secret: string,
  doFetch: Fetch = fetch,
): RiftClient {
  const get = async <T>(path: string): Promise<T> => {
    let res: Response;
    try {
      res = await doFetch(base + path, {
        headers: { Authorization: `Local ${secret}` },
      });
    } catch {
      throw new RiftError(0, '连不上手机里的 Rift，请重新打开 App');
    }
    const text = await res.text();
    if (!res.ok) {
      let msg = text.trim();
      try {
        msg = (JSON.parse(text) as ErrorResponse).error || msg;
      } catch {}
      throw new RiftError(res.status, msg || `请求失败（${res.status}）`);
    }
    return JSON.parse(text) as T;
  };
  return { devices: () => get<Device[]>('/v1/devices') };
}
