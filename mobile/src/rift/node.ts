export type NodeAddress = { url: string; secret: string };

// The Rift node embedded in the app (decision 0025); a fake one is used in tests.
export type RiftNode = {
  // Resolves once the local API is serving; login state is read from GET /v1/account.
  start(): Promise<NodeAddress>;
  resume(): void;
};

// Expo wraps native rejections as "Call to function ... has been rejected.\n→ Caused by: <message>".
export function nodeErrorMessage(e: unknown): string {
  const msg = e instanceof Error ? e.message : String(e);
  const i = msg.lastIndexOf('Caused by: ');
  return (i >= 0 ? msg.slice(i + 'Caused by: '.length) : msg).trim();
}

export function nativeNode(): RiftNode {
  // Loaded lazily: the native module only exists in the Android build, not in Jest or on the web.
  const mod = require('../../modules/rift-node').default as {
    start(): Promise<string>;
    resume(): void;
  };
  return {
    start: async () => JSON.parse(await mod.start()) as NodeAddress,
    resume: () => mod.resume(),
  };
}
