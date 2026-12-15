import { describe, expect, it } from 'vitest';
import { choices } from './NewTask';
import type { Device } from '../../shared/types';

const dev = (id: string, name: string, o: Partial<Device> = {}): Device =>
  ({
    info: { device_id: id, name },
    online: true,
    local: false,
    ...o,
  }) as Device;

describe('choices', () => {
  const list = [
    dev('', 'mac', { local: true }),
    dev('s1', 'a-shared', { mine: false }),
    dev('m1', 'b-mine'),
    dev('off', 'c-off', { online: false }),
  ];
  it('offers this device first on the desktop', () => {
    expect(choices(null, list, true).map((c) => c.id)).toEqual([
      '',
      's1',
      'm1',
    ]);
  });
  it('offers only online devices, own ones first, on the web', () => {
    expect(choices(null, list, false).map((c) => c.id)).toEqual(['m1', 's1']);
    expect(choices(null, [], false)).toEqual([]);
  });
});
