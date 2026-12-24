import { describe, expect, it } from 'vitest';
import { type DeviceNotice, devicePath, StreamHub } from './hub';
import type { Connection, Notice } from './stream';

function rig() {
  const streams = new Map<
    string,
    {
      running: boolean;
      emit: (n: Notice) => void;
      conn: (c: Connection) => void;
      loads: string[];
      earlier: string[];
      fresh: number;
    }
  >();
  const notices: DeviceNotice[] = [];
  const conns: Connection[] = [];
  const hub = new StreamHub({
    onNotice: (n) => notices.push(n),
    onConnection: (c) => conns.push(c),
    stream: (device, onNotice, onConnection) => {
      const s = {
        running: false,
        emit: onNotice,
        conn: onConnection,
        loads: [] as string[],
        earlier: [] as string[],
        fresh: 0,
      };
      streams.set(device, s);
      return {
        start: () => {
          s.running = true;
          s.fresh++;
        },
        resume: () => (s.running = true),
        stop: () => (s.running = false),
        loadHistory: async (id: string) => {
          if (id === 'broken') throw new Error('设备不在线');
          s.loads.push(id);
        },
        loadEarlier: async (id: string, before: number) => {
          if (id === 'broken') throw new Error('设备不在线');
          s.earlier.push(`${id}@${before}`);
        },
      };
    },
  });
  return { hub, streams, notices, conns };
}

const task = { kind: 'task', task: { id: 't1' } } as unknown as Notice;

describe('StreamHub', () => {
  it('follows this device and each watched device, tagging notices', () => {
    const { hub, streams, notices } = rig();
    hub.watch(['nB']);
    hub.start();
    expect([...streams.keys()]).toEqual(['', 'nB']);
    streams.get('')!.emit(task);
    streams.get('nB')!.emit(task);
    expect(notices.map((n) => n.device)).toEqual(['', 'nB']);
  });

  it('starts and stops remote streams as the watched set changes', () => {
    const { hub, streams } = rig();
    hub.start();
    hub.watch(['nB', 'nC']);
    hub.watch(['nC', '']);
    expect(streams.get('nB')!.running).toBe(false);
    expect(streams.get('nC')!.running).toBe(true);
    hub.stop();
    expect([...streams.values()].some((s) => s.running)).toBe(false);
  });

  it('resumes the stream of a device that comes back instead of starting over', async () => {
    const { hub, streams } = rig();
    hub.start();
    hub.watch(['nB']);
    const first = streams.get('nB')!;
    hub.watch([]);
    expect(await hub.loadHistory('nB', 't1')).toMatchObject({ ok: false });
    hub.watch(['nB']);
    expect(streams.get('nB')).toBe(first);
    expect(first).toMatchObject({ running: true, fresh: 1 });
    // A reloaded window has nothing on screen to keep.
    hub.start();
    expect(streams.get('nB')).not.toBe(first);
  });

  it('reports only this device connection', () => {
    const { hub, streams, conns } = rig();
    hub.watch(['nB']);
    hub.start();
    streams.get('nB')!.conn('down');
    streams.get('')!.conn('up');
    expect(conns).toEqual(['up']);
  });

  it("loads a task's history through its device's stream", async () => {
    const { hub, streams } = rig();
    hub.watch(['nB']);
    hub.start();
    expect(await hub.loadHistory('nB', 't1')).toMatchObject({ ok: true });
    expect(await hub.loadHistory('', 't2')).toMatchObject({ ok: true });
    expect(streams.get('nB')!.loads).toEqual(['t1']);
    expect(streams.get('')!.loads).toEqual(['t2']);
    expect(await hub.loadHistory('nB', 'broken')).toMatchObject({
      ok: false,
      error: '设备不在线',
    });
  });

  it("loads an earlier page through its device's stream", async () => {
    const { hub, streams } = rig();
    hub.watch(['nB']);
    hub.start();
    expect(await hub.loadEarlier('nB', 't1', 51)).toMatchObject({ ok: true });
    expect(streams.get('nB')!.earlier).toEqual(['t1@51']);
    expect(await hub.loadEarlier('nB', 'broken', 51)).toMatchObject({
      ok: false,
      error: '设备不在线',
    });
    expect(await hub.loadEarlier('nX', 't1', 51)).toMatchObject({
      ok: false,
      error: '还没连上这台设备，请稍后重试',
    });
  });

  it('refuses history of a device it does not follow', async () => {
    const { hub } = rig();
    expect(await hub.loadHistory('', 't1')).toMatchObject({ ok: false });
    hub.start();
    expect(await hub.loadHistory('nX', 't1')).toMatchObject({
      ok: false,
      error: '还没连上这台设备，请稍后重试',
    });
  });

  it('builds proxied paths', () => {
    expect(devicePath('', '/v1/tasks')).toBe('/v1/tasks');
    expect(devicePath('n/1', '/v1/tasks')).toBe('/v1/devices/n%2F1/v1/tasks');
  });
});
