import { DeviceDetail } from '@/components/device-detail';
import { DeviceList, shownDevices } from '@/components/device-list';
import { Page } from '@/layout/page';
import { usePanes } from '@/layout/panes';
import { useTaskStore } from '@/rift/tasks';

export default function DevicesScreen() {
  const { split } = usePanes();
  const { devices } = useTaskStore();
  if (!split) return <DeviceList />;
  const [first] = shownDevices(devices);
  // The list beside it says why there is none.
  if (!first) return <Page>{null}</Page>;
  return <DeviceDetail id={first.info.device_id} />;
}
