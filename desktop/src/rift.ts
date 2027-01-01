import type {
  AttachmentData,
  UploadedAttachment,
} from '../../shared/attachments';
import type { Reply } from './riftd';
import type { DeviceNotice } from './hub';
import type { Connection } from './stream';
import type { DeleteOptions, PortPage } from '../../shared/routes';
import type { PanelCommand } from './panels/command';
import type { ServiceState } from './service';
import type { AppUpdate } from './updater';
import type { TerminalEvent } from '../../shared/terminal';
import type {
  AddReposRequest,
  AgentInstallState,
  AgentKind,
  ArchiveWorkResponse,
  AttachmentRef,
  BranchSort,
  ChangeWorkRequest,
  ChatRoot,
  ContextUsage,
  CreateTaskRequest,
  DeleteTaskResponse,
  Device,
  DeviceAgentEnv,
  DeviceSettings,
  DeviceTools,
  DirListing,
  EnvVarView,
  EnvVarsSole,
  EnvVarsView,
  Extension,
  ExtensionsResponse,
  FileContent,
  FolderList,
  ForkOptions,
  ForkTaskRequest,
  ImportMemoriesRequest,
  ImportMemoriesResponse,
  Info,
  LegacyProject,
  LocalAccount,
  LocalLoginRequest,
  LocalSettings,
  Memory,
  MemoryPlan,
  MemoryScopeView,
  MemoryVersion,
  PermissionDecisionRequest,
  PermissionDecisionResponse,
  PermissionMode,
  PortGrants,
  PortMap,
  ProbeProviderRequest,
  SetTaskAgentRequest,
  Project,
  ProviderDeviceRoute,
  ProviderModelsResponse,
  ProviderTestResult,
  ProviderView,
  ProvidersView,
  ProxyTestRequest,
  ProxyTestResult,
  PutPortGrantRequest,
  ReadDirs,
  ProjectRules,
  RemoveRepoRequest,
  RewindOptions,
  RewindRequest,
  SaveEnvVarRequest,
  SaveMemoryRequest,
  SaveProviderRequest,
  SaveRulesRequest,
  ScanExtensionsResponse,
  SendMessageRequest,
  SetMemoryDevicesRequest,
  SetMemoryDevicesResponse,
  SetSeenRequest,
  SideQuestion,
  SlashCommand,
  StepOutput,
  Task,
  TaskGit,
  TaskSearchHit,
  TestAgentEnvRequest,
  TestAgentEnvResponse,
  UpdateBusy,
  UpdateProjectRequest,
  UpdateStatus,
  WorktreeBranches,
  WorktreeOptions,
  WorktreeRoot,
  WorktreeStatus,
  Category,
  CategoryChange,
  MuteProjectsRequest,
  ProjectMarkView,
  CleanJobReply,
  CleanList,
  CleanPick,
  CleanResponse,
  StartBossRequest,
  Todo,
  TodoChange,
  TodoHand,
  TodoList,
  TodoTalk,
  BossHands,
  MoveTodoRequest,
  Work,
  WorkList,
} from '../../shared/types';

export type { Connection, DeviceNotice, Reply, ServiceState, TerminalEvent };

// The only door from the renderer to riftd; implemented in preload.ts over IPC.
export type Rift = {
  // The web app has no device of its own: no local riftd, workdir picker, Finder or providers (decision 0077).
  platform: 'desktop' | 'web';
  // Resolves once this device's background service is registered and answering, or has failed.
  service(): Promise<ServiceState>;
  retryService(): Promise<ServiceState>;
  // Tells the startup page what the service is doing right now, then each change; returns an unsubscribe.
  onService(cb: (s: ServiceState) => void): () => void;
  // Opens riftd.log in the system's viewer; nothing on the web.
  openLog(): Promise<void>;
  info(): Promise<Reply<Info>>;
  account(): Promise<Reply<LocalAccount>>;
  // A 409 whose data has switch_from asks the user to confirm switching accounts, then retry with confirm_switch.
  login(req: LocalLoginRequest): Promise<Reply<LocalAccount>>;
  logout(): Promise<Reply<unknown>>;
  // What this computer keeps from being used without an account, and adding it to the one logged in (decision 0187).
  localSettings(): Promise<Reply<LocalSettings>>;
  importLocalSettings(): Promise<Reply<LocalSettings>>;
  setTryDirect(tryDirect: boolean): Promise<Reply<LocalAccount>>;
  // Account routes on rift-server via riftd, e.g. ('GET', 'devices'); main refuses anything off its allowlist.
  server<T>(
    method: 'GET' | 'PUT' | 'POST' | 'PATCH' | 'DELETE',
    rest: string,
    body?: unknown,
  ): Promise<Reply<T>>;
  devices(): Promise<Reply<Device[]>>;
  copy(text: string): Promise<void>;
  // Windows holding one task's right-hand panels; absent on the web.
  panelWindows?: {
    // Opens the task's window, or brings it to the front, and has it carry out the command.
    show(taskKey: string, cmd: PanelCommand | null): Promise<void>;
    close(taskKey: string): Promise<void>;
    // In such a window: shows a conversation in the main one.
    // quote has a message there be about a task as well, by its id.
    openTask(taskKey: string, quote?: string): Promise<void>;
    // Tells which tasks have one, now and on every change; returns an unsubscribe.
    onOpen(cb: (taskKeys: string[]) => void): () => void;
    // In such a window: what it should open, starting with what was asked for before it was ready.
    onCommand(taskKey: string, cb: (cmd: PanelCommand) => void): () => void;
  };
  // Scales the whole window; absent on the web, where the browser does that.
  setZoom?: (factor: number) => void;
  // The desktop app's own version, for the About page.
  appVersion(): Promise<string>;
  // Opens an http or https address in the default browser; other addresses are ignored.
  openExternal(url: string): Promise<void>;
  // Makes a port of another device reachable on this computer (decision 0167).
  openPort(
    device: string,
    port: number,
    page?: PortPage,
  ): Promise<Reply<PortMap>>;
  // The ports of other devices reachable on this computer now.
  portMaps(): Promise<Reply<PortMap[]>>;
  closePort(id: string): Promise<Reply<unknown>>;
  // Pages of a device opened to people it is shared with (decision 0169).
  portGrants(device: string): Promise<Reply<PortGrants>>;
  putPortGrant(
    device: string,
    req: PutPortGrantRequest,
  ): Promise<Reply<PortGrants>>;
  removePortGrant(
    device: string,
    port: number,
    user: string,
  ): Promise<Reply<PortGrants>>;
  // Web only: opens a page of a device in a new tab, through the server (decision 0168); gives back why it could not.
  openPreview?(device: string, url: string): Promise<string | null>;
  addWorkdir(): Promise<Reply<string[]> | null>;
  // Adds a project on another device of the owner, picked with folders (decision 0105).
  addWorkdirAt(device: string, path: string): Promise<Reply<string[]>>;
  // The folders inside path on that device; '' path starts at its home folder.
  folders(device: string, path: string): Promise<Reply<FolderList>>;
  // Takes a directory off that device's allowlist ('' is this device); its files stay.
  removeWorkdir(device: string, path: string): Promise<Reply<string[]>>;
  // Where that device makes new chat folders ('' is this device).
  chatRoot(device: string): Promise<Reply<ChatRoot>>;
  // Picks this device's folder in a system dialog; resolves null when it is cancelled.
  pickChatRoot(): Promise<Reply<ChatRoot> | null>;
  // A folder picked on that device with folders(); '' goes back to the default.
  setChatRoot(device: string, path: string): Promise<Reply<ChatRoot>>;
  // Where that device makes new git worktrees ('' is this device).
  worktreeRoot(device: string): Promise<Reply<WorktreeRoot>>;
  // Picks this device's folder in a system dialog; resolves null when it is cancelled.
  pickWorktreeRoot(): Promise<Reply<WorktreeRoot> | null>;
  // A folder picked on that device with folders(); '' goes back to the default.
  setWorktreeRoot(device: string, path: string): Promise<Reply<WorktreeRoot>>;
  // Whether a new task in that project can get its own worktree, and from which branches.
  worktreeOptions(
    device: string,
    workdir: string,
  ): Promise<Reply<WorktreeOptions>>;
  // The branches there that match a search, in the project or in every repository of the project group.
  worktreeBranches(
    device: string,
    workdir: string,
    q: string,
    sort: BranchSort,
  ): Promise<Reply<WorktreeBranches>>;
  // That device's own settings; a change sends only the fields it changes (decision 0116).
  deviceSettings(device: string): Promise<Reply<DeviceSettings>>;
  // testProxy tries the proxy of an agent's own account on that device, without its sign-in.
  testProxy(
    device: string,
    req: ProxyTestRequest,
  ): Promise<Reply<ProxyTestResult>>;
  setDeviceSettings(
    device: string,
    change: DeviceSettings,
  ): Promise<Reply<DeviceSettings>>;
  // This app's own updates; installing first answers with what it would cut off unless forced, and ends the app.
  appUpdate(): Promise<AppUpdate>;
  checkAppUpdate(): Promise<AppUpdate>;
  installAppUpdate(
    force: boolean,
  ): Promise<{ busy?: UpdateBusy; error?: string }>;
  onAppUpdate(cb: (s: AppUpdate) => void): () => void;
  // What that device knows of a newer riftd; checking and installing answer with how it stands then.
  update(device: string): Promise<Reply<UpdateStatus>>;
  checkUpdate(device: string): Promise<Reply<UpdateStatus>>;
  installUpdate(device: string): Promise<Reply<UpdateStatus>>;
  projects(device: string): Promise<Reply<Project[]>>;
  updateProject(
    device: string,
    req: UpdateProjectRequest,
  ): Promise<Reply<Project>>;
  // Downloads repositories into a project group there, making the group first when req names none (decision 0138).
  addRepos(device: string, req: AddReposRequest): Promise<Reply<Project>>;
  // Stops or forgets one that is not downloaded.
  removeRepo(device: string, req: RemoveRepoRequest): Promise<Reply<Project>>;
  // The rules at the top of a project group there (decision 0283).
  projectRules(device: string, path: string): Promise<Reply<ProjectRules>>;
  saveProjectRules(
    device: string,
    req: SaveRulesRequest,
  ): Promise<Reply<ProjectRules>>;
  deviceAgentEnv(device: string): Promise<Reply<DeviceAgentEnv>>;
  setDeviceAgentEnv(
    device: string,
    req: DeviceAgentEnv,
  ): Promise<Reply<DeviceAgentEnv>>;
  testAgentEnv(
    device: string,
    req: TestAgentEnvRequest,
  ): Promise<Reply<TestAgentEnvResponse>>;
  // Reveals a project of this device in Finder; any other path is ignored.
  showInFolder(path: string): Promise<void>;
  // Model providers as that device sees them; '' is this device.
  providers(device: string): Promise<Reply<ProvidersView>>;
  // The account's variables as that device sees them, never a value; '' is this device. Edits are this device's own.
  envVars(device: string): Promise<Reply<EnvVarsView>>;
  createEnvVar(req: SaveEnvVarRequest): Promise<Reply<EnvVarView>>;
  updateEnvVar(id: string, req: SaveEnvVarRequest): Promise<Reply<EnvVarView>>;
  replaceEnvVar(id: string, req: SaveEnvVarRequest): Promise<Reply<EnvVarView>>;
  deleteEnvVar(id: string, revision: number): Promise<Reply<unknown>>;
  envVarsSole(): Promise<Reply<EnvVarsSole>>;
  joinMemoryScope(scope: string): Promise<Reply<unknown>>;
  // Where the memories of projects go once they are shared, as that device sees it; shareMemories begins that, on this one.
  memoryPlan(device: string): Promise<Reply<MemoryPlan>>;
  shareMemories(): Promise<Reply<MemoryPlan>>;
  // What agents remember, as that device has it; '' is this device. Which devices share it is settled on this one.
  memoryScopes(device: string): Promise<Reply<MemoryScopeView[]>>;
  setMemoryDevices(
    req: SetMemoryDevicesRequest,
  ): Promise<Reply<SetMemoryDevicesResponse>>;
  memories(
    device: string,
    scope: string,
    deleted: boolean,
  ): Promise<Reply<Memory[]>>;
  saveMemory(device: string, req: SaveMemoryRequest): Promise<Reply<Memory>>;
  deleteMemory(device: string, id: string): Promise<Reply<unknown>>;
  memoryVersions(device: string, id: string): Promise<Reply<MemoryVersion[]>>;
  restoreMemory(
    device: string,
    id: string,
    version: string,
  ): Promise<Reply<Memory>>;
  keepMemory(device: string, id: string): Promise<Reply<unknown>>;
  undoMemory(
    device: string,
    id: string,
    version: string,
    task: string,
  ): Promise<Reply<unknown>>;
  legacyMemories(device: string): Promise<Reply<LegacyProject[]>>;
  importMemories(
    device: string,
    req: ImportMemoriesRequest,
  ): Promise<Reply<ImportMemoriesResponse>>;
  // A device's skill and MCP library and its switch for the agents' own; '' is this device.
  extensions(device: string): Promise<Reply<ExtensionsResponse>>;
  scanExtensions(device: string): Promise<Reply<ScanExtensionsResponse>>;
  importExtensions(
    device: string,
    ids: string[],
  ): Promise<Reply<ExtensionsResponse>>;
  // Copies entries of from's library into device's; the two devices talk to each other directly.
  importExtensionsFromDevice(
    device: string,
    from: string,
    ids: string[],
  ): Promise<Reply<ExtensionsResponse>>;
  setExtensionEnabled(
    device: string,
    id: string,
    agents: AgentKind[],
  ): Promise<Reply<Extension>>;
  removeExtension(device: string, id: string): Promise<Reply<unknown>>;
  readDirs(device: string): Promise<Reply<ReadDirs>>;
  removeReadDir(device: string, dir: string): Promise<Reply<ReadDirs>>;
  // Sets the provider up on device, which keeps the key typed in and becomes its home (decision 0199); not on the web.
  createProvider(
    device: string,
    req: SaveProviderRequest,
  ): Promise<Reply<ProviderView>>;
  // The other edits go through device ('' is this device) and carry no key on the web; on the desktop a key typed
  // in stays on this device. Probes run on that device, which sends its key straight to the provider (decision 0084).
  updateProvider(
    device: string,
    id: string,
    req: SaveProviderRequest,
  ): Promise<Reply<ProviderView>>;
  deleteProvider(
    device: string,
    id: string,
    revision: number,
  ): Promise<Reply<unknown>>;
  // An empty mode goes back to the default route for that device.
  setProviderRoute(
    device: string,
    id: string,
    route: ProviderDeviceRoute,
  ): Promise<Reply<ProviderView>>;
  listProviderModels(
    device: string,
    req: ProbeProviderRequest,
  ): Promise<Reply<ProviderModelsResponse>>;
  // A failed test is still ok: true, with ok: false inside.
  testProvider(
    device: string,
    req: ProbeProviderRequest,
  ): Promise<Reply<ProviderTestResult>>;
  // device is '' for this device, otherwise a device ID from devices().
  createTask(device: string, req: CreateTaskRequest): Promise<Reply<Task>>;
  send(
    device: string,
    id: string,
    req: SendMessageRequest,
  ): Promise<Reply<unknown>>;
  // Picks local files in the main process and uploads them to task id (or staging when id is '').
  pickAttachments(
    device: string,
    id: string,
    maxCount: number,
  ): Promise<{ uploaded: UploadedAttachment[]; errors: string[] } | null>;
  // Uploads a file picked before once more, to where the message goes now.
  uploadAgain(
    device: string,
    id: string,
    held: string,
  ): Promise<Reply<AttachmentRef>>;
  // Uploads pasted or dropped bytes to task id (or staging when id is '').
  uploadAttachment(
    device: string,
    id: string,
    file: { name: string; mime: string; data: Uint8Array },
  ): Promise<Reply<AttachmentRef>>;
  // Downloads an attachment of task id and decodes it for inline image or text preview.
  readAttachment(
    device: string,
    id: string,
    aid: string,
    name: string,
  ): Promise<Reply<AttachmentData>>;
  respond(
    device: string,
    id: string,
    rid: string,
    req: PermissionDecisionRequest,
  ): Promise<Reply<PermissionDecisionResponse>>;
  interrupt(device: string, id: string): Promise<Reply<unknown>>;
  // 409 on the queue calls means the message was already sent or withdrawn.
  editQueued(
    device: string,
    id: string,
    qid: string,
    text: string,
  ): Promise<Reply<unknown>>;
  withdrawQueued(
    device: string,
    id: string,
    qid: string,
  ): Promise<Reply<unknown>>;
  steerQueued(device: string, id: string, qid: string): Promise<Reply<unknown>>;
  resumeQueue(device: string, id: string): Promise<Reply<unknown>>;
  // stepAction stops one running step or moves it to the background, by its tool_use_id.
  stepAction(
    device: string,
    id: string,
    toolUseId: string,
    action: 'stop' | 'background',
  ): Promise<Reply<unknown>>;
  // Has a task that was cut off go on, or only no longer be brought up; cut is the id of what the user saw.
  continueTask(device: string, id: string, cut: string): Promise<Reply<Task>>;
  continueLater(device: string, id: string, cut: string): Promise<Reply<Task>>;
  retryInitScript(device: string, id: string): Promise<Reply<unknown>>;
  // stepOutput is the latest output of a background command, read through the agent.
  stepOutput(
    device: string,
    id: string,
    toolUseId: string,
  ): Promise<Reply<StepOutput>>;
  // listFiles and readFile browse the task's project read-only; rel is relative to the project root.
  listFiles(
    device: string,
    id: string,
    rel: string,
  ): Promise<Reply<DirListing>>;
  readFile(
    device: string,
    id: string,
    rel: string,
  ): Promise<Reply<FileContent>>;
  // contextUsage reads how full the conversation's context is, live while the agent runs.
  contextUsage(device: string, id: string): Promise<Reply<ContextUsage>>;
  // forkOptions says whether a fork of this task can go into a new git worktree, and why not.
  forkOptions(device: string, id: string): Promise<Reply<ForkOptions>>;
  // fork makes a new task with this task's conversation up to the turn that ended at req.at_seq.
  fork(device: string, id: string, req: ForkTaskRequest): Promise<Reply<Task>>;
  // rewindOptions says whether the task can go back to its message at seq, and which files that would put back.
  rewindOptions(
    device: string,
    id: string,
    seq: number,
  ): Promise<Reply<RewindOptions>>;
  // rewind takes the task back to its message at req.at_seq: the conversation, the files, or both.
  rewind(device: string, id: string, req: RewindRequest): Promise<Reply<Task>>;
  sideQuestions(device: string, id: string): Promise<Reply<SideQuestion[]>>;
  // askSide starts a side question; the answer arrives later in sideQuestions.
  askSide(
    device: string,
    id: string,
    question: string,
  ): Promise<Reply<SideQuestion>>;
  setPermissionMode(
    device: string,
    id: string,
    mode: PermissionMode,
  ): Promise<Reply<Task>>;
  // Plan mode: the agent writes a plan and waits for approval before changing anything.
  setPlanMode(device: string, id: string, plan: boolean): Promise<Reply<Task>>;
  setTitle(device: string, id: string, title: string): Promise<Reply<Task>>;
  // The board of a device: what is not over, and the latest done of it.
  todos(
    device: string,
    words?: string,
    done?: number,
  ): Promise<Reply<TodoList>>;
  droppedTodos(device: string): Promise<Reply<TodoList>>;
  addTodo(device: string, req: TodoChange): Promise<Reply<Todo>>;
  changeTodo(device: string, id: string, req: TodoChange): Promise<Reply<Todo>>;
  deleteTodo(device: string, id: string): Promise<Reply<unknown>>;
  // Has the task that did it go on with what is still wrong.
  // Has a new task do it at once.
  startTodo(device: string, id: string, version: number): Promise<Reply<Todo>>;
  handTodo(device: string, id: string, req: TodoHand): Promise<Reply<Todo>>;
  // Changes its place among what waits for room, takes it out of the line or puts it back.
  moveTodo(
    device: string,
    id: string,
    req: MoveTodoRequest,
  ): Promise<Reply<Todo>>;
  // Whether what waits for the boss of a category begins by itself.
  setQueue(
    device: string,
    category: string,
    on: boolean,
  ): Promise<Reply<BossHands>>;
  todoBack(device: string, id: string, text: string): Promise<Reply<Todo>>;
  todoTalk(device: string, id: string): Promise<Reply<TodoTalk[]>>;
  // Asks about it; the answer is in the talk once the board changes.
  askTodo(device: string, id: string, text: string): Promise<Reply<TodoTalk>>;
  // What the user set for projects on all of their devices, as far as this one knows (decision 0272).
  projectMarks(): Promise<Reply<ProjectMarkView[]>>;
  muteProjects(req: MuteProjectsRequest): Promise<Reply<ProjectMarkView[]>>;
  // The works a device keeps, and what can be done with them (decision 0296). Of an archive nothing is done without confirm.
  works(device: string, archived?: boolean): Promise<Reply<WorkList>>;
  changeWork(
    device: string,
    id: string,
    req: ChangeWorkRequest,
  ): Promise<Reply<Work>>;
  endWork(device: string, id: string, version: number): Promise<Reply<Work>>;
  archiveWork(
    device: string,
    id: string,
    version: number,
    confirm?: boolean,
  ): Promise<Reply<ArchiveWorkResponse>>;
  letOthers(device: string, id: string): Promise<Reply<Task>>;
  // What the user's business on a device is sorted into, each with its boss (decision 0204).
  categories(device: string): Promise<Reply<Category[]>>;
  makeCategory(device: string, req: CategoryChange): Promise<Reply<Category>>;
  updateCategory(
    device: string,
    id: string,
    req: CategoryChange,
  ): Promise<Reply<Category>>;
  // Takes the last change back.
  undoCategory(device: string, id: string): Promise<Reply<Category>>;
  // What a device has that a task may need.
  capabilities(device: string): Promise<Reply<DeviceTools>>;
  startBoss(
    device: string,
    id: string,
    req: StartBossRequest,
  ): Promise<Reply<Task>>;
  // A conversation with the boss about one thing, beside its own.
  startBossChat(device: string, id: string): Promise<Reply<Task>>;
  // What a boss's tasks on a device are done with, to clean up or bring back (decision 0222).
  // match shows how it would be if the same changes in other commits counted as merged (decision 0241).
  cleanable(
    device: string,
    id: string,
    match?: boolean,
    since?: number,
  ): Promise<Reply<CleanList>>;
  cleanTasks(
    device: string,
    id: string,
    tasks: CleanPick[],
  ): Promise<Reply<CleanResponse>>;
  // cleanLater has them cleaned one after the other, also with the window closed; cleanJob tells how far that is, and
  // stopCleaning leaves what it has not come to (decision 0289).
  cleanLater(
    device: string,
    id: string,
    tasks: CleanPick[],
  ): Promise<Reply<CleanResponse>>;
  cleanJob(device: string, id: string): Promise<Reply<CleanJobReply>>;
  stopCleaning(device: string, id: string): Promise<Reply<CleanResponse>>;
  restoreCleaned(
    device: string,
    id: string,
    record: string,
  ): Promise<Reply<Task>>;
  // Switches the model, also while the agent is running.
  setModel(device: string, id: string, model: string): Promise<Reply<Task>>;
  // '' puts the agent's default reasoning effort back.
  setEffort(device: string, id: string, effort: string): Promise<Reply<Task>>;
  // deleteWorktree also deletes a worktree task's worktree, and its branch when that is merged.
  setArchived(
    device: string,
    id: string,
    archived: boolean,
    deleteWorktree?: boolean,
  ): Promise<Reply<Task>>;
  // What deleting a worktree task's worktree would lose.
  // Has another agent go on with a task.
  setAgent(
    device: string,
    id: string,
    req: SetTaskAgentRequest,
  ): Promise<Reply<Task>>;
  // Switches a task to a model of another provider, also while it runs.
  setProvider(
    device: string,
    id: string,
    providerId: string,
    model: string,
  ): Promise<Reply<Task>>;
  taskGit(device: string, id: string): Promise<Reply<TaskGit>>;
  // Opens the folder a task on this computer works in, in the file manager.
  openTaskFolder(id: string): Promise<Reply<null>>;
  // Opens the folder a work on this computer has for one of its places.
  openWorkFolder(work: string, place: string): Promise<Reply<null>>;
  worktreeStatus(device: string, id: string): Promise<Reply<WorktreeStatus>>;
  setPinned(device: string, id: string, pinned: boolean): Promise<Reply<Task>>;
  setSeen(
    device: string,
    id: string,
    req: SetSeenRequest,
  ): Promise<Reply<Task>>;
  // Deletes a task for good; a 409 whose data has code background_running asks first (decision 0129).
  deleteTask(
    device: string,
    id: string,
    opt?: DeleteOptions,
  ): Promise<Reply<DeleteTaskResponse>>;
  // Slash commands the engine offers in workdir on that device; not ok when it cannot list them.
  commands(
    device: string,
    agent: AgentKind,
    workdir: string,
  ): Promise<Reply<SlashCommand[]>>;
  // Tasks on that device whose title or conversation contains q; workdirs narrows it to those projects.
  search(
    device: string,
    q: string,
    workdirs?: string[],
  ): Promise<Reply<TaskSearchHit[]>>;
  // openTerminal attaches the panel identified by handle to the task's terminal on its device; events go to onTerminal.
  openTerminal(
    handle: string,
    device: string,
    id: string,
    cols: number,
    rows: number,
    session: string,
  ): Promise<void>;
  terminalInput(handle: string, text: string): void;
  resizeTerminal(handle: string, cols: number, rows: number): void;
  // detachTerminal disconnects the panel; the shell keeps running.
  detachTerminal(handle: string): Promise<void>;
  // closeTerminal ends the task's terminal and everything running in it.
  closeTerminal(device: string, id: string): Promise<Reply<unknown>>;
  onTerminal(handle: string, f: (ev: TerminalEvent) => void): () => void;
  // Loads a task's latest stored page into the stream as a history notice (decision 0095).
  loadHistory(device: string, id: string): Promise<Reply<null>>;
  // Loads the stored page before a seq into the stream as an earlier notice.
  loadEarlier(device: string, id: string, before: number): Promise<Reply<null>>;
  // deviceInfo reads that device's own info, newer than the device list's copy.
  deviceInfo(device: string): Promise<Reply<Info>>;
  // installAgent starts installing the agent on that device (owner only); installState reports how it is going.
  installAgent(
    device: string,
    kind: AgentKind,
  ): Promise<Reply<AgentInstallState>>;
  installState(
    device: string,
    kind: AgentKind,
  ): Promise<Reply<AgentInstallState>>;
  // openAgentLogin attaches the panel identified by handle to the agent's login terminal on that device.
  openAgentLogin(
    handle: string,
    device: string,
    kind: AgentKind,
    cols: number,
    rows: number,
  ): Promise<void>;
  // Follow the events of these remote devices too.
  watchDevices(ids: string[]): Promise<void>;
  // Shows a system notification; clicking it comes back through onOpenTask with its key.
  notify(note: Note): Promise<void>;
  // Puts a number on the icon in the Dock; '' takes it away. Only macOS has one.
  setBadge(text: string): Promise<void>;
  // quote is a task that what is written there is to be about, picked in a window of panels.
  onOpenTask(fn: (key: string, quote?: string) => void): () => void;
  subscribe(
    onNotice: (n: DeviceNotice) => void,
    onConnection: (c: Connection) => void,
  ): () => void;
};

import type { Note } from '../../shared/notify';

declare global {
  interface Window {
    rift: Rift;
  }
}
