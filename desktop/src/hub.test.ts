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
    }
  >();
  const notices: DeviceNotice[] = [];
  const conns: Connection[] = [];
  const hub = new StreamHub({
    onNotice: (n) => notices.push(n),
    onConnection: (c) => conns.push(c),
    stream: (path, onNotice, onConnection) => {
      const s = { running: false, emit: onNotice, conn: onConnection };
      streams.set(path, s);
      return {
        start: () => (s.running = true),
        stop: () => (s.running = false),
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
    expect([...streams.keys()]).toEqual([
      '/v1/events',
      '/v1/devices/nB/v1/events',
    ]);
    streams.get('/v1/events')!.emit(task);
    streams.get('/v1/devices/nB/v1/events')!.emit(task);
    expect(notices.map((n) => n.device)).toEqual(['', 'nB']);
  });

  it('starts and stops remote streams as the watched set changes', () => {
    const { hub, streams } = rig();
    hub.start();
    hub.watch(['nB', 'nC']);
    hub.watch(['nC', '']);
    expect(streams.get('/v1/devices/nB/v1/events')!.running).toBe(false);
    expect(streams.get('/v1/devices/nC/v1/events')!.running).toBe(true);
    hub.stop();
    expect([...streams.values()].some((s) => s.running)).toBe(false);
  });

  it('reports only this device connection', () => {
    const { hub, streams, conns } = rig();
    hub.watch(['nB']);
    hub.start();
    streams.get('/v1/devices/nB/v1/events')!.conn('down');
    streams.get('/v1/events')!.conn('up');
    expect(conns).toEqual(['up']);
  });

  it('builds proxied paths', () => {
    expect(devicePath('', '/v1/tasks')).toBe('/v1/tasks');
    expect(devicePath('n/1', '/v1/tasks')).toBe('/v1/devices/n%2F1/v1/tasks');
  });
});
