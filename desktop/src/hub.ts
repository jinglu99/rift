import { type Connection, EventStream, type Notice } from './stream';

// A notice tagged with the device it came from; '' is this device.
import type { DeviceNotice } from '../../shared/notice';

export type { DeviceNotice };

type Stream = { start(): void; stop(): void };

type Options = {
  onNotice: (n: DeviceNotice) => void;
  // Only this device's connection: remote devices report online/offline through the device list.
  onConnection: (c: Connection) => void;
  stream?: (
    path: string,
    onNotice: (n: Notice) => void,
    onConnection: (c: Connection) => void,
  ) => Stream;
};

export function devicePath(device: string, path: string): string {
  return device ? `/v1/devices/${encodeURIComponent(device)}${path}` : path;
}

// Follows this device's events plus those of every watched remote device, through the local riftd.
export class StreamHub {
  private local: Stream | null = null;
  private remote = new Map<string, Stream>();
  private watched: string[] = [];
  private running = false;

  constructor(private opt: Options) {}

  private make(device: string): Stream {
    const make =
      this.opt.stream ??
      ((path, onNotice, onConnection) =>
        new EventStream({ path, onNotice, onConnection }));
    return make(
      devicePath(device, '/v1/events'),
      (n) => this.opt.onNotice({ ...n, device }),
      device ? () => {} : this.opt.onConnection,
    );
  }

  start() {
    this.stop();
    this.running = true;
    this.local = this.make('');
    this.local.start();
    this.sync();
  }

  stop() {
    this.running = false;
    this.local?.stop();
    this.local = null;
    for (const s of this.remote.values()) s.stop();
    this.remote.clear();
  }

  // watch sets the remote devices to follow; streams for devices no longer listed stop.
  watch(devices: string[]) {
    this.watched = devices.filter(Boolean);
    if (this.running) this.sync();
  }

  private sync() {
    for (const [id, s] of this.remote) {
      if (!this.watched.includes(id)) {
        s.stop();
        this.remote.delete(id);
      }
    }
    for (const id of this.watched) {
      if (this.remote.has(id)) continue;
      const s = this.make(id);
      this.remote.set(id, s);
      s.start();
    }
  }
}
