import { describe, expect, it } from 'vitest';
import { ALL, columnsOf, headline } from '../../shared/board';
import {
  boardNotes,
  type Look,
  missing,
  tasksAway,
} from '../../shared/outofsight';
import type { Device, TodoList } from '../../shared/types';

const dev = (id: string, online: boolean, over: Partial<Device> = {}) =>
  ({
    info: { device_id: id, name: id.slice(2) },
    online,
    local: false,
    mine: true,
    kind: 'computer',
    ...over,
  }) as Device;
const board: TodoList = { todos: [] };
const desk = dev('d_desk', true, { local: true });
const none = { boards: {}, failed: {}, unlisted: false };

describe('boardNotes', () => {
  it('says nothing while every device answers', () => {
    expect(
      boardNotes({ ...none, devices: [desk, dev('d_box', true)] }),
    ).toEqual([]);
  });
  it('names the devices and why, and tells what is gone from what is old', () => {
    expect(
      boardNotes({
        ...none,
        devices: [
          desk,
          dev('d_box', false),
          dev('d_nas', false),
          dev('d_old', true),
          dev('d_far', false, { error: '版本不兼容，请升级' }),
          dev('d_kept', false),
          dev('d_phone', false, { kind: 'phone' }),
          dev('d_friend', false, { mine: false }),
        ],
        boards: { d_kept: board },
        failed: { d_old: '这台设备的 Rift 版本太旧，更新后才能用' },
      }),
    ).toEqual([
      '看不到「old」上的事：这台设备的 Rift 版本太旧，更新后才能用',
      '看不到「box」、「nas」上的事：现在离线',
      '看不到「far」上的事：版本不兼容，请升级',
      '「kept」上的事可能不是最新：现在离线',
    ]);
  });
  it('says that other devices are not known before the server was reached', () => {
    const at = { ...none, unlisted: true };
    expect(boardNotes({ ...at, devices: [desk] })).toEqual([
      '还没连上服务端，看不到其他设备上的事',
    ]);
    expect(boardNotes({ ...at, devices: [desk, dev('d_box', false)] })).toEqual(
      ['看不到「box」上的事：现在离线'],
    );
  });
  it('keeps the headline from saying that there is nothing', () => {
    const cols = columnsOf([]);
    expect(headline(cols, ALL, new Date()).title).toBe('还没有事');
    expect(headline(cols, ALL, new Date(), true).title).toBe(
      '看得到的设备上还没有事',
    );
  });
});

describe('tasksAway', () => {
  const devices = [desk, dev('d_box', false), dev('d_nas', false)];
  it('names those that are off and have none in the list', () => {
    expect(tasksAway(devices, [{ device: 'd_nas' }])).toEqual([
      '看不到「box」上的任务：现在离线',
    ]);
    expect(tasksAway(devices, [], 'd_nas')).toEqual([
      '看不到「nas」上的任务：现在离线',
    ]);
    expect(tasksAway([desk, dev('d_box', true)], [])).toEqual([]);
  });
});

describe('missing', () => {
  const look = (over: Partial<Look> = {}): Look => ({
    gone: {},
    heard: { '': true, d_box: true },
    order: ['', 'd_box'],
    online: () => true,
    deviceName: (d) => (d ? d.slice(2) : '本机'),
    ...over,
  });
  it('says deleted of what was told to be', () => {
    for (const key of ['t_1', 'd_box/t_1'])
      expect(
        missing(
          '这个任务',
          't_1',
          look({ gone: { [key]: true }, online: () => false }),
        ),
      ).toBe('这个任务已经删除');
  });
  it('names the devices that may have it', () => {
    expect(missing('这个任务', 't_1', look({ online: (d) => d === '' }))).toBe(
      '这里看不到这个任务，可能在「box」上：现在离线',
    );
    expect(missing('这个任务', 't_1', look({ heard: { '': true } }))).toBe(
      '这里看不到这个任务：「box」还没有回应',
    );
  });
  it('is not sure once all have answered', () => {
    expect(missing('原来的对话', 't_1', look())).toBe(
      '找不到原来的对话，可能已经删除',
    );
  });
});
