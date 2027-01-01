import { isLocalUrl, portOf } from './localpage';
import { loginBody, serverPath } from './server-routes';
import type {
  AddReposRequest,
  AgentKind,
  CategoryChange,
  ChangeWorkRequest,
  CleanPick,
  CreateTaskRequest,
  DeviceAgentEnv,
  DeviceSettings,
  ForkTaskRequest,
  ImportMemoriesRequest,
  LocalLoginRequest,
  MoveTodoRequest,
  PermissionDecisionRequest,
  PermissionMode,
  ProbeProviderRequest,
  ProviderDeviceRoute,
  ProxySetting,
  ProxyTestRequest,
  PutPortGrantRequest,
  RemoveRepoRequest,
  RewindRequest,
  SaveEnvVarRequest,
  OwnTool,
  SaveMemoryRequest,
  SaveProviderRequest,
  SaveRulesRequest,
  SendMessageRequest,
  SetMemoryDevicesRequest,
  SetSeenRequest,
  StartBossRequest,
  TestAgentEnvRequest,
  TodoChange,
  TodoHand,
  MuteProjectsRequest,
  UpdateProjectRequest,
  SetTaskAgentRequest,
} from './types';

// How each Rift call reaches riftd; the desktop main process and the web app both build requests here,
// so the two cannot drift apart (decision 0077). Pure: no Node, no DOM.

// What else goes with a deleted task: its worktree, unless keepDirty and it holds uncommitted changes, and whatever
// still runs in the background (decision 0129).
export type DeleteOptions = {
  worktree?: boolean;
  keepDirty?: boolean;
  stopBackground?: boolean;
};

// What the page behind a port is, for the list of the ports open here.
export type PortPage = { task?: string; https?: boolean; manual?: boolean };

export type Method = 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';
export type Route = { method: Method; path: string; body?: unknown };

const s = (v: unknown) => String(v ?? '');
const enc = (v: unknown) => encodeURIComponent(s(v));

export function devicePath(device: string, path: string): string {
  return device ? `/v1/devices/${encodeURIComponent(device)}${path}` : path;
}

export const taskPath = (device: unknown, id: unknown) =>
  devicePath(s(device), `/v1/tasks/${enc(id)}`);

const memory = (id: unknown, what = '') => `/v1/memories/${enc(id)}${what}`;
const todo = (device: unknown, id: unknown, what = '') =>
  devicePath(s(device), `/v1/todos/${enc(id)}${what}`);
const category = (device: unknown, id: unknown, what = '') =>
  devicePath(s(device), `/v1/categories/${enc(id)}${what}`);
const work = (device: unknown, id: unknown, what = '') =>
  devicePath(s(device), `/v1/works/${enc(id)}${what}`);
const provider = (id: unknown) => `/v1/providers/${enc(id)}`;
const ext = (device: unknown, rest: string) =>
  devicePath(s(device), `/v1/extensions${rest}`);
const ids = (v: unknown) => (Array.isArray(v) ? v.map(s) : []);

// Only what the renderer actually changes is sent: riftd leaves the other fields as they are (decision 0116), and the
// host switch names only the agents it changes (decision 0123).
function proxyOf(v: unknown): ProxySetting {
  const p = (v ?? {}) as Record<string, unknown>;
  return {
    mode: s(p.mode) as ProxySetting['mode'],
    ...(p.url ? { url: s(p.url) } : {}),
  };
}

function settingsChange(v: unknown): DeviceSettings {
  const c = (v ?? {}) as Record<string, unknown>;
  const out: DeviceSettings = {};
  if (typeof c.host_extensions === 'boolean')
    out.host_extensions = c.host_extensions;
  if (
    c.host_extensions_agents &&
    typeof c.host_extensions_agents === 'object'
  ) {
    const host: Partial<Record<AgentKind, boolean>> = {};
    for (const [agent, on] of Object.entries(c.host_extensions_agents)) {
      if (typeof on === 'boolean') host[agent as AgentKind] = on;
    }
    out.host_extensions_agents = host;
  }
  if (typeof c.remote_terminal === 'boolean')
    out.remote_terminal = c.remote_terminal;
  if (typeof c.remote_ports === 'boolean') out.remote_ports = c.remote_ports;
  if (typeof c.auto_update === 'boolean') out.auto_update = c.auto_update;
  if (typeof c.keep_awake === 'boolean') out.keep_awake = c.keep_awake;
  if (typeof c.memory === 'boolean') out.memory = c.memory;
  if (Array.isArray(c.memory_devices))
    out.memory_devices = c.memory_devices.map(String);
  if (Array.isArray(c.tools))
    out.tools = c.tools.map((t: OwnTool) => ({
      name: String(t.name),
      ...(t.note ? { note: String(t.note) } : {}),
    }));
  if (c.relay_providers && typeof c.relay_providers === 'object') {
    const relay: Record<string, boolean> = {};
    for (const [id, on] of Object.entries(c.relay_providers)) {
      if (typeof on === 'boolean') relay[id] = on;
    }
    out.relay_providers = relay;
  }
  if (c.proxies && typeof c.proxies === 'object')
    out.proxies = Object.fromEntries(
      Object.entries(c.proxies).map(([source, p]) => [source, proxyOf(p)]),
    );
  return out;
}
const queued = (device: unknown, id: unknown, qid: unknown) =>
  `${taskPath(device, id)}/queue/${enc(qid)}`;

const r = (method: Method, path: string, body?: unknown): Route =>
  body === undefined ? { method, path } : { method, path, body };

export const routes = {
  info: () => r('GET', '/v1/info'),
  account: () => r('GET', '/v1/account'),
  // The request carries a password: it goes straight to riftd and is never logged or kept on the way.
  login: (req: LocalLoginRequest) => r('POST', '/v1/login', loginBody(req)),
  logout: () => r('POST', '/v1/logout'),
  localSettings: () => r('GET', '/v1/local-settings'),
  importLocalSettings: () => r('POST', '/v1/local-settings/import'),
  setTryDirect: (tryDirect: unknown) =>
    r('PUT', '/v1/account/direct', { try_direct: Boolean(tryDirect) }),
  // null when the route is off the account allowlist.
  server: (method: unknown, rest: unknown, body?: unknown): Route | null => {
    const p = serverPath(method, rest);
    return p ? r(method as Method, p, body) : null;
  },
  devices: () => r('GET', '/v1/devices'),
  // Always asked of this device: it is the one that listens (decision 0167).
  openPort: (device: unknown, port: unknown, page?: PortPage) =>
    r('POST', '/v1/port-maps', {
      device_id: s(device),
      port: Number(port),
      ...(page?.task ? { task_id: s(page.task) } : {}),
      ...(page?.https ? { https: true } : {}),
      ...(page?.manual ? { manual: true } : {}),
    }),
  portMaps: () => r('GET', '/v1/port-maps'),
  closePort: (id: unknown) => r('DELETE', `/v1/port-maps/${enc(id)}`),
  portGrants: (device: unknown) =>
    r('GET', devicePath(s(device), '/v1/port-grants')),
  putPortGrant: (device: unknown, req: PutPortGrantRequest) =>
    r('PUT', devicePath(s(device), '/v1/port-grants'), {
      port: Number(req?.port),
      user_id: s(req?.user_id),
    }),
  removePortGrant: (device: unknown, port: unknown, user: unknown) =>
    r(
      'DELETE',
      devicePath(s(device), `/v1/port-grants/${Number(port)}/${enc(user)}`),
    ),
  // Has the server show a page of that device under its own address (decision 0168); null for one it cannot.
  openPreview: (device: unknown, url: unknown): Route | null => {
    if (!isLocalUrl(s(url))) return null;
    const u = new URL(s(url));
    if (u.protocol !== 'http:') return null;
    return r('POST', '/v1/account/server/previews', {
      device_id: s(device),
      port: portOf(u.href),
      path: u.pathname + u.search + u.hash,
    });
  },
  addWorkdir: (path: string) => r('POST', '/v1/workdirs', { path }),
  addWorkdirAt: (device: unknown, path: unknown) =>
    r('POST', devicePath(s(device), '/v1/workdirs'), { path: s(path) }),
  folders: (device: unknown, path: unknown) =>
    r(
      'GET',
      devicePath(
        s(device),
        `/v1/folders${s(path) ? `?path=${enc(path)}` : ''}`,
      ),
    ),
  chatRoot: (device: unknown) =>
    r('GET', devicePath(s(device), '/v1/chat-root')),
  // '' path goes back to the default.
  setChatRoot: (device: unknown, path: unknown) =>
    r('PUT', devicePath(s(device), '/v1/chat-root'), { path: s(path) }),
  worktreeRoot: (device: unknown) =>
    r('GET', devicePath(s(device), '/v1/worktree-root')),
  // '' path goes back to the default.
  setWorktreeRoot: (device: unknown, path: unknown) =>
    r('PUT', devicePath(s(device), '/v1/worktree-root'), { path: s(path) }),
  worktreeOptions: (device: unknown, workdir: unknown) =>
    r(
      'GET',
      devicePath(s(device), `/v1/worktree-options?workdir=${enc(workdir)}`),
    ),
  worktreeBranches: (
    device: unknown,
    workdir: unknown,
    q: unknown,
    sort: unknown,
  ) =>
    r(
      'GET',
      devicePath(
        s(device),
        `/v1/worktree-branches?workdir=${enc(workdir)}&q=${enc(q)}&sort=${enc(sort)}`,
      ),
    ),
  removeWorkdir: (device: unknown, path: unknown) =>
    r('DELETE', devicePath(s(device), '/v1/workdirs'), { path: s(path) }),
  deviceSettings: (device: unknown) =>
    r('GET', devicePath(s(device), '/v1/device-settings')),
  setDeviceSettings: (device: unknown, change: DeviceSettings) =>
    r(
      'PUT',
      devicePath(s(device), '/v1/device-settings'),
      settingsChange(change),
    ),
  // Tries the proxy of an agent's own account; a provider is tested with testProvider.
  testProxy: (device: unknown, req: ProxyTestRequest) =>
    r('POST', devicePath(s(device), '/v1/proxy-test'), {
      source: s(req?.source),
      proxy: proxyOf(req?.proxy),
    }),
  update: (device: unknown) => r('GET', devicePath(s(device), '/v1/update')),
  // download is the user's word that it may cost data, which only the phone's own app asks for.
  checkUpdate: (device: unknown, download = false) =>
    r(
      'POST',
      devicePath(s(device), '/v1/update/check'),
      download ? { download } : undefined,
    ),
  installUpdate: (device: unknown) =>
    r('POST', devicePath(s(device), '/v1/update/install')),
  projects: (device: unknown) =>
    r('GET', devicePath(s(device), '/v1/projects')),
  // What the user set for projects on all devices; from is one that said it has news, for a phone to ask first.
  projectMarks: (device: unknown, from = '') =>
    r(
      'GET',
      devicePath(
        s(device),
        `/v1/project-marks${from ? `?from=${enc(from)}` : ''}`,
      ),
    ),
  muteProjects: (device: unknown, req: MuteProjectsRequest) =>
    r('PUT', devicePath(s(device), '/v1/project-marks'), {
      projects: Array.isArray(req?.projects) ? req.projects.map(s) : [],
      muted: req?.muted === true,
    }),
  updateProject: (device: unknown, req: UpdateProjectRequest) =>
    r('PUT', devicePath(s(device), '/v1/projects'), {
      path: s(req?.path),
      name: s(req?.name),
      ...(req?.name_was !== undefined ? { name_was: s(req.name_was) } : {}),
      init_script: s(req?.init_script),
      ...(req?.agent_startup_env !== undefined
        ? { agent_startup_env: req.agent_startup_env }
        : {}),
      ...(req?.group ? { group: req.group } : {}),
      ...(req?.default_branch !== undefined
        ? { default_branch: s(req.default_branch) }
        : {}),
    }),
  addRepos: (device: unknown, req: AddReposRequest) =>
    r('POST', devicePath(s(device), '/v1/project-repos'), req),
  removeRepo: (device: unknown, req: RemoveRepoRequest) =>
    r('DELETE', devicePath(s(device), '/v1/project-repos'), {
      path: s(req?.path),
      name: s(req?.name),
    }),
  projectRules: (device: unknown, path: unknown) =>
    r('GET', devicePath(s(device), `/v1/project-rules?path=${enc(path)}`)),
  saveProjectRules: (device: unknown, req: SaveRulesRequest) =>
    r('PUT', devicePath(s(device), '/v1/project-rules'), {
      path: s(req?.path),
      file: s(req?.file),
      text: s(req?.text),
      version: s(req?.version),
      ...(req?.clear === true ? { clear: true } : {}),
    }),
  deviceAgentEnv: (device: unknown) =>
    r('GET', devicePath(s(device), '/v1/agent-env')),
  setDeviceAgentEnv: (device: unknown, req: DeviceAgentEnv) =>
    r('PUT', devicePath(s(device), '/v1/agent-env'), req),
  testAgentEnv: (device: unknown, req: TestAgentEnvRequest) =>
    r('POST', devicePath(s(device), '/v1/agent-env/test'), req),
  providers: (device: unknown) =>
    r('GET', devicePath(s(device), '/v1/providers')),
  // Each goes through a device, this one when device is ''; a new provider's home is the device it goes through.
  createProvider: (device: unknown, req: SaveProviderRequest) =>
    r('POST', devicePath(s(device), '/v1/providers'), req),
  updateProvider: (device: unknown, id: unknown, req: SaveProviderRequest) =>
    r('PUT', devicePath(s(device), provider(id)), req),
  deleteProvider: (device: unknown, id: unknown, revision: unknown) =>
    r(
      'DELETE',
      `${devicePath(s(device), provider(id))}?revision=${Math.trunc(Number(revision) || 0)}`,
    ),
  setProviderRoute: (
    device: unknown,
    id: unknown,
    route: ProviderDeviceRoute,
  ) => r('PUT', devicePath(s(device), `${provider(id)}/route`), route),
  listProviderModels: (device: unknown, req: ProbeProviderRequest) =>
    r('POST', devicePath(s(device), '/v1/providers/models'), req),
  testProvider: (device: unknown, req: ProbeProviderRequest) =>
    r('POST', devicePath(s(device), '/v1/providers/test'), req),
  envVars: (device: unknown) => r('GET', devicePath(s(device), '/v1/env-vars')),
  // Values are typed in on the device that keeps them, so every edit goes to this device's socket (decision 0180).
  createEnvVar: (req: SaveEnvVarRequest) => r('POST', '/v1/env-vars', req),
  updateEnvVar: (id: unknown, req: SaveEnvVarRequest) =>
    r('PUT', `/v1/env-vars/${enc(id)}`, req),
  replaceEnvVar: (id: unknown, req: SaveEnvVarRequest) =>
    r('POST', `/v1/env-vars/${enc(id)}/replace`, req),
  deleteEnvVar: (id: unknown, revision: unknown) =>
    r(
      'DELETE',
      `/v1/env-vars/${enc(id)}?revision=${Math.trunc(Number(revision) || 0)}`,
    ),
  envVarsSole: () => r('GET', '/v1/env-vars-sole'),
  memoryScopes: (device: unknown) =>
    r('GET', devicePath(s(device), '/v1/memory-scopes')),
  // Which devices share memories decides where the text goes, so it is settled on this device's socket only.
  setMemoryDevices: (req: SetMemoryDevicesRequest) =>
    r('PUT', '/v1/memory-scopes', req),
  memoryPlan: (device: unknown) =>
    r('GET', devicePath(s(device), '/v1/memory-plan')),
  // That lets text go to other devices, so it is said on this device's socket too.
  shareMemories: () => r('POST', '/v1/memory-plan', {}),
  joinMemoryScope: (scope: unknown) =>
    r('POST', '/v1/memory-scopes/join', { scope: s(scope) }),
  // With deleted, those that can still be brought back.
  memories: (device: unknown, scope: unknown, deleted: unknown) =>
    r(
      'GET',
      devicePath(
        s(device),
        `/v1/memories?scope=${enc(scope)}${deleted ? '&deleted=1' : ''}`,
      ),
    ),
  saveMemory: (device: unknown, req: SaveMemoryRequest) =>
    r('POST', devicePath(s(device), '/v1/memories'), req),
  deleteMemory: (device: unknown, id: unknown) =>
    r('DELETE', devicePath(s(device), memory(id))),
  memoryVersions: (device: unknown, id: unknown) =>
    r('GET', devicePath(s(device), memory(id, '/versions'))),
  restoreMemory: (device: unknown, id: unknown, version: unknown) =>
    r('POST', devicePath(s(device), memory(id, '/restore')), {
      version: s(version),
    }),
  // Settles a conflict in favour of what the memory says now.
  keepMemory: (device: unknown, id: unknown) =>
    r('POST', devicePath(s(device), memory(id, '/keep'))),
  undoMemory: (device: unknown, id: unknown, version: unknown, task: unknown) =>
    r('POST', devicePath(s(device), memory(id, '/undo')), {
      version: s(version),
      task_id: s(task),
    }),
  legacyMemories: (device: unknown) =>
    r('GET', devicePath(s(device), '/v1/legacy-memories')),
  importMemories: (device: unknown, req: ImportMemoriesRequest) =>
    r('POST', devicePath(s(device), '/v1/legacy-memories'), req),
  extensions: (device: unknown) => r('GET', ext(device, '')),
  scanExtensions: (device: unknown) => r('GET', ext(device, '/scan')),
  importExtensions: (device: unknown, list: unknown) =>
    r('POST', ext(device, '/import'), { ids: ids(list) }),
  importExtensionsFromDevice: (device: unknown, from: unknown, list: unknown) =>
    r('POST', ext(device, '/import-from-device'), {
      device_id: s(from),
      ids: ids(list),
    }),
  setExtensionEnabled: (device: unknown, id: unknown, agents: unknown) =>
    r('PATCH', ext(device, `/${enc(id)}`), {
      enabled_agents: Array.isArray(agents)
        ? agents.filter((a) => a === 'claude-code' || a === 'agy')
        : [],
    }),
  removeExtension: (device: unknown, id: unknown) =>
    r('DELETE', ext(device, `/${enc(id)}`)),
  readDirs: (device: unknown) =>
    r('GET', devicePath(s(device), '/v1/read-dirs')),
  removeReadDir: (device: unknown, dir: unknown) =>
    r('DELETE', devicePath(s(device), `/v1/read-dirs?path=${enc(dir)}`)),
  createTask: (device: unknown, req: CreateTaskRequest) =>
    r('POST', devicePath(s(device), '/v1/tasks'), req),
  send: (device: unknown, id: unknown, req: SendMessageRequest) =>
    r('POST', `${taskPath(device, id)}/messages`, req),
  // Uploads go to task id, or to staging when id is ''.
  attachmentUpload: (device: unknown, id: unknown) =>
    s(id)
      ? `${taskPath(device, id)}/attachments`
      : devicePath(s(device), '/v1/attachments'),
  readAttachment: (device: unknown, id: unknown, aid: unknown) =>
    r('GET', `${taskPath(device, id)}/attachments/${enc(aid)}`),
  respond: (
    device: unknown,
    id: unknown,
    rid: unknown,
    req: PermissionDecisionRequest,
  ) => r('POST', `${taskPath(device, id)}/permissions/${enc(rid)}`, req),
  interrupt: (device: unknown, id: unknown) =>
    r('POST', `${taskPath(device, id)}/interrupt`),
  editQueued: (device: unknown, id: unknown, qid: unknown, text: unknown) =>
    r('PUT', queued(device, id, qid), { text }),
  withdrawQueued: (device: unknown, id: unknown, qid: unknown) =>
    r('DELETE', queued(device, id, qid)),
  steerQueued: (device: unknown, id: unknown, qid: unknown) =>
    r('POST', `${queued(device, id, qid)}/steer`),
  resumeQueue: (device: unknown, id: unknown) =>
    r('POST', `${taskPath(device, id)}/queue/resume`),
  stepAction: (
    device: unknown,
    id: unknown,
    toolUseId: unknown,
    action: unknown,
  ) =>
    r(
      'POST',
      `${taskPath(device, id)}/steps/${enc(toolUseId)}/${action === 'background' ? 'background' : 'stop'}`,
    ),
  // cut is the id of what the user saw; a task somebody else had go on meanwhile comes back as it is.
  continueTask: (device: unknown, id: unknown, cut: unknown) =>
    r('POST', `${taskPath(device, id)}/continue`, { cut_off_id: s(cut) }),
  continueLater: (device: unknown, id: unknown, cut: unknown) =>
    r('POST', `${taskPath(device, id)}/continue/later`, { cut_off_id: s(cut) }),
  retryInitScript: (device: unknown, id: unknown) =>
    r('POST', `${taskPath(device, id)}/init-script/retry`),
  stepOutput: (device: unknown, id: unknown, toolUseId: unknown) =>
    r('GET', `${taskPath(device, id)}/steps/${enc(toolUseId)}/output`),
  listFiles: (device: unknown, id: unknown, rel: unknown) =>
    r('GET', `${taskPath(device, id)}/files?path=${enc(rel)}`),
  readFile: (device: unknown, id: unknown, rel: unknown) =>
    r('GET', `${taskPath(device, id)}/files/content?path=${enc(rel)}`),
  contextUsage: (device: unknown, id: unknown) =>
    r('GET', `${taskPath(device, id)}/context`),
  forkOptions: (device: unknown, id: unknown) =>
    r('GET', `${taskPath(device, id)}/fork-options`),
  fork: (device: unknown, id: unknown, req: ForkTaskRequest) =>
    r('POST', `${taskPath(device, id)}/fork`, req),
  rewindOptions: (device: unknown, id: unknown, seq: unknown) =>
    r('GET', `${taskPath(device, id)}/rewind-options?at_seq=${enc(seq)}`),
  rewind: (device: unknown, id: unknown, req: RewindRequest) =>
    r('POST', `${taskPath(device, id)}/rewind`, {
      at_seq: Number(req.at_seq),
      conversation: !!req.conversation,
      code: !!req.code,
    }),
  sideQuestions: (device: unknown, id: unknown) =>
    r('GET', `${taskPath(device, id)}/side-questions`),
  askSide: (device: unknown, id: unknown, question: unknown) =>
    r('POST', `${taskPath(device, id)}/side-questions`, {
      question: s(question),
    }),
  setPermissionMode: (device: unknown, id: unknown, mode: PermissionMode) =>
    r('PUT', `${taskPath(device, id)}/permission_mode`, {
      permission_mode: mode,
    }),
  setPlanMode: (device: unknown, id: unknown, plan: unknown) =>
    r('POST', `${taskPath(device, id)}/plan`, { plan: plan === true }),
  todos: (device: unknown, words?: unknown, done?: number) =>
    r(
      'GET',
      devicePath(
        s(device),
        `/v1/todos?q=${enc(words)}${done ? `&done=${done}` : ''}&ended=1`,
      ),
    ),
  droppedTodos: (device: unknown) =>
    r('GET', devicePath(s(device), '/v1/todos?dropped=1')),
  addTodo: (device: unknown, req: TodoChange) =>
    r('POST', devicePath(s(device), '/v1/todos'), req),
  changeTodo: (device: unknown, id: unknown, req: TodoChange) =>
    r('PATCH', todo(device, id), req),
  deleteTodo: (device: unknown, id: unknown) => r('DELETE', todo(device, id)),
  todoBack: (device: unknown, id: unknown, text: unknown) =>
    r('POST', todo(device, id, '/back'), { text: s(text) }),
  // version is the one the user looked at.
  startTodo: (device: unknown, id: unknown, version?: number) =>
    r('POST', todo(device, id, '/start'), version ? { version } : undefined),
  handTodo: (device: unknown, id: unknown, req: TodoHand) =>
    r('POST', todo(device, id, '/hand'), req),
  // Its place among what waits for room, or out of the line (decision 0270).
  moveTodo: (device: unknown, id: unknown, req: MoveTodoRequest) =>
    r('POST', todo(device, id, '/queue'), req),
  todoTalk: (device: unknown, id: unknown) =>
    r('GET', todo(device, id, '/talk')),
  askTodo: (device: unknown, id: unknown, text: unknown) =>
    r('POST', todo(device, id, '/talk'), { text: s(text) }),
  // What the device keeps of works; archived has those that are put away as well (decision 0296).
  works: (device: unknown, archived?: unknown) =>
    r(
      'GET',
      devicePath(
        s(device),
        `/v1/works${archived === true ? '?archived=1' : ''}`,
      ),
    ),
  changeWork: (device: unknown, id: unknown, req: ChangeWorkRequest) =>
    r('PATCH', work(device, id), req),
  endWork: (device: unknown, id: unknown, version: unknown) =>
    r('POST', work(device, id, '/end'), { version: Number(version) }),
  // Without confirm it only says what would become of each folder.
  archiveWork: (
    device: unknown,
    id: unknown,
    version: unknown,
    confirm?: unknown,
  ) =>
    r('POST', work(device, id, '/archive'), {
      version: Number(version),
      ...(confirm === true ? { confirm: true } : {}),
    }),
  // Stops a task that stands still half way with a folder others wait for, and lets those go first.
  letOthers: (device: unknown, id: unknown) =>
    r('POST', `${taskPath(device, id)}/let-others`),
  capabilities: (device: unknown) =>
    r('GET', devicePath(s(device), '/v1/capabilities')),
  categories: (device: unknown) =>
    r('GET', devicePath(s(device), '/v1/categories')),
  makeCategory: (device: unknown, req: CategoryChange) =>
    r('POST', devicePath(s(device), '/v1/categories'), req),
  updateCategory: (device: unknown, id: unknown, req: CategoryChange) =>
    r('PUT', category(device, id), req),
  undoCategory: (device: unknown, id: unknown) =>
    r('POST', category(device, id, '/undo')),
  startBoss: (device: unknown, id: unknown, req: StartBossRequest) =>
    r('POST', category(device, id, '/boss'), req),
  startBossChat: (device: unknown, id: unknown) =>
    r('POST', category(device, id, '/chats')),
  // Whether what waits for room begins by itself; on also ends what had stopped it.
  setQueue: (device: unknown, id: unknown, on: unknown) =>
    r('POST', category(device, id, '/queue'), { on: on === true }),
  // match shows how it would be if the same changes in other commits counted as merged.
  // It does not wait for the folders. since is what the last answer said, to go on from there.
  cleanable: (device: unknown, id: unknown, match?: unknown, since?: unknown) =>
    r(
      'GET',
      category(
        device,
        id,
        `/cleanup?live=1${match === true ? '&match=1' : ''}${Number.isSafeInteger(since) ? `&since=${since}` : ''}`,
      ),
    ),
  cleanTasks: (device: unknown, id: unknown, tasks: CleanPick[]) =>
    r('POST', category(device, id, '/cleanup'), { tasks }),
  // It answers at once with a job, which goes on by itself; an older device answers when all are cleaned.
  cleanLater: (device: unknown, id: unknown, tasks: CleanPick[]) =>
    r('POST', category(device, id, '/cleanup'), { tasks, background: true }),
  cleanJob: (device: unknown, id: unknown) =>
    r('GET', category(device, id, '/cleanup?job=1')),
  stopCleaning: (device: unknown, id: unknown) =>
    r('POST', category(device, id, '/cleanup'), { tasks: [], stop: true }),
  restoreCleaned: (device: unknown, id: unknown, record: unknown) =>
    r('POST', category(device, id, `/cleanup/${enc(record)}/restore`)),
  setTitle: (device: unknown, id: unknown, title: unknown) =>
    r('PUT', `${taskPath(device, id)}/title`, { title }),
  setModel: (device: unknown, id: unknown, model: unknown) =>
    r('PUT', `${taskPath(device, id)}/model`, { model: s(model) }),
  setEffort: (device: unknown, id: unknown, effort: unknown) =>
    r('PUT', `${taskPath(device, id)}/effort`, { effort: s(effort) }),
  // The app asks before archiving a chat, so it always confirms deleting the chat's folder.
  setArchived: (
    device: unknown,
    id: unknown,
    archived: unknown,
    deleteWorktree?: unknown,
  ) =>
    archived === true
      ? r('POST', `${taskPath(device, id)}/archive`, {
          delete_chat_folder: true,
          ...(deleteWorktree === true ? { delete_worktree: true } : {}),
        })
      : r('POST', `${taskPath(device, id)}/unarchive`),
  task: (device: unknown, id: unknown) => r('GET', taskPath(device, id)),
  setAgent: (device: unknown, id: unknown, req: SetTaskAgentRequest) =>
    r('PUT', `${taskPath(device, id)}/agent`, req),
  setProvider: (
    device: unknown,
    id: unknown,
    provider_id: unknown,
    model: unknown,
  ) =>
    r('PUT', `${taskPath(device, id)}/provider`, {
      provider_id: s(provider_id),
      model: s(model),
    }),
  taskGit: (device: unknown, id: unknown) =>
    r('GET', `${taskPath(device, id)}/git`),
  worktreeStatus: (device: unknown, id: unknown) =>
    r('GET', `${taskPath(device, id)}/worktree-status`),
  setPinned: (device: unknown, id: unknown, pinned: unknown) =>
    r('PUT', `${taskPath(device, id)}/pinned`, { pinned: pinned === true }),
  setSeen: (device: unknown, id: unknown, req?: SetSeenRequest) =>
    r('PUT', `${taskPath(device, id)}/seen`, {
      ...(req?.seen_at ? { seen_at: s(req.seen_at) } : {}),
      ...(req?.opened_at ? { opened_at: s(req.opened_at) } : {}),
      ...(req?.read_to ? { read_to: s(req.read_to) } : {}),
      ...(req?.shown?.length ? { shown: req.shown.map(Number) } : {}),
    }),
  deleteTask: (device: unknown, id: unknown, opt?: DeleteOptions) => {
    const params = new URLSearchParams();
    if (opt?.worktree === true) params.set('delete_worktree', '1');
    if (opt?.keepDirty === true) params.set('keep_dirty', '1');
    if (opt?.stopBackground === true) params.set('stop_background', '1');
    const q = params.toString();
    return r('DELETE', taskPath(device, id) + (q ? `?${q}` : ''));
  },
  commands: (device: unknown, agent: unknown, workdir: unknown) =>
    r(
      'GET',
      devicePath(
        s(device),
        `/v1/commands?${new URLSearchParams({ agent: s(agent), workdir: s(workdir) })}`,
      ),
    ),
  search: (device: unknown, q: unknown, workdirs?: unknown) => {
    const params = new URLSearchParams({ q: s(q) });
    for (const dir of ids(workdirs)) params.append('workdir', dir);
    return r('GET', devicePath(s(device), `/v1/tasks/search?${params}`));
  },
  terminal: (device: unknown, id: unknown) =>
    `${taskPath(device, id)}/terminal`,
  closeTerminal: (device: unknown, id: unknown) =>
    r('POST', `${taskPath(device, id)}/terminal/close`),
  events: (device: string) => devicePath(device, '/v1/events'),
  taskEvents: (device: unknown, id: unknown, since: number, limit: number) =>
    r('GET', `${taskPath(device, id)}/events?since=${since}&limit=${limit}`),
  // The latest page, before 0, comes with what still holds from before it.
  taskEventsBefore: (
    device: unknown,
    id: unknown,
    before: number,
    limit: number,
  ) =>
    r(
      'GET',
      `${taskPath(device, id)}/events?before=${before}&limit=${limit}${before ? '' : '&carry=1'}`,
    ),
  deviceInfo: (device: unknown) => r('GET', devicePath(s(device), '/v1/info')),
  installAgent: (device: unknown, kind: unknown) =>
    r('POST', devicePath(s(device), `/v1/agents/${enc(kind)}/install`)),
  installState: (device: unknown, kind: unknown) =>
    r('GET', devicePath(s(device), `/v1/agents/${enc(kind)}/install`)),
  agentLogin: (device: unknown, kind: unknown) =>
    devicePath(s(device), `/v1/agents/${enc(kind)}/login`),
};
