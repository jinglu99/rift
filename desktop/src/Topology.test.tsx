import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { Topology } from './Topology';
import type { Device, DeviceAddress } from '../../shared/types';

const dev = (
  name: string,
  over: Partial<Device>,
  addresses?: DeviceAddress[],
): Device => ({
  online: true,
  local: false,
  mine: true,
  info: {
    device_id: name,
    name,
    owner: 'jinglu',
    platform: 'linux/amd64',
    riftd_version: 'dev',
    protocol: 3,
    agents: null,
    workdirs: null,
    load: { cpu: 12, mem_used: 1, mem_total: 3, disk: 21, running_tasks: 0 },
    service: { installed: true, managed_by: 'script' },
    addresses,
  },
  ...over,
});
const tailnet = (ip: string): DeviceAddress => ({ kind: 'tailnet', ip });
const devices = [
  dev('mbp', { local: true }, [tailnet('100.101.102.103')]),
  dev(
    'astra',
    { path: 'direct', rtt_ms: 13, direct_addr: '192.168.0.6:34599' },
    [tailnet('100.84.231.14')],
  ),
  dev('nas', { online: false, last_seen: '2026-12-18T10:00:00Z' }, [
    tailnet('100.64.0.9'),
  ]),
];

describe('Topology addresses', () => {
  it('offers each shown address as a control of its own, apart from the one that opens the device', () => {
    const html = renderToStaticMarkup(
      <Topology
        devices={devices}
        now={new Date('2026-12-18T12:00:00Z')}
        onOpen={() => {}}
      />,
    );
    // Someone who cannot use a mouse reaches it by keyboard and hears what it does; it is not part of the node's
    // own button, whose name says it opens the device. The name says whose address it is: two devices on one machine
    // report the same address, and a screen reader reading "复制 10.1.0.152" alone would not tell them apart.
    expect(html).toMatch(
      /Linux<\/text><\/g><text class="tn-ip" role="button" tabindex="0" aria-label="复制 astra 的地址 100\.84\.231\.14"/,
    );
    expect(html).toMatch(/aria-label="复制 mbp 的地址 100\.101\.102\.103"/);
    // An offline device's address is not shown, so there is nothing to copy.
    expect(html).not.toContain('100.64.0.9');
    expect(html.match(/aria-label="复制 /g)).toHaveLength(2);
  });

  it('calls this device 本机 in its own address when it has no name yet', () => {
    const unnamed = { ...devices[0], info: { ...devices[0].info, name: '' } };
    const html = renderToStaticMarkup(
      <Topology
        devices={[unnamed, devices[1]]}
        now={new Date('2026-12-18T12:00:00Z')}
        onOpen={() => {}}
      />,
    );
    expect(html).toContain('aria-label="复制 本机 的地址 100.101.102.103"');
  });
});
