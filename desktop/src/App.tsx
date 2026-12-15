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
import { SearchDialog, type SearchScope } from './SearchDialog';
import { hiddenKey, loadHidden, setHidden } from './hidden';
import {
  type Context,
  loadEnabled,
  loadMuted,
  saveEnabled,
  setMuted,
  StatusWatcher,
} from './notify';
import type { ProjectRef } from './Projects';
import type { ServiceState } from './rift';
import { projectNamer } from '../../shared/projects';
import { sortDevices } from '../../shared/devices';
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
  const [hidden, setHiddenKeys] = useState(() =>
    loadHidden(window.localStorage),
  );
  const [muted, setMutedKeys] = useState(() => loadMuted(window.localStorage));
  const [notifyOn, setNotifyOn] = useState(() =>
    loadEnabled(window.localStorage),
  );
  // n remounts the page so a new preset or project to open takes effect even when it is already showing.
  const [draft, setDraft] = useState<{
    n: number;
    device: string;
    workdir?: string;
  }>({ n: 0, device: '' });
  const [opening, setOpening] = useState<{
    n: number;
    project: ProjectRef | null;
  }>({ n: 0, project: null });
  // n remounts the dialog so each opening starts empty with its own scope.
  const [search, setSearch] = useState<{
    n: number;
    scope: SearchScope | null;
  } | null>(null);
  const [focus, setFocus] = useState<{ seq: number; n: number }>();
  const routed = useRef(false);
  const now = useNow(30_000);
  const online = state.connection === 'up';
  const ready = service.state === 'ready';

  const viewing =
    selected && !settingsOpen && state.tasks[selected] ? selected : null;
  const notifyCtx = useRef<Omit<Context, 'focused'>>({
    enabled: notifyOn,
    muted,
    viewing,
  });
  notifyCtx.current = { enabled: notifyOn, muted, viewing };
  const [watcher] = useState(() => new StatusWatcher(Date.now()));

  useEffect(() => {
    void window.rift.service().then(setService);
  }, []);

  useEffect(() => {
    if (!ready) return;
    return window.rift.subscribe(
      (notice) => {
        dispatch({ type: 'notice', notice });
        const note = watcher.see(notice, {
          ...notifyCtx.current,
          focused: document.hasFocus(),
        });
        if (note) void window.rift.notify(note);
      },
      (connection) => dispatch({ type: 'connection', connection }),
    );
  }, [ready, watcher]);

  useEffect(
    () =>
      window.rift.onOpenTask((key) => {
        setSelected(key);
        setSettingsOpen(false);
      }),
    [],
  );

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

  const hide = (p: ProjectRef, h: boolean) =>
    setHiddenKeys((c) =>
      setHidden(window.localStorage, c, hiddenKey(p.device, p.path), h),
    );

  const mute = (device: string, path: string, m: boolean) =>
    setMutedKeys((c) =>
      setMuted(window.localStorage, c, hiddenKey(device, path), m),
    );

  const newTask = (device = '', workdir?: string) => {
    setDraft((d) => ({
      n: workdir || device ? d.n + 1 : d.n,
      device,
      workdir,
    }));
    select(null);
  };

  const openSettings = (project: ProjectRef | null = null) => {
    setOpening((o) => ({ n: project ? o.n + 1 : o.n, project }));
    setSettingsOpen(true);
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

  const openSearch = (scope: SearchScope | null = null) =>
    setSearch((s) => ({ n: (s?.n ?? 0) + 1, scope }));

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.metaKey && e.key === 'k' && !e.shiftKey && !e.altKey) {
        e.preventDefault();
        setSearch((s) => (s ? s : { n: 1, scope: null }));
      }
      if (e.metaKey && e.key === 'n') {
        e.preventDefault();
        setDraft((d) => ({ ...d, device: '', workdir: undefined }));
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

  const archive = async (t: DeviceTask, archived: boolean) => {
    const r = await window.rift.setArchived(t.device, t.id, archived);
    if (!r.ok) setNotice(`没能${archived ? '归档' : '取消归档'}：${r.error}`);
  };
  const archiveProject = async (device: string, workdir: string) => {
    const r = await window.rift.archiveProject(device, workdir);
    if (!r.ok) setNotice(`没能归档：${r.error}`);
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
        key={opening.n}
        initialProject={opening.project}
        hidden={hidden}
        onUnhide={(p) => hide(p, false)}
        notify={notifyOn}
        onNotify={(on) => setNotifyOn(saveEnabled(window.localStorage, on))}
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
        focus={focus}
      />
    );
  else
    body = (
      <NewTask
        key={draft.n}
        initial={draft}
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
        onNew={() => newTask()}
        onNewIn={newTask}
        onProjectSettings={(device, path) => openSettings({ device, path })}
        onSearch={(scope) => openSearch(scope ?? null)}
        hidden={hidden}
        onHide={(device, path) => hide({ device, path }, true)}
        onArchive={(t, archived) => void archive(t, archived)}
        onArchiveProject={(device, path) => void archiveProject(device, path)}
        muted={muted}
        onMute={mute}
        info={info}
        online={online}
        devices={devices}
        settingsOpen={settingsOpen}
        onSettings={() => openSettings()}
        now={now}
      />
      {body}
      {search && (
        <SearchDialog
          key={search.n}
          scope={search.scope}
          devices={[
            { id: '', name: '本机' },
            ...sortDevices(devices)
              .filter((d) => d.online && !d.local)
              .map((d) => ({ id: d.info.device_id, name: d.info.name })),
          ]}
          projectName={projectNamer(projects)}
          onClose={() => setSearch(null)}
          onOpen={(key, seq) => {
            setSearch(null);
            select(key);
            setFocus((f) => (seq ? { seq, n: (f?.n ?? 0) + 1 } : undefined));
          }}
        />
      )}
      {notice && (
        <div className="toast" role="alert">
          {notice}
        </div>
      )}
    </div>
  );
}
