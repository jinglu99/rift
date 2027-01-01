import {
  app,
  BrowserWindow,
  type BrowserWindowConstructorOptions,
  clipboard,
  dialog,
  ipcMain,
  Notification,
  powerMonitor,
  session,
  shell,
  type WebContents,
} from 'electron';
import { execFile } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import originalFs from 'original-fs';
import started from 'electron-squirrel-startup';
import WebSocket from 'ws';
import {
  decodeAttachmentPreview,
  validateFileInput,
} from '../../shared/attachments';
import {
  attachmentLimit,
  HeldFiles,
  NOT_HELD,
  type PickedFilesIO,
  uploadPicked,
} from './attachments';
import {
  defaultSocketPath,
  type Reply,
  riftdDownload,
  riftdRequest,
  riftdUpload,
} from './riftd';
import { type Socket, TerminalClient } from '../../shared/terminal';
import { externalUrl } from './links';
import { folderTarget } from './openfolder';
import { guardGuest, hardenWebview } from './webview';
import { StreamHub } from './hub';
import { panelHash } from './panels/command';
import { PanelWindows } from './panelwindows';
import {
  type DeleteOptions,
  type PortPage,
  type Route,
  routes,
} from '../../shared/routes';
import { hideOnClose } from './closing';
import { checkNote, electronNotifier, type Notifier } from './notifier';
import { fileNotifier } from './filenotifier';
import { variant } from './variant';
import { ensureService, type ServiceState, systemDeps } from './service';
import { Updater } from './updater';
import type {
  AddReposRequest,
  AttachmentRef,
  CreateTaskRequest,
  DeviceAgentEnv,
  DeviceSettings,
  ForkTaskRequest,
  ImportMemoriesRequest,
  Info,
  LocalLoginRequest,
  PermissionDecisionRequest,
  PermissionMode,
  ProbeProviderRequest,
  SetTaskAgentRequest,
  Project,
  ProviderDeviceRoute,
  ProxyTestRequest,
  PutPortGrantRequest,
  RemoveRepoRequest,
  RewindRequest,
  SaveEnvVarRequest,
  SaveMemoryRequest,
  SaveProviderRequest,
  SaveRulesRequest,
  SendMessageRequest,
  SetMemoryDevicesRequest,
  SetSeenRequest,
  Task,
  TestAgentEnvRequest,
  UpdateProjectRequest,
  UpdateStatus,
  CategoryChange,
  ChangeWorkRequest,
  MuteProjectsRequest,
  CleanPick,
  StartBossRequest,
  TodoChange,
  TodoHand,
  MoveTodoRequest,
  WorkList,
} from '../../shared/types';

if (started) {
  app.quit();
}

// appWindow opens the app's page in a window; hash tells the page what it is for.
const appWindow = (
  size: Pick<
    BrowserWindowConstructorOptions,
    'width' | 'height' | 'minWidth' | 'minHeight'
  >,
  hash = '',
) => {
  const win = new BrowserWindow({
    ...size,
    titleBarStyle: 'hiddenInset',
    webPreferences: {
      preload: path.join(__dirname, 'preload.cjs'),
      // Only for the browser panel; every guest is locked down in will-attach-webview (decision 0057).
      webviewTag: true,
    },
  });
  win.webContents.on('will-attach-webview', (e, prefs, params) => {
    if (!hardenWebview(prefs, params) || !prefs.partition)
      return e.preventDefault();
    const pages = session.fromPartition(prefs.partition);
    pages.setPermissionRequestHandler((_wc, _p, done) => done(false));
    pages.setPermissionCheckHandler(() => false);
  });

  if (MAIN_WINDOW_VITE_DEV_SERVER_URL) {
    void win.loadURL(MAIN_WINDOW_VITE_DEV_SERVER_URL + hash);
  } else {
    void win.loadFile(
      path.join(__dirname, `../renderer/${MAIN_WINDOW_VITE_NAME}/index.html`),
      { hash },
    );
  }
  return win;
};

let mainWindow: BrowserWindow | null = null;
// Set by all that ends the app: the menu, a shutdown and an update.
let quitting = false;
app.on('before-quit', () => {
  quitting = true;
});
const createWindow = () => {
  const win = appWindow({
    width: 1280,
    height: 800,
    minWidth: 720,
    minHeight: 500,
  });
  mainWindow = win;
  if (process.platform === 'darwin') hideOnClose(win, () => quitting);
  win.on('closed', () => {
    if (mainWindow === win) mainWindow = null;
    panelWindows.closeAll();
  });
};

const panelWindows = new PanelWindows(
  (key) => {
    const win = appWindow(
      { width: 900, height: 700, minWidth: 420, minHeight: 320 },
      panelHash(key),
    );
    return {
      show: () => {
        if (win.isMinimized()) win.restore();
        win.show();
      },
      close: () => win.close(),
      send: (cmd) => win.webContents.send('rift:panels-command', cmd),
      onClosed: (f) => void win.on('closed', f),
    };
  },
  (keys) => mainWindow?.webContents.send('rift:panels-open', keys),
);

const call = (r: Route) => riftdRequest(r.method, r.path, r.body);

// Open terminal panels by renderer-chosen handle; closing a window only detaches them (decision 0058).
const terminals = new Map<
  string,
  { client: TerminalClient; sender: WebContents }
>();
const watchedSenders = new WeakSet<WebContents>();
const detachTerminal = (handle: string) => {
  terminals.get(handle)?.client.detach();
  terminals.delete(handle);
};
const size = (v: unknown, fallback: number) => {
  const n = Math.floor(Number(v));
  return n >= 1 && n <= 1000 ? n : fallback;
};

// Each window follows the events by itself, from its own start.
const hubs = new Map<WebContents, StreamHub>();
const hubOf = (sender: WebContents) => {
  const had = hubs.get(sender);
  if (had) return had;
  const send = (channel: string, v: unknown) => {
    if (!sender.isDestroyed()) sender.send(channel, v);
  };
  const hub = new StreamHub({
    onNotice: (n) => send('rift:notice', n),
    onConnection: (c) => send('rift:connection', c),
  });
  hubs.set(sender, hub);
  sender.once('destroyed', () => {
    hubs.delete(sender);
    hub.stop();
  });
  return hub;
};

// RIFT_NOTIFY_LOG swaps real notifications for a log e2e can read.
const notifier: Notifier = process.env.RIFT_NOTIFY_LOG
  ? fileNotifier(process.env.RIFT_NOTIFY_LOG)
  : electronNotifier((o) => new Notification(o));

// Started once per launch and on retry; closing windows or quitting never stops riftd (decision 0029).
let service: ServiceState = { state: 'starting' };
let ensuring: Promise<void> | null = null;
const setService = (s: ServiceState) => {
  service = s;
  for (const w of BrowserWindow.getAllWindows())
    w.webContents.send('rift:service-state', s);
};
const serviceDeps = systemDeps({
  bundled: app.isPackaged ? path.join(process.resourcesPath, 'riftd') : null,
  appVersion: app.getVersion(),
  info: () => riftdRequest<Info>('GET', routes.info().path),
});
const startService = () => {
  if (ensuring) return ensuring;
  setService({ state: 'starting' });
  ensuring = ensureService({ ...serviceDeps, onProgress: setService })
    .then((s) => {
      setService(s);
      // This version is up, with its own riftd: the one before is not needed any more.
      if (s.state === 'ready' && s.managed) void updater.cleanup().then(follow);
    })
    .finally(() => {
      ensuring = null;
    });
  return ensuring;
};

// Only a packaged Mac app is replaced, and never one that was told to use another riftd (development, e2e).
const updater = new Updater({
  fs: originalFs,
  bundle:
    app.isPackaged && process.platform === 'darwin' && !process.env.RIFTD_SOCKET
      ? path.resolve(process.execPath, '../../..')
      : null,
  appId: variant.appId,
  appVersion: app.getVersion(),
  dir: path.join(app.getPath('home'), variant.dataDir, 'update'),
  riftd: {
    status: () => call(routes.update('')) as Promise<Reply<UpdateStatus>>,
    check: () => call(routes.checkUpdate('')) as Promise<Reply<UpdateStatus>>,
  },
  run: (cmd, args) =>
    new Promise((resolve, reject) =>
      execFile(cmd, args, { timeout: 120_000 }, (err, stdout, stderr) =>
        err
          ? reject(new Error(`${err.message}\n${stderr}`))
          : resolve(String(stdout)),
      ),
    ),
  installService: async () =>
    serviceDeps.runRiftd(['service', 'install'], await serviceDeps.loginPath()),
  relaunch: () => {
    app.relaunch();
    app.exit(0);
  },
  onChange: (s) => {
    for (const w of BrowserWindow.getAllWindows())
      w.webContents.send('rift:app-update-state', s);
  },
});

// follow keeps up with riftd, closely while something is on its way.
let following: ReturnType<typeof setTimeout> | undefined;
const follow = async () => {
  clearTimeout(following);
  await updater.poll();
  const { state } = updater.status();
  if (state === 'off') return;
  const soon = state === 'checking' || state === 'downloading';
  clearTimeout(following);
  following = setTimeout(() => void follow(), soon ? 2_000 : 60_000);
};

// A new version goes in when the user quits. Holding up a shutdown for it would call the shutdown off.
let leaving = false;
let shuttingDown = false;
app.on('before-quit', (e) => {
  if (leaving || shuttingDown || !updater.readyToQuit()) return;
  e.preventDefault();
  leaving = true;
  for (const w of BrowserWindow.getAllWindows()) w.hide();
  // Two tries at the service, each as long as launchd may take to end the old one, are the most it can come to.
  setTimeout(() => app.exit(0), 90_000);
  void updater.installOnQuit().finally(() => app.exit(0));
});

app.on('web-contents-created', (_e, wc) => {
  if (wc.getType() === 'webview') guardGuest(wc);
});

app.whenReady().then(() => {
  powerMonitor.on('shutdown', () => {
    shuttingDown = true;
    // Another app may have called it off, which nobody is told.
    setTimeout(() => (shuttingDown = false), 120_000);
  });
  void startService();
  ipcMain.handle('rift:service', async () => {
    await ensuring;
    return service;
  });
  ipcMain.handle('rift:service-now', () => service);
  ipcMain.handle('rift:open-log', async () => {
    const log = path.join(app.getPath('home'), variant.dataDir, 'riftd.log');
    if (fs.existsSync(log)) await shell.openPath(log);
    else shell.showItemInFolder(path.dirname(log));
  });
  ipcMain.handle('rift:service-retry', async () => {
    await startService();
    return service;
  });
  ipcMain.handle('riftd:info', () => call(routes.info()));
  ipcMain.handle('riftd:account', () => call(routes.account()));
  ipcMain.handle('riftd:login', (_e, req: LocalLoginRequest) =>
    call(routes.login(req)),
  );
  ipcMain.handle('riftd:logout', () => call(routes.logout()));
  ipcMain.handle('riftd:local-settings', () => call(routes.localSettings()));
  ipcMain.handle('riftd:import-local-settings', () =>
    call(routes.importLocalSettings()),
  );
  ipcMain.handle('riftd:set-direct', (_e, tryDirect: unknown) =>
    call(routes.setTryDirect(tryDirect)),
  );
  ipcMain.handle(
    'riftd:server',
    (_e, method: unknown, rest: unknown, body?: unknown) => {
      const r = routes.server(method, rest, body);
      if (!r) return { ok: false, status: 400, error: '不支持的操作' } as const;
      return call(r);
    },
  );
  ipcMain.handle('riftd:devices', () => call(routes.devices()));
  ipcMain.handle(
    'riftd:open-port',
    (_e, device: unknown, port: unknown, page?: PortPage) =>
      call(routes.openPort(device, port, page)),
  );
  ipcMain.handle('riftd:port-maps', () => call(routes.portMaps()));
  ipcMain.handle('riftd:close-port', (_e, id: unknown) =>
    call(routes.closePort(id)),
  );
  ipcMain.handle('riftd:port-grants', (_e, device: unknown) =>
    call(routes.portGrants(device)),
  );
  ipcMain.handle(
    'riftd:put-port-grant',
    (_e, device: unknown, req: PutPortGrantRequest) =>
      call(routes.putPortGrant(device, req)),
  );
  ipcMain.handle(
    'riftd:remove-port-grant',
    (_e, device: unknown, port: unknown, user: unknown) =>
      call(routes.removePortGrant(device, port, user)),
  );
  ipcMain.handle('rift:app-version', () => app.getVersion());
  ipcMain.handle('rift:app-update', () => updater.status());
  ipcMain.handle('rift:app-update-check', async () => {
    const s = await updater.check();
    void follow();
    return s;
  });
  ipcMain.handle('rift:app-update-install', (_e, force: unknown) =>
    updater.install(force === true),
  );
  ipcMain.handle('rift:copy', (_e, text: string) => {
    clipboard.writeText(String(text));
  });
  // Checked again here: the renderer shows agent output, which must not open files or run schemes.
  ipcMain.handle('rift:open-external', async (_e, url: unknown) => {
    const u = externalUrl(url);
    if (u) await shell.openExternal(u);
  });
  ipcMain.handle('riftd:add-workdir', async (e) => {
    const win = BrowserWindow.fromWebContents(e.sender);
    const opts = {
      properties: ['openDirectory' as const, 'createDirectory' as const],
    };
    const r = win
      ? await dialog.showOpenDialog(win, opts)
      : await dialog.showOpenDialog(opts);
    if (r.canceled || r.filePaths.length === 0) return null;
    return call(routes.addWorkdir(r.filePaths[0]));
  });
  ipcMain.handle('riftd:add-workdir-at', (_e, device: string, path: string) =>
    call(routes.addWorkdirAt(device, path)),
  );
  ipcMain.handle('riftd:folders', (_e, device: string, path: string) =>
    call(routes.folders(device, path)),
  );
  ipcMain.handle('riftd:chat-root', (_e, device: string) =>
    call(routes.chatRoot(device)),
  );
  ipcMain.handle('riftd:pick-chat-root', async (e) => {
    const win = BrowserWindow.fromWebContents(e.sender);
    const opts = {
      properties: ['openDirectory' as const, 'createDirectory' as const],
    };
    const r = win
      ? await dialog.showOpenDialog(win, opts)
      : await dialog.showOpenDialog(opts);
    if (r.canceled || r.filePaths.length === 0) return null;
    return call(routes.setChatRoot('', r.filePaths[0]));
  });
  ipcMain.handle('riftd:set-chat-root', (_e, device: string, path: string) =>
    call(routes.setChatRoot(device, path)),
  );
  ipcMain.handle('riftd:worktree-root', (_e, device: string) =>
    call(routes.worktreeRoot(device)),
  );
  ipcMain.handle('riftd:pick-worktree-root', async (e) => {
    const win = BrowserWindow.fromWebContents(e.sender);
    const opts = {
      properties: ['openDirectory' as const, 'createDirectory' as const],
    };
    const r = win
      ? await dialog.showOpenDialog(win, opts)
      : await dialog.showOpenDialog(opts);
    if (r.canceled || r.filePaths.length === 0) return null;
    return call(routes.setWorktreeRoot('', r.filePaths[0]));
  });
  ipcMain.handle(
    'riftd:set-worktree-root',
    (_e, device: string, path: string) =>
      call(routes.setWorktreeRoot(device, path)),
  );
  ipcMain.handle(
    'riftd:worktree-options',
    (_e, device: string, workdir: string) =>
      call(routes.worktreeOptions(device, workdir)),
  );
  ipcMain.handle(
    'riftd:worktree-branches',
    (_e, device: string, workdir: string, q: string, sort: string) =>
      call(routes.worktreeBranches(device, workdir, q, sort)),
  );
  ipcMain.handle('riftd:remove-workdir', (_e, device: string, dir: string) =>
    call(routes.removeWorkdir(device, dir)),
  );
  ipcMain.handle('riftd:device-settings', (_e, device: string) =>
    call(routes.deviceSettings(device)),
  );
  ipcMain.handle(
    'riftd:set-device-settings',
    (_e, device: string, settings: DeviceSettings) =>
      call(routes.setDeviceSettings(device, settings)),
  );
  ipcMain.handle(
    'riftd:test-proxy',
    (_e, device: string, req: ProxyTestRequest) =>
      call(routes.testProxy(device, req)),
  );
  ipcMain.handle('riftd:update', (_e, device: string) =>
    call(routes.update(device)),
  );
  ipcMain.handle('riftd:check-update', (_e, device: string) =>
    call(routes.checkUpdate(device)),
  );
  ipcMain.handle('riftd:install-update', (_e, device: string) =>
    call(routes.installUpdate(device)),
  );
  ipcMain.handle('riftd:projects', (_e, device: string) =>
    call(routes.projects(device)),
  );
  ipcMain.handle(
    'riftd:update-project',
    (_e, device: string, req: UpdateProjectRequest) =>
      call(routes.updateProject(device, req)),
  );
  ipcMain.handle(
    'riftd:add-repos',
    (_e, device: string, req: AddReposRequest) =>
      call(routes.addRepos(device, req)),
  );
  ipcMain.handle(
    'riftd:remove-repo',
    (_e, device: string, req: RemoveRepoRequest) =>
      call(routes.removeRepo(device, req)),
  );
  ipcMain.handle('riftd:project-rules', (_e, device: string, path: string) =>
    call(routes.projectRules(device, path)),
  );
  ipcMain.handle(
    'riftd:save-project-rules',
    (_e, device: string, req: SaveRulesRequest) =>
      call(routes.saveProjectRules(device, req)),
  );
  ipcMain.handle('riftd:device-agent-env', (_e, device: string) =>
    call(routes.deviceAgentEnv(device)),
  );
  ipcMain.handle(
    'riftd:set-device-agent-env',
    (_e, device: string, req: DeviceAgentEnv) =>
      call(routes.setDeviceAgentEnv(device, req)),
  );
  ipcMain.handle(
    'riftd:test-agent-env',
    (_e, device: string, req: TestAgentEnvRequest) =>
      call(routes.testAgentEnv(device, req)),
  );
  // Only paths riftd lists as this device's projects, so the renderer cannot point Finder anywhere.
  ipcMain.handle('rift:show-in-folder', async (_e, dir: unknown) => {
    const r = await riftdRequest<Project[]>('GET', routes.projects('').path);
    if (r.ok && r.data.some((p) => p.path === dir))
      shell.showItemInFolder(String(dir));
  });
  ipcMain.handle('riftd:providers', (_e, device: string) =>
    call(routes.providers(device)),
  );
  ipcMain.handle('riftd:env-vars', (_e, device: string) =>
    call(routes.envVars(device)),
  );
  ipcMain.handle('riftd:create-env-var', (_e, req: SaveEnvVarRequest) =>
    call(routes.createEnvVar(req)),
  );
  ipcMain.handle(
    'riftd:update-env-var',
    (_e, id: unknown, req: SaveEnvVarRequest) =>
      call(routes.updateEnvVar(id, req)),
  );
  ipcMain.handle(
    'riftd:replace-env-var',
    (_e, id: unknown, req: SaveEnvVarRequest) =>
      call(routes.replaceEnvVar(id, req)),
  );
  ipcMain.handle('riftd:delete-env-var', (_e, id: unknown, revision: unknown) =>
    call(routes.deleteEnvVar(id, revision)),
  );
  ipcMain.handle('riftd:env-vars-sole', () => call(routes.envVarsSole()));
  ipcMain.handle('riftd:join-memory-scope', (_e, scope: string) =>
    call(routes.joinMemoryScope(scope)),
  );
  ipcMain.handle('riftd:memory-plan', (_e, device: string) =>
    call(routes.memoryPlan(device)),
  );
  ipcMain.handle('riftd:share-memories', () => call(routes.shareMemories()));
  ipcMain.handle('riftd:memory-scopes', (_e, device: string) =>
    call(routes.memoryScopes(device)),
  );
  ipcMain.handle(
    'riftd:set-memory-devices',
    (_e, req: SetMemoryDevicesRequest) => call(routes.setMemoryDevices(req)),
  );
  ipcMain.handle(
    'riftd:memories',
    (_e, device: string, scope: string, deleted: boolean) =>
      call(routes.memories(device, scope, deleted)),
  );
  ipcMain.handle(
    'riftd:save-memory',
    (_e, device: string, req: SaveMemoryRequest) =>
      call(routes.saveMemory(device, req)),
  );
  ipcMain.handle('riftd:delete-memory', (_e, device: string, id: string) =>
    call(routes.deleteMemory(device, id)),
  );
  ipcMain.handle('riftd:memory-versions', (_e, device: string, id: string) =>
    call(routes.memoryVersions(device, id)),
  );
  ipcMain.handle(
    'riftd:restore-memory',
    (_e, device: string, id: string, version: string) =>
      call(routes.restoreMemory(device, id, version)),
  );
  ipcMain.handle('riftd:keep-memory', (_e, device: string, id: string) =>
    call(routes.keepMemory(device, id)),
  );
  ipcMain.handle(
    'riftd:undo-memory',
    (_e, device: string, id: string, version: string, task: string) =>
      call(routes.undoMemory(device, id, version, task)),
  );
  ipcMain.handle('riftd:legacy-memories', (_e, device: string) =>
    call(routes.legacyMemories(device)),
  );
  ipcMain.handle(
    'riftd:import-memories',
    (_e, device: string, req: ImportMemoriesRequest) =>
      call(routes.importMemories(device, req)),
  );
  ipcMain.handle('riftd:extensions', (_e, device: string) =>
    call(routes.extensions(device)),
  );
  ipcMain.handle('riftd:scan-extensions', (_e, device: string) =>
    call(routes.scanExtensions(device)),
  );
  ipcMain.handle(
    'riftd:import-extensions',
    (_e, device: string, ids: unknown) =>
      call(routes.importExtensions(device, ids)),
  );
  ipcMain.handle(
    'riftd:import-extensions-from',
    (_e, device: string, from: unknown, ids: unknown) =>
      call(routes.importExtensionsFromDevice(device, from, ids)),
  );
  ipcMain.handle(
    'riftd:set-extension',
    (_e, device: string, id: unknown, agents: unknown) =>
      call(routes.setExtensionEnabled(device, id, agents)),
  );
  ipcMain.handle('riftd:remove-extension', (_e, device: string, id: unknown) =>
    call(routes.removeExtension(device, id)),
  );
  ipcMain.handle('riftd:read-dirs', (_e, device: string) =>
    call(routes.readDirs(device)),
  );
  ipcMain.handle('riftd:remove-read-dir', (_e, device: string, dir: unknown) =>
    call(routes.removeReadDir(device, dir)),
  );
  ipcMain.handle(
    'riftd:create-provider',
    (_e, device: string, req: SaveProviderRequest) =>
      call(routes.createProvider(device, req)),
  );
  ipcMain.handle(
    'riftd:update-provider',
    (_e, device: string, id: string, req: SaveProviderRequest) =>
      call(routes.updateProvider(device, id, req)),
  );
  ipcMain.handle(
    'riftd:delete-provider',
    (_e, device: string, id: string, revision: number) =>
      call(routes.deleteProvider(device, id, revision)),
  );
  ipcMain.handle(
    'riftd:provider-route',
    (_e, device: string, id: string, route: ProviderDeviceRoute) =>
      call(routes.setProviderRoute(device, id, route)),
  );
  ipcMain.handle(
    'riftd:provider-models',
    (_e, device: string, req: ProbeProviderRequest) =>
      call(routes.listProviderModels(device, req)),
  );
  ipcMain.handle(
    'riftd:provider-test',
    (_e, device: string, req: ProbeProviderRequest) =>
      call(routes.testProvider(device, req)),
  );
  ipcMain.handle(
    'riftd:create-task',
    (_e, device: string, req: CreateTaskRequest) =>
      call(routes.createTask(device, req)),
  );
  ipcMain.handle(
    'riftd:send',
    (_e, device: string, id: string, req: SendMessageRequest) =>
      call(routes.send(device, id, req)),
  );
  const heldFiles = new HeldFiles<{ path: string; name: string }>();
  const pickedIO = (device: string, id: string): PickedFilesIO => ({
    stat: async (p) => {
      try {
        const st = await fs.promises.stat(p);
        return { size: st.size, isFile: st.isFile() };
      } catch {
        return null;
      }
    },
    read: async (p) => {
      try {
        return await fs.promises.readFile(p);
      } catch {
        return null;
      }
    },
    upload: async (name, data) => {
      const r = await riftdUpload<AttachmentRef>(
        routes.attachmentUpload(device, id),
        { name, data: Buffer.from(data) },
      );
      return r.ok
        ? { ok: true, ref: r.data }
        : { ok: false, status: r.status, error: r.error };
    },
    hold: (file) => heldFiles.hold(file),
  });
  ipcMain.handle(
    'riftd:pick-attachments',
    async (e, device: string, id: string, maxCount: number) => {
      const win = BrowserWindow.fromWebContents(e.sender);
      const opts = {
        properties: ['openFile' as const, 'multiSelections' as const],
      };
      const picked = win
        ? await dialog.showOpenDialog(win, opts)
        : await dialog.showOpenDialog(opts);
      if (picked.canceled || picked.filePaths.length === 0) return null;
      return uploadPicked(
        picked.filePaths.map((p) => ({ path: p, name: path.basename(p) })),
        attachmentLimit(maxCount),
        pickedIO(device, id),
      );
    },
  );
  ipcMain.handle(
    'riftd:upload-again',
    async (_e, device: string, id: string, held: string) => {
      const file = heldFiles.get(String(held));
      if (!file) return { ok: false, status: 400, error: NOT_HELD } as const;
      const { uploaded, errors } = await uploadPicked([file], 1, {
        ...pickedIO(device, id),
        hold: () => held,
      });
      return uploaded[0]
        ? ({ ok: true, status: 200, data: uploaded[0].ref } as const)
        : ({ ok: false, status: 400, error: errors[0] ?? NOT_HELD } as const);
    },
  );
  ipcMain.handle(
    'riftd:upload-attachment',
    async (
      _e,
      device: string,
      id: string,
      file: { name: string; mime: string; data: Uint8Array },
    ) => {
      const name = String(file?.name ?? 'attachment');
      const mime = String(file?.mime ?? '');
      const buf = Buffer.from(file?.data ?? new Uint8Array());
      const bad = validateFileInput(name, buf.byteLength, mime);
      if (bad) return { ok: false, status: 400, error: bad } as const;
      const r = await riftdUpload<AttachmentRef>(
        routes.attachmentUpload(device, id),
        { name, mime: mime || undefined, data: buf },
      );
      if (!r.ok && r.status === 404) {
        return {
          ...r,
          error: '目标设备的 riftd 版本过旧，不支持附件',
        };
      }
      return r;
    },
  );
  ipcMain.handle(
    'riftd:read-attachment',
    async (_e, device: string, id: string, aid: string, name: string) => {
      const r = await riftdDownload(
        routes.readAttachment(device, id, aid).path,
      );
      if (!r.ok) return r;
      return {
        ok: true as const,
        status: r.status,
        data: decodeAttachmentPreview(
          String(name ?? ''),
          r.data.mime,
          r.data.data,
        ),
      };
    },
  );
  ipcMain.handle(
    'riftd:respond',
    (
      _e,
      device: string,
      id: string,
      rid: string,
      req: PermissionDecisionRequest,
    ) => call(routes.respond(device, id, rid, req)),
  );
  ipcMain.handle('riftd:interrupt', (_e, device: string, id: string) =>
    call(routes.interrupt(device, id)),
  );
  ipcMain.handle(
    'riftd:queue-edit',
    (_e, device: string, id: string, qid: string, text: string) =>
      call(routes.editQueued(device, id, qid, text)),
  );
  ipcMain.handle(
    'riftd:queue-withdraw',
    (_e, device: string, id: string, qid: string) =>
      call(routes.withdrawQueued(device, id, qid)),
  );
  ipcMain.handle(
    'riftd:queue-steer',
    (_e, device: string, id: string, qid: string) =>
      call(routes.steerQueued(device, id, qid)),
  );
  ipcMain.handle('riftd:queue-resume', (_e, device: string, id: string) =>
    call(routes.resumeQueue(device, id)),
  );
  ipcMain.handle(
    'riftd:step',
    (_e, device: string, id: string, toolUseId: string, action: string) =>
      call(routes.stepAction(device, id, toolUseId, action)),
  );
  ipcMain.handle(
    'riftd:continue',
    (_e, device: string, id: string, cut: string) =>
      call(routes.continueTask(device, id, cut)),
  );
  ipcMain.handle(
    'riftd:continue-later',
    (_e, device: string, id: string, cut: string) =>
      call(routes.continueLater(device, id, cut)),
  );
  ipcMain.handle('riftd:retry-init-script', (_e, device: string, id: string) =>
    call(routes.retryInitScript(device, id)),
  );
  ipcMain.handle(
    'riftd:step-output',
    (_e, device: string, id: string, toolUseId: string) =>
      call(routes.stepOutput(device, id, toolUseId)),
  );
  ipcMain.handle('riftd:files', (_e, device: string, id: string, rel: string) =>
    call(routes.listFiles(device, id, rel)),
  );
  ipcMain.handle('riftd:file', (_e, device: string, id: string, rel: string) =>
    call(routes.readFile(device, id, rel)),
  );
  ipcMain.handle('riftd:context', (_e, device: string, id: string) =>
    call(routes.contextUsage(device, id)),
  );
  ipcMain.handle('riftd:fork-options', (_e, device: string, id: string) =>
    call(routes.forkOptions(device, id)),
  );
  ipcMain.handle(
    'riftd:fork',
    (_e, device: string, id: string, req: ForkTaskRequest) =>
      call(routes.fork(device, id, req)),
  );
  ipcMain.handle(
    'riftd:rewind-options',
    (_e, device: string, id: string, seq: number) =>
      call(routes.rewindOptions(device, id, seq)),
  );
  ipcMain.handle(
    'riftd:rewind',
    (_e, device: string, id: string, req: RewindRequest) =>
      call(routes.rewind(device, id, req)),
  );
  ipcMain.handle('riftd:side-questions', (_e, device: string, id: string) =>
    call(routes.sideQuestions(device, id)),
  );
  ipcMain.handle(
    'riftd:side-ask',
    (_e, device: string, id: string, question: string) =>
      call(routes.askSide(device, id, question)),
  );
  ipcMain.handle(
    'riftd:permission-mode',
    (_e, device: string, id: string, mode: PermissionMode) =>
      call(routes.setPermissionMode(device, id, mode)),
  );
  ipcMain.handle(
    'riftd:plan',
    (_e, device: string, id: string, plan: boolean) =>
      call(routes.setPlanMode(device, id, plan)),
  );
  ipcMain.handle(
    'riftd:title',
    (_e, device: string, id: string, title: string) =>
      call(routes.setTitle(device, id, title)),
  );
  ipcMain.handle(
    'riftd:todos',
    (_e, device: string, words: string | undefined, done: number | undefined) =>
      call(routes.todos(device, words, done)),
  );
  ipcMain.handle('riftd:dropped-todos', (_e, device: string) =>
    call(routes.droppedTodos(device)),
  );
  ipcMain.handle('riftd:add-todo', (_e, device: string, req: TodoChange) =>
    call(routes.addTodo(device, req)),
  );
  ipcMain.handle(
    'riftd:change-todo',
    (_e, device: string, id: string, req: TodoChange) =>
      call(routes.changeTodo(device, id, req)),
  );
  ipcMain.handle('riftd:delete-todo', (_e, device: string, id: string) =>
    call(routes.deleteTodo(device, id)),
  );
  ipcMain.handle(
    'riftd:start-todo',
    (_e, device: string, id: string, version: number) =>
      call(routes.startTodo(device, id, version)),
  );
  ipcMain.handle(
    'riftd:hand-todo',
    (_e, device: string, id: string, req: TodoHand) =>
      call(routes.handTodo(device, id, req)),
  );
  ipcMain.handle(
    'riftd:move-todo',
    (_e, device: string, id: string, req: MoveTodoRequest) =>
      call(routes.moveTodo(device, id, req)),
  );
  ipcMain.handle(
    'riftd:set-queue',
    (_e, device: string, category: string, on: boolean) =>
      call(routes.setQueue(device, category, on)),
  );
  ipcMain.handle(
    'riftd:todo-back',
    (_e, device: string, id: string, text: string) =>
      call(routes.todoBack(device, id, text)),
  );
  ipcMain.handle('riftd:todo-talk', (_e, device: string, id: string) =>
    call(routes.todoTalk(device, id)),
  );
  ipcMain.handle(
    'riftd:ask-todo',
    (_e, device: string, id: string, text: string) =>
      call(routes.askTodo(device, id, text)),
  );
  ipcMain.handle('riftd:project-marks', () => call(routes.projectMarks('')));
  ipcMain.handle('riftd:mute-projects', (_e, req: MuteProjectsRequest) =>
    call(routes.muteProjects('', req)),
  );
  ipcMain.handle(
    'riftd:works',
    (_e, device: string, archived: boolean | undefined) =>
      call(routes.works(device, archived)),
  );
  ipcMain.handle(
    'riftd:change-work',
    (_e, device: string, id: string, req: ChangeWorkRequest) =>
      call(routes.changeWork(device, id, req)),
  );
  ipcMain.handle(
    'riftd:end-work',
    (_e, device: string, id: string, version: number) =>
      call(routes.endWork(device, id, version)),
  );
  ipcMain.handle(
    'riftd:archive-work',
    (
      _e,
      device: string,
      id: string,
      version: number,
      confirm: boolean | undefined,
    ) => call(routes.archiveWork(device, id, version, confirm)),
  );
  ipcMain.handle('riftd:let-others', (_e, device: string, id: string) =>
    call(routes.letOthers(device, id)),
  );
  ipcMain.handle('riftd:categories', (_e, device: string) =>
    call(routes.categories(device)),
  );
  ipcMain.handle(
    'riftd:make-category',
    (_e, device: string, req: CategoryChange) =>
      call(routes.makeCategory(device, req)),
  );
  ipcMain.handle(
    'riftd:update-category',
    (_e, device: string, id: string, req: CategoryChange) =>
      call(routes.updateCategory(device, id, req)),
  );
  ipcMain.handle('riftd:capabilities', (_e, device: string) =>
    call(routes.capabilities(device)),
  );
  ipcMain.handle('riftd:undo-category', (_e, device: string, id: string) =>
    call(routes.undoCategory(device, id)),
  );
  ipcMain.handle(
    'riftd:start-boss',
    (_e, device: string, id: string, req: StartBossRequest) =>
      call(routes.startBoss(device, id, req)),
  );
  ipcMain.handle(
    'riftd:cleanable',
    (_e, device: string, id: string, match?: boolean, since?: number) =>
      call(routes.cleanable(device, id, match, since)),
  );
  ipcMain.handle(
    'riftd:clean-tasks',
    (_e, device: string, id: string, tasks: CleanPick[]) =>
      call(routes.cleanTasks(device, id, tasks)),
  );
  ipcMain.handle(
    'riftd:clean-later',
    (_e, device: string, id: string, tasks: CleanPick[]) =>
      call(routes.cleanLater(device, id, tasks)),
  );
  ipcMain.handle('riftd:clean-job', (_e, device: string, id: string) =>
    call(routes.cleanJob(device, id)),
  );
  ipcMain.handle('riftd:stop-cleaning', (_e, device: string, id: string) =>
    call(routes.stopCleaning(device, id)),
  );
  ipcMain.handle(
    'riftd:restore-cleaned',
    (_e, device: string, id: string, record: string) =>
      call(routes.restoreCleaned(device, id, record)),
  );
  ipcMain.handle('riftd:start-boss-chat', (_e, device: string, id: string) =>
    call(routes.startBossChat(device, id)),
  );
  ipcMain.handle(
    'riftd:model',
    (_e, device: string, id: string, model: string) =>
      call(routes.setModel(device, id, model)),
  );
  ipcMain.handle(
    'riftd:effort',
    (_e, device: string, id: string, effort: string) =>
      call(routes.setEffort(device, id, effort)),
  );
  ipcMain.handle(
    'riftd:archive',
    (
      _e,
      device: string,
      id: string,
      archived: boolean,
      deleteWorktree?: boolean,
    ) => call(routes.setArchived(device, id, archived, deleteWorktree)),
  );
  ipcMain.handle(
    'riftd:set-agent',
    (_e, device: string, id: string, req: SetTaskAgentRequest) =>
      call(routes.setAgent(device, id, req)),
  );
  ipcMain.handle(
    'riftd:set-provider',
    (_e, device: string, id: string, provider: string, model: string) =>
      call(routes.setProvider(device, id, provider, model)),
  );
  ipcMain.handle('riftd:task-git', (_e, device: string, id: string) =>
    call(routes.taskGit(device, id)),
  );
  // The folder comes from riftd's own record of the task, so the renderer cannot point the file manager anywhere.
  const openFolder = (dir: string): Reply<null> => {
    const at = folderTarget(dir);
    if (!at) return { ok: false, status: 404, error: `目录已经不在了：${dir}` };
    shell.showItemInFolder(at);
    return { ok: true, status: 200, data: null };
  };
  ipcMain.handle(
    'rift:open-task-folder',
    async (_e, id: string): Promise<Reply<null>> => {
      const r = await riftdRequest<Task>('GET', routes.task('', id).path);
      return r.ok ? openFolder(r.data.workdir) : r;
    },
  );
  // Only a folder riftd names is opened, never one the window does.
  ipcMain.handle(
    'rift:open-work-folder',
    async (_e, work: string, place: string): Promise<Reply<null>> => {
      const r = await riftdRequest<WorkList>(
        'GET',
        routes.works('', true).path,
      );
      if (!r.ok) return r;
      const w = r.data.works.find((w) => w.id === work);
      const dir =
        w?.places.find((p) => p.id === place)?.dir ??
        w?.left?.find((f) => f.place_id === place)?.dir;
      return dir
        ? openFolder(dir)
        : { ok: false, status: 404, error: '这个文件夹已经不在了' };
    },
  );
  ipcMain.handle('riftd:worktree-status', (_e, device: string, id: string) =>
    call(routes.worktreeStatus(device, id)),
  );
  ipcMain.handle(
    'riftd:pinned',
    (_e, device: string, id: string, pinned: boolean) =>
      call(routes.setPinned(device, id, pinned)),
  );
  ipcMain.handle(
    'riftd:seen',
    (_e, device: string, id: string, req: SetSeenRequest) =>
      call(routes.setSeen(device, id, req)),
  );
  ipcMain.handle(
    'riftd:delete-task',
    (_e, device: string, id: string, opt?: DeleteOptions) =>
      call(routes.deleteTask(device, id, opt)),
  );
  ipcMain.handle(
    'riftd:commands',
    (_e, device: string, agent: string, workdir: string) =>
      call(routes.commands(device, agent, workdir)),
  );
  ipcMain.handle('rift:badge', (_e, text: unknown) =>
    app.dock?.setBadge(/^\d{1,2}\+?$/.test(String(text)) ? String(text) : ''),
  );
  ipcMain.handle('rift:notify', (e, v: unknown) => {
    const note = checkNote(v);
    if (!note) return;
    const sender = e.sender;
    notifier(note, () => {
      if (sender.isDestroyed()) return;
      const win = BrowserWindow.fromWebContents(sender);
      if (win?.isMinimized()) win.restore();
      win?.show();
      win?.focus();
      sender.send('rift:open-task', note.key);
    });
  });
  ipcMain.handle(
    'riftd:search',
    (_e, device: string, q: string, workdirs?: string[]) =>
      call(routes.search(device, q, workdirs)),
  );
  const openTerm = (
    sender: WebContents,
    handle: string,
    path: string,
    session: string,
    cols: number,
    rows: number,
  ) => {
    const key = String(handle);
    detachTerminal(key);
    if (!watchedSenders.has(sender)) {
      watchedSenders.add(sender);
      sender.once('destroyed', () => {
        for (const [k, t] of terminals)
          if (t.sender === sender) detachTerminal(k);
      });
    }
    const client = new TerminalClient(
      path,
      String(session ?? ''),
      size(cols, 80),
      size(rows, 24),
      {
        connect: (p) =>
          new WebSocket(
            `ws+unix://${defaultSocketPath()}:${p}`,
          ) as unknown as Socket,
        onEvent: (ev) => {
          if (!sender.isDestroyed())
            sender.send('rift:terminal-event', key, ev);
        },
        setTimeout: (f, ms) => setTimeout(f, ms),
        clearTimeout: (t) => clearTimeout(t as ReturnType<typeof setTimeout>),
      },
    );
    terminals.set(key, { client, sender });
    client.open();
  };
  ipcMain.handle(
    'rift:terminal-open',
    (
      e,
      handle: string,
      device: string,
      id: string,
      cols: number,
      rows: number,
      session: string,
    ) =>
      openTerm(
        e.sender,
        handle,
        routes.terminal(device, id),
        session,
        cols,
        rows,
      ),
  );
  ipcMain.handle(
    'rift:agent-login-open',
    (
      e,
      handle: string,
      device: string,
      kind: string,
      cols: number,
      rows: number,
    ) =>
      openTerm(
        e.sender,
        handle,
        routes.agentLogin(device, kind),
        '',
        cols,
        rows,
      ),
  );
  ipcMain.handle('riftd:device-info', (_e, device: string) =>
    call(routes.deviceInfo(device)),
  );
  ipcMain.handle('riftd:install-agent', (_e, device: string, kind: string) =>
    call(routes.installAgent(device, kind)),
  );
  ipcMain.handle('riftd:install-state', (_e, device: string, kind: string) =>
    call(routes.installState(device, kind)),
  );
  ipcMain.on('rift:terminal-input', (_e, handle: string, text: string) =>
    terminals.get(String(handle))?.client.write(String(text)),
  );
  ipcMain.on(
    'rift:terminal-resize',
    (_e, handle: string, cols: number, rows: number) =>
      terminals
        .get(String(handle))
        ?.client.resize(size(cols, 80), size(rows, 24)),
  );
  ipcMain.handle('rift:terminal-detach', (_e, handle: string) =>
    detachTerminal(String(handle)),
  );
  ipcMain.handle('riftd:terminal-close', (_e, device: string, id: string) =>
    call(routes.closeTerminal(device, id)),
  );
  ipcMain.handle('riftd:load-history', (e, device: string, id: string) =>
    hubOf(e.sender).loadHistory(String(device ?? ''), String(id ?? '')),
  );
  ipcMain.handle(
    'riftd:load-earlier',
    (e, device: string, id: string, before: number) =>
      hubOf(e.sender).loadEarlier(
        String(device ?? ''),
        String(id ?? ''),
        Number(before),
      ),
  );
  ipcMain.handle('riftd:watch-devices', (e, ids: string[]) =>
    hubOf(e.sender).watch(Array.isArray(ids) ? ids.map(String) : []),
  );
  ipcMain.handle('riftd:subscribe', (e) => hubOf(e.sender).start());
  ipcMain.handle('rift:panels-show', (_e, key: unknown, cmd: unknown) =>
    panelWindows.show(String(key), cmd),
  );
  ipcMain.handle('rift:panels-close', (_e, key: unknown) =>
    panelWindows.close(String(key)),
  );
  ipcMain.handle(
    'rift:panels-open-task',
    (_e, key: unknown, quote: unknown) => {
      if (!mainWindow || mainWindow.isDestroyed()) return;
      if (mainWindow.isMinimized()) mainWindow.restore();
      mainWindow.show();
      mainWindow.focus();
      mainWindow.webContents.send(
        'rift:open-task',
        String(key),
        quote === undefined ? undefined : String(quote),
      );
    },
  );
  ipcMain.handle('rift:panels-list', () => panelWindows.keys());
  ipcMain.handle('rift:panels-ready', (_e, key: unknown) =>
    panelWindows.ready(String(key)),
  );
  createWindow();

  app.on('activate', () => {
    if (!mainWindow) return createWindow();
    // It is hidden once closed, also while windows with panels are still there.
    if (!mainWindow.isVisible() && !mainWindow.isMinimized()) mainWindow.show();
  });
});

app.on('window-all-closed', () => {
  if (process.platform !== 'darwin') {
    app.quit();
  }
});
