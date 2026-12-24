import { type Connection, EventStream, type Notice } from './stream';
import type { Reply } from './riftd';
import { devicePath } from '../../shared/routes';

// A notice tagged with the device it came from; '' is this device.
import type { DeviceNotice } from '../../shared/notice';

export type { DeviceNotice };

type Stream = {
  start(): void;
  resume(): void;
  stop(): void;
  loadHistory(taskId: string): Promise<void>;
  loadEarlier(taskId: string, before: number): Promise<void>;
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
  // Streams of devices that went offline, kept so one that comes back goes on from where it was: starting over would
  // empty the conversation on screen until its history is loaded again.
  private parked = new Map<string, Stream>();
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
    this.parked.clear();
  }

  // loadHistory loads a task's latest page through the stream that follows its device (decision 0095).
  async loadHistory(device: string, id: string): Promise<Reply<null>> {
    return this.run(device, (s) => s.loadHistory(id));
  }

  // loadEarlier loads the page before a seq through the stream that follows its device.
  async loadEarlier(
    device: string,
    id: string,
    before: number,
  ): Promise<Reply<null>> {
    return this.run(device, (s) => s.loadEarlier(id, before));
  }

  private async run(
    device: string,
    fn: (s: Stream) => Promise<void>,
  ): Promise<Reply<null>> {
    const s = device ? this.remote.get(device) : this.local;
    if (!s)
      return { ok: false, status: 0, error: '还没连上这台设备，请稍后重试' };
    try {
      await fn(s);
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
        this.parked.set(id, s);
      }
    }
    for (const id of this.watched) {
      if (this.remote.has(id)) continue;
      const back = this.parked.get(id);
      if (back) {
        this.parked.delete(id);
        this.remote.set(id, back);
        back.resume();
        continue;
      }
      const s = this.make(id);
      this.remote.set(id, s);
      s.start();
    }
  }
}
