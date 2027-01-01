import {
  contextBridge,
  ipcRenderer,
  type IpcRendererEvent,
  webFrame,
} from 'electron';
import type { PanelCommand } from './panels/command';
import type { Rift } from './rift';
import type { TerminalEvent } from '../../shared/terminal';

const rift: Rift = {
  platform: 'desktop',
  service: () => ipcRenderer.invoke('rift:service'),
  retryService: () => ipcRenderer.invoke('rift:service-retry'),
  onService: (cb) => {
    const h = (_e: IpcRendererEvent, s: Parameters<typeof cb>[0]) => cb(s);
    ipcRenderer.on('rift:service-state', h);
    void ipcRenderer.invoke('rift:service-now').then(cb);
    return () => ipcRenderer.off('rift:service-state', h);
  },
  openLog: () => ipcRenderer.invoke('rift:open-log'),
  info: () => ipcRenderer.invoke('riftd:info'),
  account: () => ipcRenderer.invoke('riftd:account'),
  login: (req) => ipcRenderer.invoke('riftd:login', req),
  logout: () => ipcRenderer.invoke('riftd:logout'),
  localSettings: () => ipcRenderer.invoke('riftd:local-settings'),
  importLocalSettings: () => ipcRenderer.invoke('riftd:import-local-settings'),
  setTryDirect: (tryDirect) =>
    ipcRenderer.invoke('riftd:set-direct', tryDirect),
  server: (method, rest, body) =>
    ipcRenderer.invoke('riftd:server', method, rest, body),
  devices: () => ipcRenderer.invoke('riftd:devices'),
  copy: (text) => ipcRenderer.invoke('rift:copy', text),
  setZoom: (factor) => webFrame.setZoomFactor(factor),
  panelWindows: {
    show: (key, cmd) => ipcRenderer.invoke('rift:panels-show', key, cmd),
    close: (key) => ipcRenderer.invoke('rift:panels-close', key),
    openTask: (key, quote) =>
      ipcRenderer.invoke('rift:panels-open-task', key, quote),
    onOpen: (cb) => {
      const h = (_e: IpcRendererEvent, keys: string[]) => cb(keys);
      ipcRenderer.on('rift:panels-open', h);
      void ipcRenderer.invoke('rift:panels-list').then(cb);
      return () => {
        ipcRenderer.off('rift:panels-open', h);
      };
    },
    onCommand: (key, cb) => {
      const h = (_e: IpcRendererEvent, cmd: PanelCommand) => cb(cmd);
      ipcRenderer.on('rift:panels-command', h);
      void ipcRenderer
        .invoke('rift:panels-ready', key)
        .then((cmds: PanelCommand[]) => cmds.forEach(cb));
      return () => {
        ipcRenderer.off('rift:panels-command', h);
      };
    },
  },
  appVersion: () => ipcRenderer.invoke('rift:app-version'),
  openExternal: (url) => ipcRenderer.invoke('rift:open-external', url),
  openPort: (device, port, page) =>
    ipcRenderer.invoke('riftd:open-port', device, port, page),
  portMaps: () => ipcRenderer.invoke('riftd:port-maps'),
  closePort: (id) => ipcRenderer.invoke('riftd:close-port', id),
  portGrants: (device) => ipcRenderer.invoke('riftd:port-grants', device),
  putPortGrant: (device, req) =>
    ipcRenderer.invoke('riftd:put-port-grant', device, req),
  removePortGrant: (device, port, user) =>
    ipcRenderer.invoke('riftd:remove-port-grant', device, port, user),
  addWorkdir: () => ipcRenderer.invoke('riftd:add-workdir'),
  addWorkdirAt: (device, path) =>
    ipcRenderer.invoke('riftd:add-workdir-at', device, path),
  folders: (device, path) => ipcRenderer.invoke('riftd:folders', device, path),
  removeWorkdir: (device, path) =>
    ipcRenderer.invoke('riftd:remove-workdir', device, path),
  chatRoot: (device) => ipcRenderer.invoke('riftd:chat-root', device),
  pickChatRoot: () => ipcRenderer.invoke('riftd:pick-chat-root'),
  setChatRoot: (device, path) =>
    ipcRenderer.invoke('riftd:set-chat-root', device, path),
  worktreeRoot: (device) => ipcRenderer.invoke('riftd:worktree-root', device),
  pickWorktreeRoot: () => ipcRenderer.invoke('riftd:pick-worktree-root'),
  setWorktreeRoot: (device, path) =>
    ipcRenderer.invoke('riftd:set-worktree-root', device, path),
  worktreeOptions: (device, workdir) =>
    ipcRenderer.invoke('riftd:worktree-options', device, workdir),
  worktreeBranches: (device, workdir, q, sort) =>
    ipcRenderer.invoke('riftd:worktree-branches', device, workdir, q, sort),
  deviceSettings: (device) =>
    ipcRenderer.invoke('riftd:device-settings', device),
  testProxy: (device, req) =>
    ipcRenderer.invoke('riftd:test-proxy', device, req),
  setDeviceSettings: (device, settings) =>
    ipcRenderer.invoke('riftd:set-device-settings', device, settings),
  appUpdate: () => ipcRenderer.invoke('rift:app-update'),
  checkAppUpdate: () => ipcRenderer.invoke('rift:app-update-check'),
  installAppUpdate: (force) =>
    ipcRenderer.invoke('rift:app-update-install', force),
  onAppUpdate: (cb) => {
    const h = (_e: IpcRendererEvent, s: Parameters<typeof cb>[0]) => cb(s);
    ipcRenderer.on('rift:app-update-state', h);
    return () => ipcRenderer.off('rift:app-update-state', h);
  },
  update: (device) => ipcRenderer.invoke('riftd:update', device),
  checkUpdate: (device) => ipcRenderer.invoke('riftd:check-update', device),
  installUpdate: (device) => ipcRenderer.invoke('riftd:install-update', device),
  projects: (device) => ipcRenderer.invoke('riftd:projects', device),
  updateProject: (device, req) =>
    ipcRenderer.invoke('riftd:update-project', device, req),
  addRepos: (device, req) => ipcRenderer.invoke('riftd:add-repos', device, req),
  removeRepo: (device, req) =>
    ipcRenderer.invoke('riftd:remove-repo', device, req),
  projectRules: (device, path) =>
    ipcRenderer.invoke('riftd:project-rules', device, path),
  saveProjectRules: (device, req) =>
    ipcRenderer.invoke('riftd:save-project-rules', device, req),
  deviceAgentEnv: (device) =>
    ipcRenderer.invoke('riftd:device-agent-env', device),
  setDeviceAgentEnv: (device, req) =>
    ipcRenderer.invoke('riftd:set-device-agent-env', device, req),
  testAgentEnv: (device, req) =>
    ipcRenderer.invoke('riftd:test-agent-env', device, req),
  showInFolder: (path) => ipcRenderer.invoke('rift:show-in-folder', path),
  providers: (device) => ipcRenderer.invoke('riftd:providers', device),
  envVars: (device) => ipcRenderer.invoke('riftd:env-vars', device),
  createEnvVar: (req) => ipcRenderer.invoke('riftd:create-env-var', req),
  updateEnvVar: (id, req) =>
    ipcRenderer.invoke('riftd:update-env-var', id, req),
  replaceEnvVar: (id, req) =>
    ipcRenderer.invoke('riftd:replace-env-var', id, req),
  deleteEnvVar: (id, revision) =>
    ipcRenderer.invoke('riftd:delete-env-var', id, revision),
  envVarsSole: () => ipcRenderer.invoke('riftd:env-vars-sole'),
  joinMemoryScope: (scope) =>
    ipcRenderer.invoke('riftd:join-memory-scope', scope),
  memoryPlan: (device) => ipcRenderer.invoke('riftd:memory-plan', device),
  shareMemories: () => ipcRenderer.invoke('riftd:share-memories'),
  memoryScopes: (device) => ipcRenderer.invoke('riftd:memory-scopes', device),
  setMemoryDevices: (req) =>
    ipcRenderer.invoke('riftd:set-memory-devices', req),
  memories: (device, scope, deleted) =>
    ipcRenderer.invoke('riftd:memories', device, scope, deleted),
  saveMemory: (device, req) =>
    ipcRenderer.invoke('riftd:save-memory', device, req),
  deleteMemory: (device, id) =>
    ipcRenderer.invoke('riftd:delete-memory', device, id),
  memoryVersions: (device, id) =>
    ipcRenderer.invoke('riftd:memory-versions', device, id),
  restoreMemory: (device, id, version) =>
    ipcRenderer.invoke('riftd:restore-memory', device, id, version),
  keepMemory: (device, id) =>
    ipcRenderer.invoke('riftd:keep-memory', device, id),
  undoMemory: (device, id, version, task) =>
    ipcRenderer.invoke('riftd:undo-memory', device, id, version, task),
  legacyMemories: (device) =>
    ipcRenderer.invoke('riftd:legacy-memories', device),
  importMemories: (device, req) =>
    ipcRenderer.invoke('riftd:import-memories', device, req),
  extensions: (device) => ipcRenderer.invoke('riftd:extensions', device),
  scanExtensions: (device) =>
    ipcRenderer.invoke('riftd:scan-extensions', device),
  importExtensions: (device, ids) =>
    ipcRenderer.invoke('riftd:import-extensions', device, ids),
  importExtensionsFromDevice: (device, from, ids) =>
    ipcRenderer.invoke('riftd:import-extensions-from', device, from, ids),
  setExtensionEnabled: (device, id, agents) =>
    ipcRenderer.invoke('riftd:set-extension', device, id, agents),
  removeExtension: (device, id) =>
    ipcRenderer.invoke('riftd:remove-extension', device, id),
  readDirs: (device) => ipcRenderer.invoke('riftd:read-dirs', device),
  removeReadDir: (device, dir) =>
    ipcRenderer.invoke('riftd:remove-read-dir', device, dir),
  createProvider: (device, req) =>
    ipcRenderer.invoke('riftd:create-provider', device, req),
  updateProvider: (device, id, req) =>
    ipcRenderer.invoke('riftd:update-provider', device, id, req),
  deleteProvider: (device, id, revision) =>
    ipcRenderer.invoke('riftd:delete-provider', device, id, revision),
  setProviderRoute: (device, id, route) =>
    ipcRenderer.invoke('riftd:provider-route', device, id, route),
  listProviderModels: (device, req) =>
    ipcRenderer.invoke('riftd:provider-models', device, req),
  testProvider: (device, req) =>
    ipcRenderer.invoke('riftd:provider-test', device, req),
  createTask: (device, req) =>
    ipcRenderer.invoke('riftd:create-task', device, req),
  send: (device, id, req) => ipcRenderer.invoke('riftd:send', device, id, req),
  pickAttachments: (device, id, maxCount) =>
    ipcRenderer.invoke('riftd:pick-attachments', device, id, maxCount),
  uploadAgain: (device, id, held) =>
    ipcRenderer.invoke('riftd:upload-again', device, id, held),
  uploadAttachment: (device, id, file) =>
    ipcRenderer.invoke('riftd:upload-attachment', device, id, file),
  readAttachment: (device, id, aid, name) =>
    ipcRenderer.invoke('riftd:read-attachment', device, id, aid, name),
  respond: (device, id, rid, req) =>
    ipcRenderer.invoke('riftd:respond', device, id, rid, req),
  interrupt: (device, id) => ipcRenderer.invoke('riftd:interrupt', device, id),
  editQueued: (device, id, qid, text) =>
    ipcRenderer.invoke('riftd:queue-edit', device, id, qid, text),
  withdrawQueued: (device, id, qid) =>
    ipcRenderer.invoke('riftd:queue-withdraw', device, id, qid),
  steerQueued: (device, id, qid) =>
    ipcRenderer.invoke('riftd:queue-steer', device, id, qid),
  resumeQueue: (device, id) =>
    ipcRenderer.invoke('riftd:queue-resume', device, id),
  stepAction: (device, id, toolUseId, action) =>
    ipcRenderer.invoke('riftd:step', device, id, toolUseId, action),
  continueTask: (device, id, cut) =>
    ipcRenderer.invoke('riftd:continue', device, id, cut),
  continueLater: (device, id, cut) =>
    ipcRenderer.invoke('riftd:continue-later', device, id, cut),
  retryInitScript: (device, id) =>
    ipcRenderer.invoke('riftd:retry-init-script', device, id),
  stepOutput: (device, id, toolUseId) =>
    ipcRenderer.invoke('riftd:step-output', device, id, toolUseId),
  listFiles: (device, id, rel) =>
    ipcRenderer.invoke('riftd:files', device, id, rel),
  readFile: (device, id, rel) =>
    ipcRenderer.invoke('riftd:file', device, id, rel),
  contextUsage: (device, id) => ipcRenderer.invoke('riftd:context', device, id),
  forkOptions: (device, id) =>
    ipcRenderer.invoke('riftd:fork-options', device, id),
  fork: (device, id, req) => ipcRenderer.invoke('riftd:fork', device, id, req),
  rewindOptions: (device, id, seq) =>
    ipcRenderer.invoke('riftd:rewind-options', device, id, seq),
  rewind: (device, id, req) =>
    ipcRenderer.invoke('riftd:rewind', device, id, req),
  sideQuestions: (device, id) =>
    ipcRenderer.invoke('riftd:side-questions', device, id),
  askSide: (device, id, question) =>
    ipcRenderer.invoke('riftd:side-ask', device, id, question),
  setPermissionMode: (device, id, mode) =>
    ipcRenderer.invoke('riftd:permission-mode', device, id, mode),
  setPlanMode: (device, id, plan) =>
    ipcRenderer.invoke('riftd:plan', device, id, plan),
  todos: (device, words, done) =>
    ipcRenderer.invoke('riftd:todos', device, words, done),
  droppedTodos: (device) => ipcRenderer.invoke('riftd:dropped-todos', device),
  addTodo: (device, req) => ipcRenderer.invoke('riftd:add-todo', device, req),
  changeTodo: (device, id, req) =>
    ipcRenderer.invoke('riftd:change-todo', device, id, req),
  deleteTodo: (device, id) =>
    ipcRenderer.invoke('riftd:delete-todo', device, id),
  startTodo: (device, id, version) =>
    ipcRenderer.invoke('riftd:start-todo', device, id, version),
  handTodo: (device, id, req) =>
    ipcRenderer.invoke('riftd:hand-todo', device, id, req),
  moveTodo: (device, id, req) =>
    ipcRenderer.invoke('riftd:move-todo', device, id, req),
  setQueue: (device, category, on) =>
    ipcRenderer.invoke('riftd:set-queue', device, category, on),
  todoBack: (device, id, text) =>
    ipcRenderer.invoke('riftd:todo-back', device, id, text),
  todoTalk: (device, id) => ipcRenderer.invoke('riftd:todo-talk', device, id),
  askTodo: (device, id, text) =>
    ipcRenderer.invoke('riftd:ask-todo', device, id, text),
  projectMarks: () => ipcRenderer.invoke('riftd:project-marks'),
  muteProjects: (req) => ipcRenderer.invoke('riftd:mute-projects', req),
  works: (device, archived) =>
    ipcRenderer.invoke('riftd:works', device, archived),
  changeWork: (device, id, req) =>
    ipcRenderer.invoke('riftd:change-work', device, id, req),
  endWork: (device, id, version) =>
    ipcRenderer.invoke('riftd:end-work', device, id, version),
  archiveWork: (device, id, version, confirm) =>
    ipcRenderer.invoke('riftd:archive-work', device, id, version, confirm),
  letOthers: (device, id) => ipcRenderer.invoke('riftd:let-others', device, id),
  categories: (device) => ipcRenderer.invoke('riftd:categories', device),
  makeCategory: (device, req) =>
    ipcRenderer.invoke('riftd:make-category', device, req),
  updateCategory: (device, id, req) =>
    ipcRenderer.invoke('riftd:update-category', device, id, req),
  capabilities: (device) => ipcRenderer.invoke('riftd:capabilities', device),
  undoCategory: (device, id) =>
    ipcRenderer.invoke('riftd:undo-category', device, id),
  startBoss: (device, id, req) =>
    ipcRenderer.invoke('riftd:start-boss', device, id, req),
  cleanable: (device, id, match, since) =>
    ipcRenderer.invoke('riftd:cleanable', device, id, match, since),
  cleanTasks: (device, id, tasks) =>
    ipcRenderer.invoke('riftd:clean-tasks', device, id, tasks),
  cleanLater: (device, id, tasks) =>
    ipcRenderer.invoke('riftd:clean-later', device, id, tasks),
  cleanJob: (device, id) => ipcRenderer.invoke('riftd:clean-job', device, id),
  stopCleaning: (device, id) =>
    ipcRenderer.invoke('riftd:stop-cleaning', device, id),
  restoreCleaned: (device, id, record) =>
    ipcRenderer.invoke('riftd:restore-cleaned', device, id, record),
  startBossChat: (device, id) =>
    ipcRenderer.invoke('riftd:start-boss-chat', device, id),
  setTitle: (device, id, title) =>
    ipcRenderer.invoke('riftd:title', device, id, title),
  setModel: (device, id, model) =>
    ipcRenderer.invoke('riftd:model', device, id, model),
  setEffort: (device, id, effort) =>
    ipcRenderer.invoke('riftd:effort', device, id, effort),
  setArchived: (device, id, archived, deleteWorktree) =>
    ipcRenderer.invoke('riftd:archive', device, id, archived, deleteWorktree),
  setAgent: (device, id, req) =>
    ipcRenderer.invoke('riftd:set-agent', device, id, req),
  setProvider: (device, id, provider, model) =>
    ipcRenderer.invoke('riftd:set-provider', device, id, provider, model),
  taskGit: (device, id) => ipcRenderer.invoke('riftd:task-git', device, id),
  openTaskFolder: (id) => ipcRenderer.invoke('rift:open-task-folder', id),
  openWorkFolder: (work, place) =>
    ipcRenderer.invoke('rift:open-work-folder', work, place),
  worktreeStatus: (device, id) =>
    ipcRenderer.invoke('riftd:worktree-status', device, id),
  setPinned: (device, id, pinned) =>
    ipcRenderer.invoke('riftd:pinned', device, id, pinned),
  setSeen: (device, id, req) =>
    ipcRenderer.invoke('riftd:seen', device, id, req),
  deleteTask: (device, id, opt) =>
    ipcRenderer.invoke('riftd:delete-task', device, id, opt),
  commands: (device, agent, workdir) =>
    ipcRenderer.invoke('riftd:commands', device, agent, workdir),
  search: (device, q, workdirs) =>
    ipcRenderer.invoke('riftd:search', device, q, workdirs),
  openTerminal: (handle, device, id, cols, rows, session) =>
    ipcRenderer.invoke(
      'rift:terminal-open',
      handle,
      device,
      id,
      cols,
      rows,
      session,
    ),
  terminalInput: (handle, text) =>
    ipcRenderer.send('rift:terminal-input', handle, text),
  resizeTerminal: (handle, cols, rows) =>
    ipcRenderer.send('rift:terminal-resize', handle, cols, rows),
  detachTerminal: (handle) =>
    ipcRenderer.invoke('rift:terminal-detach', handle),
  closeTerminal: (device, id) =>
    ipcRenderer.invoke('riftd:terminal-close', device, id),
  onTerminal: (handle, f) => {
    const l = (_e: IpcRendererEvent, h: string, ev: TerminalEvent) => {
      if (h === handle) f(ev);
    };
    ipcRenderer.on('rift:terminal-event', l);
    return () => ipcRenderer.off('rift:terminal-event', l);
  },
  loadHistory: (device, id) =>
    ipcRenderer.invoke('riftd:load-history', device, id),
  loadEarlier: (device, id, before) =>
    ipcRenderer.invoke('riftd:load-earlier', device, id, before),
  deviceInfo: (device) => ipcRenderer.invoke('riftd:device-info', device),
  installAgent: (device, kind) =>
    ipcRenderer.invoke('riftd:install-agent', device, kind),
  installState: (device, kind) =>
    ipcRenderer.invoke('riftd:install-state', device, kind),
  openAgentLogin: (handle, device, kind, cols, rows) =>
    ipcRenderer.invoke(
      'rift:agent-login-open',
      handle,
      device,
      kind,
      cols,
      rows,
    ),
  watchDevices: (ids) => ipcRenderer.invoke('riftd:watch-devices', ids),
  notify: (note) => ipcRenderer.invoke('rift:notify', note),
  setBadge: (text) => ipcRenderer.invoke('rift:badge', text),
  onOpenTask: (fn) => {
    const h = (_e: IpcRendererEvent, key: string, quote?: string) =>
      fn(key, quote);
    ipcRenderer.on('rift:open-task', h);
    return () => {
      ipcRenderer.off('rift:open-task', h);
    };
  },
  subscribe: (onNotice, onConnection) => {
    const n = (_e: IpcRendererEvent, v: Parameters<typeof onNotice>[0]) =>
      onNotice(v);
    const c = (_e: IpcRendererEvent, v: Parameters<typeof onConnection>[0]) =>
      onConnection(v);
    ipcRenderer.on('rift:notice', n);
    ipcRenderer.on('rift:connection', c);
    void ipcRenderer.invoke('riftd:subscribe');
    return () => {
      ipcRenderer.off('rift:notice', n);
      ipcRenderer.off('rift:connection', c);
    };
  },
};

contextBridge.exposeInMainWorld('rift', rift);
