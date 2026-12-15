import { useEffect, useReducer, useState } from 'react';
import { DevicesView } from './DevicesView';
import { NewTask } from './NewTask';
import { Sidebar } from './Sidebar';
import { initialState, reduce, taskKey } from '../../shared/state';
import { TaskView } from './TaskView';
import type { Device, Info } from '../../shared/types';

function useNow(ms: number): Date {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const t = setInterval(() => setNow(new Date()), ms);
    return () => clearInterval(t);
  }, [ms]);
  return now;
}

function Offline() {
  return (
    <main className="main">
      <div className="head">
        <span className="title">本机</span>
      </div>
      <div className="center">
        <div className="offline" role="alert">
          <h2>连不上本机后台服务 riftd</h2>
          <p>
            Rift 需要这台电脑上运行
            riftd。在终端运行下面的命令启动它，启动后这里会自动连上。
          </p>
          <div className="code">riftd up</div>
        </div>
      </div>
    </main>
  );
}

export function App() {
  const [state, dispatch] = useReducer(reduce, initialState);
  const [selected, setSelected] = useState<string | null>(null);
  const [info, setInfo] = useState<Info | null>(null);
  const [devicesOpen, setDevicesOpen] = useState(false);
  const [devices, setDevices] = useState<Device[]>([]);
  const now = useNow(30_000);
  const online = state.connection === 'up';

  useEffect(
    () =>
      window.rift.subscribe(
        (notice) => dispatch({ type: 'notice', notice }),
        (connection) => dispatch({ type: 'connection', connection }),
      ),
    [],
  );

  useEffect(() => {
    if (!online) return;
    void window.rift.info().then((r) => r.ok && setInfo(r.data));
  }, [online]);

  useEffect(() => {
    if (!online) return;
    const load = () =>
      void window.rift.devices().then((r) => r.ok && setDevices(r.data));
    load();
    const t = setInterval(load, devicesOpen ? 5_000 : 15_000);
    return () => clearInterval(t);
  }, [online, devicesOpen]);

  const select = (id: string | null) => {
    setSelected(id);
    setDevicesOpen(false);
  };

  useEffect(() => {
    const remote = devices
      .filter((d) => d.online && !d.local)
      .map((d) => d.info.device_id);
    void window.rift.watchDevices(remote);
  }, [devices]);

  const deviceName = (device: string) =>
    device
      ? (devices.find((d) => d.info.device_id === device)?.info.name ?? device)
      : '本机';

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.metaKey && e.key === 'n') {
        e.preventDefault();
        setSelected(null);
        setDevicesOpen(false);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  const tasks = Object.values(state.tasks);
  const task = selected ? state.tasks[selected] : undefined;

  let body;
  if (!state.everConnected && state.connection === 'down') body = <Offline />;
  else if (devicesOpen) body = <DevicesView devices={devices} now={now} />;
  else if (task)
    body = (
      <TaskView
        task={task}
        deviceName={deviceName(task.device)}
        events={state.events[task.key] ?? []}
        online={online}
        everConnected={state.everConnected}
      />
    );
  else
    body = (
      <NewTask
        info={info}
        devices={devices}
        online={online}
        onCreated={(t, device) => select(taskKey(device, t.id))}
      />
    );

  return (
    <div className="win">
      <Sidebar
        tasks={tasks}
        selected={task && !devicesOpen ? task.key : null}
        deviceName={deviceName}
        onSelect={select}
        onNew={() => select(null)}
        info={info}
        online={online}
        devices={devices}
        devicesOpen={devicesOpen}
        onDevices={() => setDevicesOpen(true)}
        now={now}
      />
      {body}
    </div>
  );
}
