import {
  decodeAttachmentPreview,
  MAX_ATTACHMENTS,
  type UploadedAttachment,
  validateFileInput,
} from '../../../shared/attachments';
import { HeldFiles, NOT_HELD } from '../attachments';
import { externalUrl } from '../links';
import { checkNote, type Notifier } from '../notifier';
import type { Connection, Rift, TerminalEvent } from '../rift';
import type { Reply } from '../riftd';
import { TerminalClient } from '../../../shared/terminal';
import type {
  AttachmentRef,
  Device,
  Preview,
  ProjectMarkView,
  ProvidersResponse,
} from '../../../shared/types';
import { newestMarks, sharers } from '../../../shared/projectmarks';
import { routes, type Route } from '../../../shared/routes';
import { WebEvents } from './events';
import { BASE, type Fetch, noLocal, WebClient } from './request';
import { type BrowserSocket, webSocket } from '../../../shared/socket';
import {
  devicesOfflineNote,
  providerReader,
  serverViews,
} from '../../../shared/providers';

export type WebDeps = {
  fetch: Fetch;
  socket: (url: string) => BrowserSocket;
  origin: { protocol: string; host: string };
  version: string;
  open: (url: string) => void;
  // A new tab, to be sent somewhere later: a browser lets a page open one only right at the click.
  tab: () => { go: (url: string) => void; close: () => void } | null;
  copy: (text: string) => Promise<void>;
  // Resolves with the files the user picked, or null when they cancelled.
  pickFiles: () => Promise<File[] | null>;
  notifier: Notifier;
  setTimeout: (f: () => void, ms: number) => unknown;
  clearTimeout: (t: unknown) => void;
};

const size = (v: unknown, fallback: number) => {
  const n = Math.floor(Number(v));
  return n >= 1 && n <= 1000 ? n : fallback;
};

// One failed request says little on a shaky network, and coming back up asks for everything again, so the connection
// counts as lost only after this long without any answer.
const DOWN_AFTER = 4_000;

// createWebRift implements Rift for the browser over rift-server's web gateway (decision 0077).
export function createWebRift(d: WebDeps): Rift {
  let onConnection: ((c: Connection) => void) | null = null;
  let up: boolean | null = null;
  let probing: unknown = null;
  let doubt: unknown = null;
  const settle = () => {
    if (probing !== null) d.clearTimeout(probing);
    if (doubt !== null) d.clearTimeout(doubt);
    probing = null;
    doubt = null;
  };
  const turn = (ok: boolean) => {
    if (ok === up) return;
    up = ok;
    onConnection?.(ok ? 'up' : 'down');
  };
  const reachable = (ok: boolean) => {
    if (!onConnection) return;
    if (ok) {
      settle();
      turn(true);
      return;
    }
    if (up !== true) turn(false);
    else
      doubt ??= d.setTimeout(() => {
        doubt = null;
        turn(false);
      }, DOWN_AFTER);
    // While rift-server does not answer, keep asking so the app comes back on its own.
    probing ??= d.setTimeout(
      () => {
        probing = null;
        void client.request(routes.account());
      },
      up ? 1_000 : 3_000,
    );
  };
  const client = new WebClient(d.fetch, reachable);
  const call = <T>(r: Parameters<WebClient['request']>[0] | null) =>
    r ? client.request<T>(r) : Promise.resolve(noLocal);

  const openers = new Set<(key: string) => void>();
  const terminals = new Map<string, TerminalClient>();
  const terminalListeners = new Map<string, Set<(ev: TerminalEvent) => void>>();
  const detach = (handle: string) => {
    terminals.get(handle)?.detach();
    terminals.delete(handle);
  };
  const openTerm = (
    key: string,
    device: string,
    path: string,
    session: string,
    cols: number,
    rows: number,
  ) => {
    detach(key);
    if (!device) {
      for (const f of terminalListeners.get(key) ?? [])
        f({ type: 'error', error: noLocal.error });
      return;
    }
    const t = new TerminalClient(
      path,
      String(session ?? ''),
      size(cols, 80),
      size(rows, 24),
      {
        connect: (p) => webSocket(BASE + p, d.socket, d.fetch, d.origin),
        onEvent: (ev) => {
          for (const f of terminalListeners.get(key) ?? []) f(ev);
        },
        setTimeout: d.setTimeout,
        clearTimeout: d.clearTimeout,
      },
    );
    terminals.set(key, t);
    t.open();
  };

  let events: WebEvents | null = null;
  let watched: string[] = [];

  // Which of the account's own computers or servers stands in for "this device" where providers are concerned
  // (decision 0110): kept once found, and looked up again once it stops answering. With none online there is only
  // what rift-server keeps, to show and not to change; that is never kept, so a device coming online is found next time.
  type StandIn = { id: string } | { kept: ProvidersResponse };
  let standIn: { id: string } | null = null;
  const stand = async (): Promise<StandIn> => {
    if (standIn) return standIn;
    const [ds, kept] = await Promise.all([
      client.request<Device[]>(routes.devices()),
      client.request<ProvidersResponse>(
        routes.server('GET', 'providers') as Route,
      ),
    ]);
    const devices = ds.ok && Array.isArray(ds.data) ? ds.data : [];
    const saved = kept.ok ? kept.data : { providers: [], routes: [] };
    const id = providerReader(
      devices,
      (saved.providers ?? []).map((p) => p.home_device_id),
    );
    if (!id) return { kept: saved };
    standIn = { id };
    return standIn;
  };
  const through = async <T>(route: (device: string) => Route) => {
    const pick = await stand();
    if (!('id' in pick))
      return { ok: false, status: 404, error: devicesOfflineNote } as Reply<T>;
    const r = await client.request<T>(route(pick.id));
    // Offline, or gone from the list: the next call looks for a device again.
    if (!r.ok && (r.status === 502 || r.status === 404)) standIn = null;
    return r;
  };

  // A browser keeps none of what is set for projects on all devices: it asks those that are there, and tells them.
  const marks = async (
    route: (device: string) => Route,
  ): Promise<Reply<ProjectMarkView[]>> => {
    const ds = await client.request<Device[]>(routes.devices());
    if (!ds.ok) return ds;
    const said = await Promise.all(
      sharers(ds.data).map((d) => client.request<ProjectMarkView[]>(route(d))),
    );
    const heard = said.flatMap((r) => (r.ok ? [r.data] : []));
    return heard.length
      ? { ok: true, status: 200, data: newestMarks(heard) }
      : { ok: false, status: 404, error: devicesOfflineNote };
  };

  const heldFiles = new HeldFiles<File>();
  const upload = async (
    device: string,
    id: string,
    file: { name: string; mime: string; data: Uint8Array },
  ) => {
    const name = String(file?.name ?? 'attachment');
    const mime = String(file?.mime ?? '');
    const data = file?.data ?? new Uint8Array();
    const bad = validateFileInput(name, data.byteLength, mime);
    if (bad) return { ok: false, status: 400, error: bad } as const;
    const r = await client.upload<AttachmentRef>(
      routes.attachmentUpload(device, id),
      { name, mime: mime || undefined, data },
    );
    if (!r.ok && r.status === 404)
      return { ...r, error: '目标设备的 riftd 版本过旧，不支持附件' };
    return r;
  };

  return {
    platform: 'web',
    service: async () => ({ state: 'ready', managed: false }),
    retryService: async () => {
      await client.request(routes.account());
      return { state: 'ready', managed: false };
    },
    onService: () => () => {},
    openLog: async () => {},
    info: async () => noLocal,
    account: () => call(routes.account()),
    login: (req) => call(routes.login(req)),
    logout: () => call(routes.logout()),
    localSettings: async () => noLocal,
    importLocalSettings: async () => noLocal,
    setTryDirect: async () => noLocal,
    server: (method, rest, body) => {
      const r = routes.server(method, rest, body);
      return r
        ? client.request(r)
        : Promise.resolve({ ok: false, status: 400, error: '不支持的操作' });
    },
    devices: () => call(routes.devices()),
    copy: (text) => d.copy(String(text)),
    appVersion: async () => d.version,
    openExternal: async (url) => {
      const u = externalUrl(url);
      if (u) d.open(u);
    },
    // A browser cannot listen on a port.
    openPort: () => call(null),
    portMaps: () => call(null),
    closePort: () => call(null),
    portGrants: (device) => call(device ? routes.portGrants(device) : null),
    putPortGrant: (device, req) =>
      call(device ? routes.putPortGrant(device, req) : null),
    removePortGrant: (device, port, user) =>
      call(device ? routes.removePortGrant(device, port, user) : null),
    openPreview: async (device, url) => {
      const route = routes.openPreview(device, url);
      if (!route) return 'https 的本机网页不能经服务端打开，请用桌面端';
      const tab = d.tab();
      if (!tab) return '浏览器拦住了新标签页，请允许这个网站弹出窗口';
      const r = await call<Preview>(route);
      if (!r.ok) {
        tab.close();
        return r.error;
      }
      tab.go(`${d.origin.protocol}//${d.origin.host}${r.data.path}`);
      return null;
    },
    addWorkdir: async () => null,
    addWorkdirAt: (device, path) =>
      call(device ? routes.addWorkdirAt(device, path) : null),
    folders: (device, path) =>
      call(device ? routes.folders(device, path) : null),
    removeWorkdir: (device, path) =>
      call(device ? routes.removeWorkdir(device, path) : null),
    chatRoot: (device) => call(device ? routes.chatRoot(device) : null),
    pickChatRoot: async () => null,
    worktreeRoot: (device) => call(device ? routes.worktreeRoot(device) : null),
    pickWorktreeRoot: async () => null,
    setWorktreeRoot: (device, path) =>
      call(device ? routes.setWorktreeRoot(device, path) : null),
    worktreeOptions: (device, workdir) =>
      call(device ? routes.worktreeOptions(device, workdir) : null),
    worktreeBranches: (device, workdir, q, sort) =>
      call(device ? routes.worktreeBranches(device, workdir, q, sort) : null),
    setChatRoot: (device, path) =>
      call(device ? routes.setChatRoot(device, path) : null),
    deviceSettings: (device) =>
      call(device ? routes.deviceSettings(device) : null),
    setDeviceSettings: (device, settings) =>
      call(device ? routes.setDeviceSettings(device, settings) : null),
    testProxy: (device, req) =>
      call(device ? routes.testProxy(device, req) : null),
    // The page is as new as the server that serves it.
    appUpdate: async () => ({ state: 'off' }),
    checkAppUpdate: async () => ({ state: 'off' }),
    installAppUpdate: async () => ({}),
    onAppUpdate: () => () => {},
    update: (device) => call(device ? routes.update(device) : null),
    checkUpdate: (device) => call(device ? routes.checkUpdate(device) : null),
    installUpdate: (device) =>
      call(device ? routes.installUpdate(device) : null),
    projects: (device) => call(routes.projects(device)),
    updateProject: (device, req) => call(routes.updateProject(device, req)),
    addRepos: (device, req) =>
      call(device ? routes.addRepos(device, req) : null),
    removeRepo: (device, req) =>
      call(device ? routes.removeRepo(device, req) : null),
    projectRules: (device, path) =>
      call(device ? routes.projectRules(device, path) : null),
    saveProjectRules: (device, req) =>
      call(device ? routes.saveProjectRules(device, req) : null),
    deviceAgentEnv: (device) => call(routes.deviceAgentEnv(device)),
    setDeviceAgentEnv: (device, req) =>
      call(routes.setDeviceAgentEnv(device, req)),
    testAgentEnv: (device, req) => call(routes.testAgentEnv(device, req)),
    showInFolder: async () => {},
    // A named device is asked directly, as when a task starts there. Otherwise one of the account's own computers or
    // servers stands in for this device and does the reading and the editing; a request from here never carries a key
    // (decision 0110), and adding a provider, which needs one, is left to the desktop app.
    providers: async (device) => {
      if (device) return call(routes.providers(device));
      const pick = await stand();
      if ('id' in pick) return call(routes.providers(pick.id));
      return {
        ok: false,
        status: 404,
        error: devicesOfflineNote,
        data: serverViews(pick.kept),
      };
    },
    // Read through one of the account's devices; values are typed in on the desktop app only (decision 0180).
    envVars: (device) =>
      device ? call(routes.envVars(device)) : through((d) => routes.envVars(d)),
    createEnvVar: async () => noLocal,
    updateEnvVar: async () => noLocal,
    replaceEnvVar: async () => noLocal,
    deleteEnvVar: async () => noLocal,
    envVarsSole: async () => noLocal,
    joinMemoryScope: async () => noLocal,
    memoryPlan: (device) => call(device ? routes.memoryPlan(device) : null),
    shareMemories: async () => noLocal,
    // The browser has no device of its own, so one is always named; which devices share is left to the desktop app.
    memoryScopes: (device) => call(device ? routes.memoryScopes(device) : null),
    setMemoryDevices: async () => noLocal,
    memories: (device, scope, deleted) =>
      call(device ? routes.memories(device, scope, deleted) : null),
    saveMemory: (device, req) =>
      call(device ? routes.saveMemory(device, req) : null),
    deleteMemory: (device, id) =>
      call(device ? routes.deleteMemory(device, id) : null),
    memoryVersions: (device, id) =>
      call(device ? routes.memoryVersions(device, id) : null),
    restoreMemory: (device, id, version) =>
      call(device ? routes.restoreMemory(device, id, version) : null),
    keepMemory: (device, id) =>
      call(device ? routes.keepMemory(device, id) : null),
    undoMemory: (device, id, version, task) =>
      call(device ? routes.undoMemory(device, id, version, task) : null),
    legacyMemories: (device) =>
      call(device ? routes.legacyMemories(device) : null),
    importMemories: (device, req) =>
      call(device ? routes.importMemories(device, req) : null),
    // The browser has no device of its own: each device's library is managed through the gateway.
    extensions: (device) => call(device ? routes.extensions(device) : null),
    scanExtensions: (device) =>
      call(device ? routes.scanExtensions(device) : null),
    importExtensions: (device, ids) =>
      call(device ? routes.importExtensions(device, ids) : null),
    importExtensionsFromDevice: (device, from, ids) =>
      call(
        device ? routes.importExtensionsFromDevice(device, from, ids) : null,
      ),
    setExtensionEnabled: (device, id, agents) =>
      call(device ? routes.setExtensionEnabled(device, id, agents) : null),
    removeExtension: (device, id) =>
      call(device ? routes.removeExtension(device, id) : null),
    readDirs: (device) => call(device ? routes.readDirs(device) : null),
    removeReadDir: (device, dir) =>
      call(device ? routes.removeReadDir(device, dir) : null),
    createProvider: async () => noLocal,
    updateProvider: (device, id, req) =>
      device
        ? call(routes.updateProvider(device, id, req))
        : through((d) => routes.updateProvider(d, id, req)),
    deleteProvider: (device, id, revision) =>
      device
        ? call(routes.deleteProvider(device, id, revision))
        : through((d) => routes.deleteProvider(d, id, revision)),
    setProviderRoute: (device, id, route) =>
      device
        ? call(routes.setProviderRoute(device, id, route))
        : through((d) => routes.setProviderRoute(d, id, route)),
    listProviderModels: (device, req) =>
      device
        ? call(routes.listProviderModels(device, req))
        : through((d) => routes.listProviderModels(d, req)),
    testProvider: (device, req) =>
      device
        ? call(routes.testProvider(device, req))
        : through((d) => routes.testProvider(d, req)),
    createTask: (device, req) => call(routes.createTask(device, req)),
    send: (device, id, req) => call(routes.send(device, id, req)),
    pickAttachments: async (device, id, maxCount) => {
      const picked = await d.pickFiles();
      if (!picked || picked.length === 0) return null;
      const limit = Math.max(
        0,
        Math.min(MAX_ATTACHMENTS, Math.floor(Number(maxCount) || 0)),
      );
      const uploaded: UploadedAttachment[] = [];
      const errors: string[] = [];
      if (limit <= 0) {
        errors.push(`单条消息最多只能附带 ${MAX_ATTACHMENTS} 个附件`);
        return { uploaded, errors };
      }
      if (picked.length > limit)
        errors.push(
          `单条消息最多只能附带 ${MAX_ATTACHMENTS} 个附件，已忽略超出部分`,
        );
      for (const f of picked.slice(0, limit)) {
        const bad = validateFileInput(f.name, f.size, f.type);
        if (bad) {
          errors.push(bad);
          continue;
        }
        let data: Uint8Array;
        try {
          data = new Uint8Array(await f.arrayBuffer());
        } catch {
          errors.push(`读不到文件：${f.name}`);
          continue;
        }
        const r = await upload(device, id, {
          name: f.name,
          mime: f.type,
          data,
        });
        if (!r.ok) {
          errors.push(r.status === 404 ? r.error : `${f.name}：${r.error}`);
          continue;
        }
        const p = decodeAttachmentPreview(f.name, r.data.mime, data);
        uploaded.push({
          ref: r.data,
          held: heldFiles.hold(f),
          preview:
            r.data.kind === 'image' && p.kind === 'image' ? p.src : undefined,
        });
      }
      return { uploaded, errors };
    },
    uploadAgain: async (device, id, held) => {
      const f = heldFiles.get(held);
      const data = await f?.arrayBuffer().catch(() => undefined);
      return f && data
        ? upload(device, id, {
            name: f.name,
            mime: f.type,
            data: new Uint8Array(data),
          })
        : { ok: false, status: 400, error: NOT_HELD };
    },
    uploadAttachment: upload,
    readAttachment: async (device, id, aid, name) => {
      const r = await client.download(
        routes.readAttachment(device, id, aid).path,
      );
      if (!r.ok) return r;
      return {
        ok: true,
        status: r.status,
        data: decodeAttachmentPreview(
          String(name ?? ''),
          r.data.mime,
          r.data.data,
        ),
      };
    },
    respond: (device, id, rid, req) =>
      call(routes.respond(device, id, rid, req)),
    interrupt: (device, id) => call(routes.interrupt(device, id)),
    editQueued: (device, id, qid, text) =>
      call(routes.editQueued(device, id, qid, text)),
    withdrawQueued: (device, id, qid) =>
      call(routes.withdrawQueued(device, id, qid)),
    steerQueued: (device, id, qid) => call(routes.steerQueued(device, id, qid)),
    resumeQueue: (device, id) => call(routes.resumeQueue(device, id)),
    stepAction: (device, id, toolUseId, action) =>
      call(routes.stepAction(device, id, toolUseId, action)),
    continueTask: (device, id, cut) =>
      call(routes.continueTask(device, id, cut)),
    continueLater: (device, id, cut) =>
      call(routes.continueLater(device, id, cut)),
    retryInitScript: (device, id) => call(routes.retryInitScript(device, id)),
    stepOutput: (device, id, toolUseId) =>
      call(routes.stepOutput(device, id, toolUseId)),
    listFiles: (device, id, rel) => call(routes.listFiles(device, id, rel)),
    readFile: (device, id, rel) => call(routes.readFile(device, id, rel)),
    contextUsage: (device, id) => call(routes.contextUsage(device, id)),
    forkOptions: (device, id) => call(routes.forkOptions(device, id)),
    fork: (device, id, req) => call(routes.fork(device, id, req)),
    rewindOptions: (device, id, seq) =>
      call(routes.rewindOptions(device, id, seq)),
    rewind: (device, id, req) => call(routes.rewind(device, id, req)),
    sideQuestions: (device, id) => call(routes.sideQuestions(device, id)),
    askSide: (device, id, question) =>
      call(routes.askSide(device, id, question)),
    setPermissionMode: (device, id, mode) =>
      call(routes.setPermissionMode(device, id, mode)),
    setPlanMode: (device, id, plan) =>
      call(routes.setPlanMode(device, id, plan)),
    todos: (device, words, done) => call(routes.todos(device, words, done)),
    droppedTodos: (device) => call(routes.droppedTodos(device)),
    addTodo: (device, req) => call(routes.addTodo(device, req)),
    changeTodo: (device, id, req) => call(routes.changeTodo(device, id, req)),
    deleteTodo: (device, id) => call(routes.deleteTodo(device, id)),
    startTodo: (device, id, version) =>
      call(routes.startTodo(device, id, version)),
    handTodo: (device, id, req) => call(routes.handTodo(device, id, req)),
    moveTodo: (device, id, req) => call(routes.moveTodo(device, id, req)),
    setQueue: (device, category, on) =>
      call(routes.setQueue(device, category, on)),
    todoBack: (device, id, text) => call(routes.todoBack(device, id, text)),
    todoTalk: (device, id) => call(routes.todoTalk(device, id)),
    askTodo: (device, id, text) => call(routes.askTodo(device, id, text)),
    projectMarks: () => marks((d) => routes.projectMarks(d)),
    muteProjects: (req) => marks((d) => routes.muteProjects(d, req)),
    works: (device, archived) => call(routes.works(device, archived)),
    changeWork: (device, id, req) => call(routes.changeWork(device, id, req)),
    endWork: (device, id, version) => call(routes.endWork(device, id, version)),
    archiveWork: (device, id, version, confirm) =>
      call(routes.archiveWork(device, id, version, confirm)),
    letOthers: (device, id) => call(routes.letOthers(device, id)),
    categories: (device) => call(routes.categories(device)),
    makeCategory: (device, req) => call(routes.makeCategory(device, req)),
    updateCategory: (device, id, req) =>
      call(routes.updateCategory(device, id, req)),
    capabilities: (device) => call(routes.capabilities(device)),
    undoCategory: (device, id) => call(routes.undoCategory(device, id)),
    startBoss: (device, id, req) => call(routes.startBoss(device, id, req)),
    cleanable: (device, id, match, since) =>
      call(routes.cleanable(device, id, match, since)),
    cleanTasks: (device, id, tasks) =>
      call(routes.cleanTasks(device, id, tasks)),
    cleanLater: (device, id, tasks) =>
      call(routes.cleanLater(device, id, tasks)),
    cleanJob: (device, id) => call(routes.cleanJob(device, id)),
    stopCleaning: (device, id) => call(routes.stopCleaning(device, id)),
    restoreCleaned: (device, id, record) =>
      call(routes.restoreCleaned(device, id, record)),
    startBossChat: (device, id) => call(routes.startBossChat(device, id)),
    setTitle: (device, id, title) => call(routes.setTitle(device, id, title)),
    setModel: (device, id, model) => call(routes.setModel(device, id, model)),
    setEffort: (device, id, effort) =>
      call(routes.setEffort(device, id, effort)),
    setArchived: (device, id, archived, deleteWorktree) =>
      call(routes.setArchived(device, id, archived, deleteWorktree)),
    setAgent: (device, id, req) => call(routes.setAgent(device, id, req)),
    setProvider: (device, id, provider, model) =>
      call(routes.setProvider(device, id, provider, model)),
    taskGit: (device, id) => call(routes.taskGit(device, id)),
    openTaskFolder: async () => noLocal,
    openWorkFolder: async () => noLocal,
    worktreeStatus: (device, id) => call(routes.worktreeStatus(device, id)),
    setPinned: (device, id, pinned) =>
      call(routes.setPinned(device, id, pinned)),
    setSeen: (device, id, req) => call(routes.setSeen(device, id, req)),
    deleteTask: (device, id, opt) => call(routes.deleteTask(device, id, opt)),
    commands: (device, agent, workdir) =>
      call(routes.commands(device, agent, workdir)),
    search: (device, q, workdirs) => call(routes.search(device, q, workdirs)),
    openTerminal: async (handle, device, id, cols, rows, session) =>
      openTerm(
        String(handle),
        device,
        routes.terminal(device, id),
        session,
        cols,
        rows,
      ),
    openAgentLogin: async (handle, device, kind, cols, rows) =>
      openTerm(
        String(handle),
        device,
        routes.agentLogin(device, kind),
        '',
        cols,
        rows,
      ),
    deviceInfo: (device) => call(routes.deviceInfo(device)),
    installAgent: (device, kind) => call(routes.installAgent(device, kind)),
    installState: (device, kind) => call(routes.installState(device, kind)),
    terminalInput: (handle, text) =>
      terminals.get(String(handle))?.write(String(text)),
    resizeTerminal: (handle, cols, rows) =>
      terminals.get(String(handle))?.resize(size(cols, 80), size(rows, 24)),
    detachTerminal: async (handle) => detach(String(handle)),
    closeTerminal: (device, id) => call(routes.closeTerminal(device, id)),
    onTerminal: (handle, f) => {
      const set = terminalListeners.get(handle) ?? new Set();
      set.add(f);
      terminalListeners.set(handle, set);
      return () => {
        set.delete(f);
        if (set.size === 0) terminalListeners.delete(handle);
      };
    },
    loadHistory: async (device, id) =>
      events
        ? events.loadHistory(String(device), String(id))
        : { ok: false, status: 0, error: '还没连上服务端，请稍后重试' },
    loadEarlier: async (device, id, before) =>
      events
        ? events.loadEarlier(String(device), String(id), Number(before))
        : { ok: false, status: 0, error: '还没连上服务端，请稍后重试' },
    watchDevices: async (ids) => {
      watched = Array.isArray(ids) ? ids.map(String) : [];
      events?.watch(watched);
    },
    setBadge: async () => {},
    notify: async (v) => {
      const note = checkNote(v);
      if (!note) return;
      d.notifier(note, () => {
        for (const f of openers) f(note.key);
      });
    },
    onOpenTask: (fn) => {
      openers.add(fn);
      return () => openers.delete(fn);
    },
    subscribe: (onNotice, conn) => {
      events?.stop();
      settle();
      onConnection = conn;
      up = null;
      conn('connecting');
      events = new WebEvents({
        fetch: d.fetch,
        get: (r) => client.request(r),
        onNotice,
        timers: { setTimeout: d.setTimeout, clearTimeout: d.clearTimeout },
      });
      events.watch(watched);
      events.start();
      void client.request(routes.account());
      return () => {
        events?.stop();
        events = null;
        settle();
        onConnection = null;
      };
    },
  };
}
