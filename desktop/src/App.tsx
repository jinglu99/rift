import { useCallback, useEffect, useReducer, useRef, useState } from 'react';
import { NewTask } from './NewTask';
import { SettingsView } from './SettingsView';
import { Sidebar } from './Sidebar';
import {
  type DeviceTask,
  initialState,
  reduce,
  taskKey,
} from '../../shared/state';
import { checkTitle } from './rename';
import { TaskView } from './TaskView';
import type { ServiceState } from './rift';
import { projectNamer } from '../../shared/projects';
import type { Device, Info, Project } from '../../shared/types';

function useNow(ms: number): Date {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const t = setInterval(() => setNow(new Date()), ms);
    return () => clearInterval(t);
  }, [ms]);
  return now;
}

function Starting() {
  return (
    <main className="main">
      <div className="head">
        <span className="title">本机</span>
      </div>
      <div className="center">
        <div className="offline" role="status">
          <span className="spin" />
          <p>正在启动本机后台服务…</p>
        </div>
      </div>
    </main>
  );
}

function Offline({
  message,
  onRetry,
}: {
  message: string;
  onRetry: () => void;
}) {
  const [busy, setBusy] = useState(false);
  return (
    <main className="main">
      <div className="head">
        <span className="title">本机</span>
      </div>
      <div className="center">
        <div className="offline" role="alert">
          <h2>后台服务没能启动</h2>
          <p>Rift 要靠这台电脑上的后台服务运行任务。{message}</p>
          <button
            className="btn primary"
            disabled={busy}
            onClick={() => {
              setBusy(true);
              void Promise.resolve(onRetry()).finally(() => setBusy(false));
            }}
          >
            {busy ? '正在重试…' : '重试'}
          </button>
        </div>
      </div>
    </main>
  );
}

export function App() {
  const [state, dispatch] = useReducer(reduce, initialState);
  const [selected, setSelected] = useState<string | null>(null);
  const [info, setInfo] = useState<Info | null>(null);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [devices, setDevices] = useState<Device[]>([]);
  const [service, setService] = useState<ServiceState>({ state: 'starting' });
  const [notice, setNotice] = useState('');
  const [projects, setProjects] = useState<Record<string, Project[]>>({});
  const routed = useRef(false);
  const now = useNow(30_000);
  const online = state.connection === 'up';
  const ready = service.state === 'ready';

  useEffect(() => {
    void window.rift.service().then(setService);
  }, []);

  useEffect(() => {
    if (!ready) return;
    return window.rift.subscribe(
      (notice) => dispatch({ type: 'notice', notice }),
      (connection) => dispatch({ type: 'connection', connection }),
    );
  }, [ready]);

  const loadInfo = () =>
    void window.rift.info().then((r) => r.ok && setInfo(r.data));

  useEffect(() => {
    if (online) loadInfo();
  }, [online]);

  // A device that has not joined a server yet starts in settings, where it can join.
  useEffect(() => {
    if (!info || routed.current) return;
    routed.current = true;
    if (!info.server_url) setSettingsOpen(true);
  }, [info]);

  const retry = async () => {
    setService({ state: 'starting' });
    setService(await window.rift.retryService());
  };

  useEffect(() => {
    if (!online) return;
    const load = () =>
      void window.rift.devices().then((r) => r.ok && setDevices(r.data));
    load();
    const t = setInterval(load, settingsOpen ? 5_000 : 15_000);
    return () => clearInterval(t);
  }, [online, settingsOpen]);

  const loadProjects = useCallback(async (device: string) => {
    const r = await window.rift.projects(device);
    if (!r.ok) return null;
    setProjects((p) => ({ ...p, [device]: r.data }));
    return r.data;
  }, []);

  // Projects of this device and of the other online devices, for names and icons.
  const onlineRemote = devices
    .filter((d) => d.online && !d.local)
    .map((d) => d.info.device_id)
    .join('\n');
  useEffect(() => {
    if (!online) return;
    for (const d of ['', ...(onlineRemote ? onlineRemote.split('\n') : [])])
      void loadProjects(d);
  }, [online, onlineRemote, loadProjects]);

  const select = (id: string | null) => {
    setSelected(id);
    setSettingsOpen(false);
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
        setSettingsOpen(false);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  useEffect(() => {
    if (!notice) return;
    const t = setTimeout(() => setNotice(''), 5_000);
    return () => clearTimeout(t);
  }, [notice]);

  // The title on screen only changes when riftd confirms, so a failed rename leaves the old one.
  const rename = async (t: DeviceTask, raw: string) => {
    const c = checkTitle(raw);
    if ('error' in c) {
      setNotice(`没能改名：${c.error}`);
      return;
    }
    if (c.title === t.title) return;
    const r = await window.rift.setTitle(t.device, t.id, c.title);
    if (!r.ok) setNotice(`没能改名：${r.error}`);
  };

  const tasks = Object.values(state.tasks);
  const task = selected ? state.tasks[selected] : undefined;

  let body;
  if (service.state === 'starting') body = <Starting />;
  else if (service.state === 'failed')
    body = <Offline message={service.message} onRetry={retry} />;
  else if (!state.everConnected && state.connection === 'down')
    body = (
      <Offline message="现在连不上它，Rift 会自动重连。" onRetry={retry} />
    );
  else if (settingsOpen)
    body = (
      <SettingsView
        info={info}
        online={online}
        service={service}
        devices={devices}
        now={now}
        onJoined={(i) => {
          setInfo(i);
          void window.rift.devices().then((r) => r.ok && setDevices(r.data));
        }}
        onRefresh={loadInfo}
        projects={projects}
        onProjects={loadProjects}
      />
    );
  else if (task)
    body = (
      <TaskView
        task={task}
        deviceName={deviceName(task.device)}
        events={state.events[task.key] ?? []}
        online={online}
        everConnected={state.everConnected}
        onRename={(title) => void rename(task, title)}
      />
    );
  else
    body = (
      <NewTask
        info={info}
        devices={devices}
        online={online}
        projects={projects}
        onProjects={loadProjects}
        onCreated={(t, device) => {
          void loadProjects(device);
          select(taskKey(device, t.id));
        }}
      />
    );

  return (
    <div className="win">
      <Sidebar
        tasks={tasks}
        selected={task && !settingsOpen ? task.key : null}
        deviceName={deviceName}
        projectName={projectNamer(projects)}
        onSelect={select}
        onRename={(t, title) => void rename(t, title)}
        onNew={() => select(null)}
        info={info}
        online={online}
        devices={devices}
        settingsOpen={settingsOpen}
        onSettings={() => setSettingsOpen(true)}
        now={now}
      />
      {body}
      {notice && (
        <div className="toast" role="alert">
          {notice}
        </div>
      )}
    </div>
  );
}
