import { describe, expect, it } from 'vitest';
import { forEachTask, perDevice } from '../../shared/bulk';
import type { DeviceTask } from '../../shared/state';
import { aTask } from './testtask';

const t = (device: string, id: string): DeviceTask => ({
  ...aTask({ id }),
  device,
  key: `${device}/${id}`,
});
const many = (device: string, n: number) =>
  Array.from({ length: n }, (_, i) => t(device, `t${i}`));

describe('forEachTask', () => {
  it('asks each device for a few at a time, and one slow device does not hold up another', async () => {
    const now: Record<string, number> = {};
    const most: Record<string, number> = {};
    const order: string[] = [];
    // The slow device answers nothing until the quick one is through: no clock decides who is first.
    let quickLeft = 9;
    let release = () => {};
    const quickDone = new Promise<void>((ok) => (release = ok));
    const seen: number[] = [];
    const r = await forEachTask(
      [...many('slow', 6), ...many('quick', 9)],
      async (x) => {
        now[x.device] = (now[x.device] ?? 0) + 1;
        most[x.device] = Math.max(most[x.device] ?? 0, now[x.device]);
        await (x.device === 'slow'
          ? quickDone
          : new Promise((ok) => setTimeout(ok)));
        now[x.device]--;
        if (x.device === 'quick' && --quickLeft === 0) release();
        order.push(x.device);
        return '';
      },
      (n) => seen.push(n),
    );
    expect(most).toEqual({ slow: perDevice, quick: perDevice });
    expect(order.slice(0, 9)).toEqual(Array(9).fill('quick'));
    expect(r.done.length).toBe(15);
    expect(seen).toEqual(Array.from({ length: 15 }, (_, i) => i + 1));
  });

  it('goes on after one fails, and says which and why', async () => {
    const r = await forEachTask(many('d', 6), async (x) => {
      if (x.id === 't1') return '任务正在运行';
      if (x.id === 't4') throw new Error('断开了');
      return '';
    });
    expect(r.done.map((x) => x.id).sort()).toEqual(['t0', 't2', 't3', 't5']);
    expect(r.failed.map((f) => [f.task.id, f.error]).sort()).toEqual([
      ['t1', '任务正在运行'],
      ['t4', 'Error: 断开了'],
    ]);
  });
});
