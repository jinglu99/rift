import { type Connection, EventStream, type Notice } from './stream';
import type { Reply } from './riftd';
import { devicePath } from './routes';

// A notice tagged with the device it came from; '' is this device.
import type { DeviceNotice } from '../../shared/notice';

export type { DeviceNotice };

type Stream = {
  start(): void;
  stop(): void;
  loadHistory(taskId: string): Promise<void>;
};

type Options = {
  onNotice: (n: DeviceNotice) => void;
  // Only this device's connection: remote devices report online/offline through the device list.
  onConnection: (c: Connection) => void;
  stream?: (
    device: string,
    onNotice: (n: Notice) => void,
    onConnection: (c: Connection) => void,
  ) => Stream;
};

export { devicePath };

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
      ((device, onNotice, onConnection) =>
        new EventStream({ device, onNotice, onConnection }));
    return make(
      device,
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

  // loadHistory loads a task's history through the stream that follows its device (decision 0095).
  async loadHistory(device: string, id: string): Promise<Reply<null>> {
    const s = device ? this.remote.get(device) : this.local;
    if (!s)
      return { ok: false, status: 0, error: '还没连上这台设备，请稍后重试' };
    try {
      await s.loadHistory(id);
      return { ok: true, status: 200, data: null };
    } catch (e) {
      return { ok: false, status: 0, error: (e as Error).message };
    }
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
