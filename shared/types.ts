// Mirror of internal/protocol. Field names are checked by internal/protocol/sync_test.go.

export type AgentKind = 'claude-code' | 'agy';
export type PermissionMode = 'ask' | 'auto' | 'all';
export type TaskStatus =
  | 'running'
  | 'waiting'
  | 'idle'
  | 'error'
  | 'interrupted';
export type Decision = 'allow' | 'deny';
export type ResolveReason =
  | 'user'
  | 'auto'
  | 'cancelled'
  | 'expired'
  | 'interrupt';
export type EventType =
  | 'user_message'
  | 'text_delta'
  | 'assistant_text'
  | 'tool_call'
  | 'tool_result'
  | 'permission_request'
  | 'permission_resolved'
  | 'turn_done'
  | 'status'
  | 'error'
  | 'raw'
  | 'title'
  | 'queue'
  | 'task_started'
  | 'task_finished'
  | 'init_script_start'
  | 'init_script_output'
  | 'init_script_done'
  | 'plan_mode'
  | 'model'
  | 'effort'
  | 'api_retry'
  | 'thinking_delta'
  | 'thinking'
  | 'forked'
  | 'rewound'
  | 'answer'
  | 'notice'
  | 'memory_saved'
  | 'legacy_memory'
  | 'asked'
  | 'settled'
  | 'work';
export type SendMode = 'queue' | 'steer';

export type StepStatus = 'completed' | 'failed' | 'stopped';

export type ModelInfo = {
  id: string;
  name?: string;
  description?: string;
};

export type AgentInfo = {
  kind: AgentKind;
  installed: boolean;
  version?: string;
  logged_in: boolean;
  token_expires_at?: string;
  models?: ModelInfo[];
  // Set when the login's conversations do not go to the agent's maker, or the device cannot tell (decision 0265).
  sends_to?: Recipient;
  // What the agent says of itself; without it nothing is known.
  card?: AgentCard;
};

// Recipient is who gets a conversation: a host or a cloud's name; without to it is not known.
export type Recipient = {
  to?: string;
};

// AgentAct is something an agent may ask about before it does it.
export type AgentAct =
  | 'command'
  | 'write'
  | 'write_temp'
  | 'read_outside'
  | 'web'
  | 'mcp';

// AgentCard is what an agent can do and keeps to (decision 0267). What is left out counts as cannot, does not, or is
// not known.
export type AgentCard = {
  name?: string;
  // Who gets what is said to it with its own login.
  company?: string;
  talks_only?: boolean;
  resumes?: boolean;
  across_sources?: boolean;
  handover_chars?: number;
  opens_files?: boolean;
  rule_files?: string[];
  // What it asks about first in each permission mode.
  asks?: Partial<Record<PermissionMode, AgentAct[]>>;
  keeps_keys?: boolean;
  rewinds?: boolean;
  forks?: boolean;
  efforts?: boolean;
};

// AgentRecord is the conversation an agent keeps of its own part of a task.
export type AgentRecord = {
  agent: AgentKind;
  name: string;
  provider_id?: string;
  model?: string;
  effort?: Effort;
  session_id: string;
  resumable?: boolean;
  knows?: number;
};

export type AgentSwitch = {
  from: AgentRecord;
  to: AgentRecord;
};

export type ProviderKind = 'api_anthropic' | 'local_model';

// KeyHeader is which request header carries a provider's key; '' sends both (decision 0189).
export type KeyHeader = '' | 'x_api_key' | 'authorization';

// ModelProtocol is an API a provider's address speaks (decision 0212).
export type ModelProtocol = 'anthropic' | 'openai_responses';

// Sharing is which of the account's computers and servers can use a provider; '' is one from before there was a choice
// (decision 0200).
export type Sharing = '' | 'private' | 'shared' | 'relay' | 'custom';

export type RouteMode = 'direct' | 'via' | 'off';

export type ProviderConfig = {
  id: string;
  kind: ProviderKind;
  name: string;
  base_url: string;
  models: ModelInfo[];
  key_header?: KeyHeader;
  home_device_id: string;
  // Other devices go direct too unless told otherwise; set by the server on creation (decision 0192).
  direct_default?: boolean;
  sharing?: Sharing;
  // Left out: Anthropic Messages only.
  protocols?: ModelProtocol[];
  revision: number;
  key_revision: number;
  key_cleared?: boolean;
  updated_at?: string;
};

// PUT /v1/provider-key/{id}, from one of the account's computers or servers to another (decision 0108).
export type ProviderKeyPush = {
  api_key: string;
  key_revision: number;
  base_url: string;
};

/** 每台设备（按编号）改过这条记忆几次。 */
export type MemoryClock = Record<string, number>;

/** Agent 记住的一条内容；删除后留一个空标记，离线设备上线后不会把它带回来。 */
export type Memory = {
  id: string;
  scope: string;
  title: string;
  summary: string;
  body: string;
  deleted?: boolean;
  clock: MemoryClock;
  n: number;
  by: string;
  updated_at: string;
  /** 用户在设置里写的没有任务。 */
  task_id?: string;
  task_title?: string;
  /** 这台设备上还有一份同时修改的旧版本等用户看。 */
  conflict?: boolean;
  /** 改这条记忆时要带上，只有给界面的接口才有。 */
  version?: string;
};

export type MemoryAction = 'save' | 'read' | 'search' | 'delete';

export type AgentMemoryRequest = {
  action: MemoryAction;
  id?: string;
  version?: string;
  scope?: string;
  // The project to save for, by a boss.
  project?: string;
  title?: string;
  summary?: string;
  body?: string;
  query?: string;
};

export type AgentMemoryResponse = {
  text: string;
};

export type MemoryChange = 'created' | 'updated' | 'deleted' | 'undone';

/** 对话里留下的一行：找得到是哪条记忆，不含内容。 */
export type MemoryNote = {
  id: string;
  scope: string;
  title: string;
  change: MemoryChange;
  /** 撤销时带上。 */
  version: string;
};

/** 没有 id 是新增；not_a_secret 是用户确认“这不是凭证”。 */
export type SaveMemoryRequest = {
  id?: string;
  version?: string;
  scope: string;
  title: string;
  summary: string;
  body: string;
  not_a_secret?: boolean;
};

export type MemoryVersionRequest = {
  version: string;
  /** 在哪个对话里撤销，那里会留下记录。 */
  task_id?: string;
};

/** Claude Code 自己以前记下的一条；problem 不为空时不能导入，内容是原因。 */
export type LegacyMemory = {
  file: string;
  title: string;
  summary: string;
  scope: string;
  problem?: string;
};

export type LegacyProject = {
  path: string;
  name: string;
  done: boolean;
  memories: LegacyMemory[];
};

/** files 是要导入的，其余的跳过。 */
export type ImportMemoriesRequest = {
  path: string;
  files: string[];
};

export type ImportMemoriesResponse = {
  imported: number;
  refused: LegacyMemory[];
};

export type MemoryMember = {
  device_id: string;
  key_hash: string;
  in: boolean;
  n: number;
  gone?: boolean;
  picked?: boolean;
};

// Whose a project is, and which devices may have to do with it: any of them unless limited.
export type MemoryLimit = {
  whose?: string[];
  limited?: boolean;
  devices?: string[];
};

// How a device stands to a scope; text only goes between two that say the same (decision 0277).
export type MemoryStand = {
  has?: boolean;
  sure?: boolean;
  limit: MemoryLimit;
  off?: boolean;
  was?: MemoryLimit;
  out?: Record<string, number>;
  name?: string;
  count?: number;
};

// POST /v1/memory-places, between the account's computers and servers only.
export type MemoryPlaces = {
  places: Record<string, MemoryStand>;
  begun?: boolean;
};

export type MemoryMark = {
  id: string;
  clock: MemoryClock;
  n: number;
  by: string;
  deleted?: boolean;
};

// POST /v1/memory-sync，只在同账号的电脑和服务器之间传。
export type MemorySync = {
  scope: string;
  group: string;
  members: MemoryMember[];
  agreed?: string[];
  probe?: boolean;
  compare?: boolean;
  have?: MemoryMark[];
  memories?: Memory[];
  stand?: MemoryStand;
};

export type MemorySyncReply = {
  group: string;
  members: MemoryMember[];
  want?: string[];
  memories?: Memory[];
  more?: boolean;
  unmerged?: boolean;
  count?: number;
  keeps?: boolean;
  gone?: boolean;
  stand?: MemoryStand;
  held?: boolean;
};

/** unmerged：那台设备自己已有记忆，用户同意合并前两边都不传；removing：已取消勾选，还没确认删完。 */
export type MemoryDeviceState =
  | 'self'
  | 'synced'
  | 'waiting'
  | 'unmerged'
  | 'removing'
  | 'outdated'
  | 'absent'
  | 'outside';

/** 为什么没有这个项目的记忆，或者不再收到新的（决策 0277）。 */
export type MemoryWhy =
  | 'no_project'
  | 'not_allowed'
  | 'off'
  | 'ask'
  | 'ask_there'
  | 'apart'
  | 'unseen'
  | 'old'
  | 'soon'
  | 'paused';

export type MemoryDevice = {
  device_id: string;
  state: MemoryDeviceState;
  why?: MemoryWhy;
  /** 只用于 unmerged：它有几条，合并后还会送到哪些设备。 */
  count?: number;
  others?: string[];
};

/** 一个项目的记忆，或用户的偏好；本机没有对应项目时 name、path 为空。 */
export type MemoryScopeView = {
  scope: string;
  name?: string;
  path?: string;
  count: number;
  conflicts: number;
  /** 有几条和别的标题一样，多半是几台设备各记过一次。 */
  same_titles?: number;
  shareable: boolean;
  /** 文件夹配上仓库地址之前记的，用户同意后放进这个范围；那份已经和别的设备共享。 */
  join_scope?: string;
  devices: MemoryDevice[];
  /** 放在哪几台由项目在哪决定；elsewhere 是用户其他的设备，各带原因。旧版 riftd 没有。 */
  auto?: boolean;
  /** 自动共用还没开始：只有以前手动选过的在同步。 */
  paused?: boolean;
  elsewhere?: MemoryDevice[];
  /** 归哪几位总管；limited 是它们限定了设备；were_bosses 是有设备等用户同意时，以前归谁。 */
  bosses?: string[];
  limited?: boolean;
  were_bosses?: string[];
};

/** 开始自动共用以后，每个项目的记忆会放到哪几台；why 为空的会放。 */
export type MemoryPlan = {
  begun: boolean;
  projects: MemoryPlanProject[];
};

export type MemoryPlanProject = {
  scope: string;
  name: string;
  bosses?: string[];
  limited?: boolean;
  devices: MemoryPlanDevice[];
};

/** picked：以前手动选过，开始之前也在同步。 */
export type MemoryPlanDevice = {
  device_id: string;
  count: number;
  why?: MemoryWhy;
  picked?: boolean;
};

export type JoinMemoryScopeRequest = {
  scope: string;
};

export type SetMemoryDevicesRequest = {
  scope: string;
  device_ids: string[];
  /** 从项目的记忆里移除的设备。设备会自己加进来，所以项目的 device_ids 只加不减。 */
  take_off?: string[];
  /** 还没有这个项目的记忆、以后也不放的设备；take_back 是取消这么说过的。 */
  leave_out?: string[];
  take_back?: string[];
  /** 用户看过说明后同意合并的设备，连同它们已经共享到的设备。 */
  agreed?: string[];
};

/** unmerged 不为空时什么都没改，要用户先同意合并。 */
export type SetMemoryDevicesResponse = {
  scope: MemoryScopeView;
  unmerged?: MemoryDevice[];
};

export type MemoryVersion = {
  memory: Memory;
  saved_at: string;
  conflict?: boolean;
};

// What rift-server keeps about a variable: never its value (decision 0180).
// A secret has no kind.
export type EnvVarKind = 'plain';

export type EnvVarMeta = {
  id: string;
  name: string;
  note: string;
  kind?: EnvVarKind;
  device_ids: string[];
  revision: number;
  write_id: string;
  // Device ID to the revision it last reported holding.
  held?: Record<string, number>;
  updated_at?: string;
};

export type EnvVarsResponse = {
  vars: EnvVarMeta[];
};

export type EnvVarHeld = {
  held: Record<string, number>;
};

export type EnvVarDevice = {
  device_id: string;
  key_hash: string;
};

// PUT /v1/env-var/{id}, from one device holding the value to another the user picked.
export type EnvVarPush = {
  id: string;
  name: string;
  note: string;
  kind?: EnvVarKind;
  value: string;
  devices: EnvVarDevice[];
  revision: number;
  write_id: string;
};

// An empty value on an edit keeps the one there is.
export type SaveEnvVarRequest = {
  name: string;
  note: string;
  kind?: EnvVarKind;
  value?: string;
  device_ids: string[];
  revision: number;
  // The user was told that the value of a plain variable looks like a credential.
  plain_ok?: boolean;
};

export type EnvVarState = 'ready' | 'waiting' | 'removing';

export type EnvVarDeviceState = {
  device_id: string;
  state: EnvVarState;
  needs_update?: boolean;
};

export type EnvVarView = {
  var: EnvVarMeta;
  // Whether the device answering holds the value.
  has_value: boolean;
  // There for a plain variable only.
  value?: string;
  devices: EnvVarDeviceState[];
  // Where the device answering itself recorded the value may go; an edit starts from it, never from var.device_ids.
  picked?: string[];
  // picked arrived with the value from another device and nobody has looked at it here.
  unconfirmed?: boolean;
  // The value there is not the latest.
  behind?: boolean;
};

export type EnvVarsView = {
  vars: EnvVarView[];
  synced: boolean;
  self_device_id: string;
  // Check codes by device ID, to compare with what the device says of itself.
  codes?: Record<string, string>;
};

// What an agent and an approval card see of a variable; devices are the names of those that have the value.
export type EnvVarRef = {
  name: string;
  note?: string;
  kind?: EnvVarKind;
  has_value: boolean;
  // There for a plain variable only.
  value?: string;
  // The value there is not the latest.
  behind?: boolean;
  devices?: string[];
  // The other devices a new value saved there goes to.
  sends_to?: string[];
};

// How many values no other device is known to hold: logging out here loses them.
export type EnvVarsSole = {
  count: number;
};

export type AgentEnvRequest = {
  names: string[];
};

export type AgentEnvResponse = {
  values: Record<string, string>;
  plain?: string[];
};

export type AgentSaveEnvRequest = {
  name: string;
  note?: string;
  value: string;
};

export type AgentEnvList = {
  vars: EnvVarRef[];
};

export type ProviderDeviceRoute = {
  provider_id: string;
  device_id: string;
  mode: RouteMode;
  via_device_id?: string;
  updated_at?: string;
};

export type ProvidersResponse = {
  providers: ProviderConfig[];
  routes: ProviderDeviceRoute[];
};

export type ProviderDeviceState = {
  device_id: string;
  mode: RouteMode;
  via_device_id?: string;
  explicit: boolean;
  ready: boolean;
  reason?: string;
};

export type ProviderView = {
  provider: ProviderConfig;
  has_key: boolean;
  self: ProviderDeviceState;
  devices: ProviderDeviceState[];
};

export type ProvidersView = {
  providers: ProviderView[];
  synced: boolean;
  self_device_id?: string;
};

export type SaveProviderRequest = {
  kind: ProviderKind;
  name: string;
  base_url: string;
  models: ModelInfo[];
  key_header?: KeyHeader;
  // Left out, an existing provider keeps what it has.
  sharing?: Sharing;
  protocols?: ModelProtocol[];
  api_key?: string;
  clear_key?: boolean;
  revision: number;
};

// Effort is how hard the agent thinks; '' leaves it to the agent (decision 0090).
export type Effort = 'low' | 'medium' | 'high' | 'xhigh' | 'max';

// ModelRef names one model under one quota; provider_id '' is the agent's own login (decision 0123).
export type ModelRef = {
  provider_id: string;
  model: string;
};

// AgentPrefs is one agent's account-wide model settings, synced through rift-server.
export type AgentPrefs = {
  agent: AgentKind;
  default_provider_id: string;
  // '' is the agent's own default model.
  default_model: string;
  default_effort: Effort | '';
  hidden_models: ModelRef[];
  revision: number;
  updated_at?: string;
};

export type AgentPrefsResponse = {
  prefs: AgentPrefs[];
};

export type SaveAgentPrefsRequest = {
  default_provider_id: string;
  default_model: string;
  default_effort: Effort | '';
  hidden_models: ModelRef[];
  revision: number;
};

// What this device keeps from being used without an account (decision 0187).
export type LocalSettings = {
  // Names only.
  providers: string[];
  agents: AgentKind[];
};

export type ProbeProviderRequest = {
  provider_id?: string;
  kind: ProviderKind;
  base_url: string;
  key_header?: KeyHeader;
  api_key?: string;
  // The API a test asks; left out, Anthropic Messages.
  protocol?: ModelProtocol;
  model?: string;
  // The form's own, for a provider not saved yet.
  proxy?: ProxySetting;
};

export type ProviderModelsResponse = {
  models: ModelInfo[];
  truncated?: boolean;
  unsupported?: boolean;
};

export type ProviderTestReason =
  | 'key_rejected'
  | 'model_not_found'
  | 'not_found'
  | 'rate_limited'
  | 'server_error'
  | 'unreachable'
  | 'timeout'
  | 'bad_response';

export type ProviderTestResult = {
  ok: boolean;
  latency_ms?: number;
  reason?: ProviderTestReason;
  message?: string;
};

export type Load = {
  cpu: number;
  mem_used: number;
  mem_total: number;
  disk: number;
  running_tasks: number;
};

export type ManagedBy = 'desktop' | 'script' | 'manual';

export type ServiceInfo = {
  installed: boolean;
  managed_by: ManagedBy;
};

// off: never updates itself; available: waits for the user to allow the download.
export type UpdateState =
  | 'off'
  | 'checking'
  | 'current'
  | 'available'
  | 'downloading'
  | 'ready'
  | 'waiting'
  | 'installing'
  | 'failed';

// What restarting riftd would cut off; a missing count is none.
export type UpdateBusy = {
  // Running, or waiting for the user.
  tasks?: number;
  // Still run by agents whose turn is over.
  background?: number;
  side_questions?: number;
  // Agents other devices borrow, and model requests forwarded for them.
  hosted?: number;
  relays?: number;
  installs?: number;
  clones?: number;
  terminals?: number;
};

export type UpdateStatus = {
  state: UpdateState;
  // The one running now.
  version?: string;
  // The newer release's version, and its package's size in bytes.
  latest?: string;
  size?: number;
  error?: string;
  // The downloaded package; other devices are never told it.
  file?: string;
  // What a package that is ready is waiting for; absent when nothing is.
  busy?: UpdateBusy;
};

// Where a device address comes from: its tailnet, or one of its network interfaces.
export type AddressKind = 'lan' | 'tailnet';

export type DeviceAddress = {
  kind: AddressKind;
  ip: string;
  // Only for a lan address.
  interface?: string;
};

export type Info = {
  device_id: string;
  server_url?: string;
  name: string;
  owner: string;
  platform: string;
  riftd_version: string;
  // The oldest and the latest protocol this device speaks (decision 0256).
  protocol: number;
  protocol_latest?: number;
  agents: AgentInfo[] | null;
  workdirs: string[] | null;
  load: Load;
  service: ServiceInfo;
  // This device's own addresses, tailnet ones first; absent while it has none.
  addresses?: DeviceAddress[] | null;
  // This riftd follows who may use a provider (decision 0200).
  provider_sharing?: boolean;
  // This riftd takes work from tasks on the account's other devices (decision 0208).
  // Bosses on it can be asked for help by others.
  boss_asks?: boolean;
  // Bosses on it can be told what the user said of something major that another device keeps.
  todo_asks?: boolean;
  // It cleans up what a boss's tasks are done with.
  cleans?: boolean;
  // It takes word of work that was cut off.
  cut_notes?: boolean;
  // A boss's message can be said into a turn on it, and taken back.
  steers?: boolean;
  // It keeps to which models a boss may use (decision 0268).
  model_limits?: boolean;
  // A report from another device gets to the conversation it names (decision 0259).
  tells_askers?: boolean;
  // It tells a boss on another device which projects it has for it.
  tells_projects?: boolean;
  // A boss can have a new project made on it (decision 0261).
  makes_projects?: boolean;
  // Another agent can go on with a task on it (decision 0267).
  switches_agent?: boolean;
  // It keeps what a boss gives away while there is no room (decision 0270).
  queues?: boolean;
  // Goes by what the user said of a project on their other devices (decision 0272).
  shares_projects?: boolean;
  // A boss on another device can take away what it keeps by the user's words (decision 0271).
  settles?: boolean;
  // It knows what goes when the user has the board cleared (decision 0287).
  clears_todos?: boolean;
  // Has the memories of a project where the project is, and lets a boss elsewhere look into them (decision 0277).
  shares_memories?: boolean;
  // Something on the board comes to it as it is, under the same id (decision 0278).
  moves_todos?: boolean;
  // What it keeps can be ended for something another device keeps (decision 0280).
  refers_todos?: boolean;
  // Others can have what is on its board for the asking (decision 0281).
  hands_todos?: boolean;
  // The rules of its project groups can be read and written (decision 0283).
  edits_rules?: boolean;
  // It says which tasks it was given it is still at (decision 0284).
  tells_work?: boolean;
  // One message takes the place of those its sender wrote before that were not seen yet (decision 0291).
  merges?: boolean;
  // It cleans in the background, and shows in its boss's conversation what was cleaned on another device.
  hears_cleaned?: boolean;
  // It keeps works, and lets only one task at a time change a folder of one (decision 0296).
  keeps_works?: boolean;
  hub?: boolean;
};

// One repository of a project group a task works in, and the branch its worktree started from.
export type TaskRepo = {
  name: string;
  base?: string;
};

export type CutCause = 'sleep' | 'restart' | '';

// Something other than the user cut the task's last turn off (decision 0223).
export type CutOff = {
  // Names this one, so that of several clients only the first has the task go on.
  id: string;
  cause?: CutCause;
  at: string;
  // The same for all tasks one sleep or restart cut off.
  break: string;
  // The user does not want to be reminded.
  later?: boolean;
  // It goes on as soon as the network is back.
  going?: boolean;
  // Why it could not go on when the user last wanted it to.
  failed?: string;
  held_queue?: boolean;
  noted?: boolean;
};

export type ContinueTaskRequest = {
  // The one the user looked at.
  cut_off_id: string;
};

// What a task waits for; read one that is not known here like command.
export type WaitKind = 'checks' | 'tests' | 'build' | 'command';

// What a task waits for and since when. background: its turn is over, and what is sent to it is seen at once. lets_in is
// from when on a queued message goes in, with the command left to go on in the background; without it the message waits
// for the end of the turn.
export type TaskWait = {
  kind: WaitKind;
  since: string;
  background?: boolean;
  lets_in?: string;
};

export type Task = {
  id: string;
  title: string;
  agent: AgentKind;
  workdir: string;
  permission_mode: PermissionMode;
  status: TaskStatus;
  agent_session_id: string;
  model: string;
  created_at: string;
  updated_at: string;
  last_seq: number;
  last_error: string;
  // Hidden from task lists by default (decision 0055); riftd before it omits the field.
  archived?: boolean;
  // True while the agent only plans and waits for the user to approve the plan.
  plan_mode?: boolean;
  /** Set when someone this device is shared with created the task; empty for the owner. */
  created_by?: string;
  created_by_name?: string;
  // A conversation in a folder riftd made for it, not in a project (decision 0070).
  chat?: boolean;
  /** Server device ID hosting the agent process; empty means this execution device. */
  agent_device_id?: string;
  /** Model provider ID (reserved for M5-B); empty means the agent's default login. */
  provider_id?: string;
  effort?: Effort;
  // The task and turn_done this task was forked from.
  forked_from_task_id?: string;
  forked_from_seq?: number;
  // The project a task in a riftd-made git worktree belongs to, and the worktree's branch.
  worktree_of?: string;
  branch?: string;
  // Context used when the agent's last turn ended; absent when not known.
  context_tokens?: number;
  context_max_tokens?: number;
  // When its creator pinned it to the top of task lists (decision 0130); absent when it is not pinned.
  pinned_at?: string;
  // When the user last sent something or a turn last ended (decision 0150); riftd before it omits the field.
  active_at?: string;
  // The updated_at of the task as its creator last looked at it, and when they last had it open, on whichever client
  // (decision 0191); riftd before it omits both.
  seen_at?: string;
  opened_at?: string;
  // Up to when the user has read the conversation of a boss, and how many of its answers came after that (decision 0235);
  // riftd omits both for any other task, and before it always.
  read_to?: string;
  unread?: number;
  // How many commands and sub-agents run in the background, also after a turn ended (decision 0162); riftd omits 0, and
  // riftd before it always does.
  background_running?: number;
  // Set while all the task does is wait for commands, for a minute and longer (decision 0282).
  waits?: TaskWait;
  // The bosses, by category, whose limit on models holds for it, whether they have one or not; none for what the user
  // began themselves (decision 0268).
  kept_by?: string[];
  // The branch the worktree's branch started from; empty means the project's HEAD.
  worktree_base?: string;
  // The repositories with a worktree in workdir when worktree_of is a project group (decision 0138).
  worktree_repos?: TaskRepo[];
  // The task whose agent started this one, and what the task is for (decision 0204).
  parent_task_id?: string;
  // The device that task is on when it is another one, and what it is for then.
  parent_device_id?: string;
  parent_role?: TaskRole;
  role?: TaskRole;
  // The category a boss looks after.
  category_id?: string;
  // What the task has just come to is no reason to notify the user.
  hushed?: boolean;
  // Set with hushed when that is only because the last turn of a boss had nothing for the user in it: what it said before
  // may still be news (decision 0290).
  passing?: boolean;
  // Set while status is interrupted because something other than the user cut the turn off.
  cut_off?: CutOff;
  // What keeps what waits for this boss from beginning; missing while the user is not to be disturbed (decision 0270).
  line_stop?: QueueStop;
  // The work the task belongs to, what its messages wait for, and that others wait, or would, for it (decision 0296).
  work?: WorkRef;
  waits_for?: PlaceWait;
  holds?: PlaceHold;
};

// The last two are only ever a parent_role: work from another device for a task the user began themselves, and work begun
// from the board in the way of a boss.
export type TaskRole = 'boss' | 'boss_chat' | 'user' | 'board';

export type MessageKind =
  | 'note'
  | 'done'
  | 'failed'
  | 'stopped'
  | 'gone'
  | 'cut'
  | 'answer'
  | 'agreed'
  | 'asked'
  | 'helped'
  | 'unhelped'
  | 'approved'
  | 'declined'
  | 'lost';

// The task a message comes from, on messages the user did not write.
export type MessageFrom = {
  task_id: string;
  title: string;
  kind: MessageKind;
  // It was said into a turn instead of after it, as the sender wanted.
  steered?: boolean;
  // The device that task is on when it is another one than where this is read.
  device_id?: string;
  // The request for help it is about, and what the boss it comes from looks after.
  ask_id?: string;
  category_id?: string;
  // What the user said, with approved and declined.
  answer?: TodoAnswer;
  // Set on done while commands or sub-agents still run in the background.
  waits?: boolean;
  // Set when the task will go on and report again.
  more?: boolean;
  // On a note whose sender gets to hear what comes of it (decision 0259).
  asks?: boolean;
  // On a note of a boss; on one that waits and the user has changed.
  boss?: boolean;
  edited?: boolean;
  // Never sent to clients: riftd keeps it with a note that waits, whose text has it too (decision 0291).
  said?: string[];
  // The same on each copy of a report that goes to several conversations.
  report?: string;
  // The conversation that had asked for what this tells of, when another stands in for it.
  asked_by?: string;
  // Whose turn it is now by the board of the device this comes from; missing when that is not known (decision 0290).
  next?: NextTurn;
};

export type NextTurn = 'boss' | 'user' | 'look';

// A conversation that is to hear what comes of a turn, and its device when that is another one than where this is read.
export type Asker = {
  task_id: string;
  device_id?: string;
};

// Which words of the user led to the work of a task, or, until they approve it, to a thing on the board (decision 0257).
// Without words nobody knows of any.
export type AskedFor = {
  task_id?: string;
  todo_id?: string;
  words?: AskedWords[];
};

// A message the user wrote to a boss: where it is and what it says.
export type AskedWords = {
  seq: number;
  ts: string;
  text: string;
  // How long it is, when text is only the beginning.
  chars?: number;
  // The conversation it is in, when that is another one.
  chat_id?: string;
  chat?: string;
};

// What a task's agent says about its work; riftd does not check it.
export type TaskCard = {
  did?: string[];
  doing?: string;
  next?: string;
  blocked?: string;
  updated_at?: string;
};

export type HubAction =
  | 'list'
  | 'read'
  | 'start'
  | 'message'
  | 'stop'
  | 'status'
  | 'ways'
  | 'tell'
  | 'make_work'
  | 'start_in_work'
  | 'change_work'
  | 'ask'
  | 'claim'
  | 'release'
  | 'todos'
  | 'todo_add'
  | 'todo_change'
  | 'todo_take'
  | 'devices'
  | 'copy'
  | 'ask_boss'
  | 'answer_boss'
  | 'make_boss'
  | 'make_project'
  | 'memory'
  | 'clean';

// A call of a tool with which an agent sees and reaches other tasks.
export type AgentHubRequest = {
  action: HubAction;
  task_id?: string;
  query?: string;
  project?: string;
  // What matters now and how to get the rest; everything by name; one part of a task in full, by page (decision 0295).
  brief?: boolean;
  all?: boolean;
  part?: string;
  page?: number;
  // What the user is to be told for: decide, stuck or asked (decision 0290).
  why?: TurnWord;
  text?: string;
  // A boss's message is said into the turn that is going on; what it wrote before and was not seen yet is taken back.
  steer?: boolean;
  withdraw?: boolean;
  // It waits behind what was written before, which has nothing to do with it (decision 0291).
  apart?: boolean;
  // The attachments of the calling task that go along with text.
  images?: string[];
  agent?: AgentKind;
  model?: string;
  branch?: string;
  base?: string;
  did?: string;
  doing?: string;
  next?: string;
  blocked?: string;
  todo_id?: string;
  todo?: TodoChange;
  // Several things that the same words of the user take from the board.
  todo_ids?: string[];
  memory?: AgentMemoryRequest;
  title?: string;
  off_board?: boolean;
  // It goes before all others that wait for room; new_id is for riftd to say.
  first?: boolean;
  new_id?: string;
  // Where a new task or a copy goes, what the new task cannot do without, and what to copy.
  device?: string;
  needs?: string[];
  extension?: string;
  ways?: WaysChange;
  to?: string;
  ask_id?: string;
  cannot?: boolean;
  boss?: NewBoss;
  new_project?: NewProject;
  // Clean up what may go, all of it or only these; asked is for riftd to say.
  clean?: boolean;
  task_ids?: string[];
  asked?: boolean;
  // The user has read these words and let them go outside the boss's limit; for riftd to say.
  shown?: boolean;
  work?: WorkAsk;
};

// A boss an agent makes for the user.
export type NewBoss = {
  name?: string;
  duty?: string;
  projects?: string[];
};

// An empty repository a boss makes for the user; path is for riftd to say.
export type NewProject = {
  name?: string;
  folder?: string;
  parent?: string;
  note?: string;
  path?: string;
};

// What the user's devices ask of each other for the agent of a task (decision 0208).
export type HubCaller = {
  task_id: string;
  title: string;
  role?: TaskRole;
  category_id?: string;
  agent: AgentKind;
  model?: string;
  provider_id?: string;
  effort?: Effort;
  mode: PermissionMode;
  said?: string;
  // No boss had it do this.
  users?: boolean;
  // Its agent can be handed back what it wrote before, to make one message of it.
  merges?: boolean;
};

export type HubPlace = {
  repo?: string;
  repo_dir?: string;
  name?: string;
  // Set when it can only be the project at that path there.
  path?: string;
};

export type HubCall = {
  id: string;
  caller: HubCaller;
  find?: string;
  check?: boolean;
  projects?: boolean;
  // Tasks to say of how the user heard what came of them.
  read?: string[];
  // Only asks which of these tasks it is still at (decision 0284).
  at_work?: string[];
  // Only tells what the user had cleaned on the device that calls.
  cleaned?: CleanedNote;
  place?: HubPlace;
  places?: HubPlace[];
  request: AgentHubRequest;
  // What the user said that request goes by, as the calling device found it.
  words?: TodoWords;
  // About a thing on the board that goes from one of the two devices to the other.
  handover?: TodoHandover;
  // What is done instead of the thing the request is about, when another device keeps that.
  ref?: TodoRef;
  from_device_id?: string;
  extension_id?: string;
  // The works for which something still waits in line on the device that calls.
  works_lined?: string[];
};

export type HubAnswer = {
  text?: string;
  // text is as short as AgentHubRequest.brief asked for.
  brief?: boolean;
  found?: boolean;
  task_id?: string;
  title?: string;
  replace_ask?: TodoRef;
  why?: string;
  busy?: number;
  held?: boolean;
  tools?: DeviceTools;
  // How many of the images sent along were taken; an older Rift takes none and does not say so.
  images?: number;
  handover?: TodoHanded;
  projects?: BossProject[];
  read?: ReadOf[];
  // Those of HubCall.at_work it is still at, and which of them only wait for a folder of a work (decision 0296).
  at_work?: string[];
  at_wait?: string[];
  // The project that would be made, or was; taken says which one here goes by its name already.
  project?: ProjectPlan;
  taken?: string;
  memories?: Memory[];
  more?: number;
  work?: Work;
};

export type ProjectHold = 'main' | 'also' | 'none';

// A project as a device tells a boss of it, never with its scripts or variables.
export type BossProject = {
  path: string;
  name: string;
  hold: ProjectHold;
  by_address?: boolean;
  repo?: string;
  repo_dir?: string;
  group: ProjectGroup;
};

export type HubReport = {
  id: string;
  parent_task_id: string;
  from: MessageFrom;
  text: string;
  // That of the work: its boss stands in for a parent_task_id that is gone.
  category_id?: string;
};

export type ToolKind = 'skill' | 'mcp' | 'command' | 'system' | 'other';

// Something a task may need that a device has.
export type DeviceTool = {
  kind: ToolKind;
  name: string;
  note?: string;
  // The agents that can use it, absent for all; off means none until the user switches it on.
  agents?: AgentKind[];
  off?: boolean;
  id?: string;
};

export type DeviceTools = {
  tools: DeviceTool[];
};

// Something the user says a device has.
export type OwnTool = {
  name: string;
  note?: string;
};

export type AgentHubResponse = {
  text: string;
};

export type BossStyle = 'quiet' | 'steady' | 'close';

// How the boss of a category works; another boss goes on the same way.
export type BossWays = {
  name: string;
  style: BossStyle;
  talk: string;
  batch: string;
  worker: AgentKind;
  // What the tasks it gives work to may do without asking.
  worker_mode: PermissionMode;
  hands: number;
  // Such as 22:00 and 09:00, when only what is major may disturb the user.
  quiet_from?: string;
  quiet_to?: string;
  wishes: string[];
};

export type WaysChange = {
  name?: string;
  style?: BossStyle;
  talk?: string;
  batch?: string;
  worker?: AgentKind;
  worker_mode?: PermissionMode;
  hands?: number;
  // 22:00-09:00; empty ends it.
  quiet?: string;
  add_wish?: string;
  // With it the boss will no longer ask about something it asks about now.
  wish_asks_less?: boolean;
  drop_wish?: string;
  add_project?: string;
  // What waits for room goes on beginning by itself, or stands still (decision 0270).
  queue?: boolean;
};

// How a boss looks: a picture, a square JPEG in base64, else a character or two or an emoji on a color; with none of them
// the last character of its name.
export type Avatar = {
  text?: string;
  color?: string;
  image?: string;
};

export type AvatarRule = {
  n: number;
  look: Avatar;
};

// What one boss looks after and keeps apart from the others: its projects on this device and how it works. name is what
// it is in charge of, in the user's words, or its own name when they said nothing (decision 0214).
export type Category = {
  id: string;
  name: string;
  projects: string[];
  // Those of another boss that this one looks after as well; missing from an older riftd.
  also?: string[];
  ways: BossWays;
  // Missing from an older riftd.
  avatar?: Avatar;
  // The boss's own conversation and the device that is on; the one on the asked device while there are several.
  boss_task_id?: string;
  home_device_id?: string;
  // All there are: more than one only until the user picked which to keep. An older riftd says nothing of them.
  bosses?: BossAt[];
  can_undo?: boolean;
  // The projects here that belong to it by the address of their repository. An older riftd sends neither this nor what
  // follows.
  matched?: string[];
  // How the addresses of its repositories begin; the only devices its work may be done on, none for any; and the skills
  // and MCP servers only its tasks load, as skill:name and mcp:name. The same on all of the user's devices.
  repos?: string[];
  devices?: string[];
  extensions?: string[];
  // Whether this device begins what is next for it by itself.
  auto?: AutoStart;
  // The user does without this boss: its projects count as nobody's, and devices stays in force.
  off?: boolean;
  // How its boss may ask others for help, by their category; without a word on one the user is asked, unless both can use
  // the same devices. An older riftd sends none.
  reach?: Record<string, BossReach>;
  // Whether what its tasks are done with is put away by itself; missing from a riftd that cannot.
  clean?: AutoClean;
  // What is cleaned beyond the usual; missing from a riftd that knows no such rules.
  clean_more?: CleanMore;
  // Which models its work may use, and what it is given to when nobody said which: without an agent, what the boss uses
  // itself (decision 0268). Missing from a riftd that knows no such limit.
  models?: ModelLimit;
  worker_model?: ModelChoice;
  // The user has what waits for room not begin by itself (decision 0270).
  queue_off?: boolean;
  // Two devices changed those at the same time; the stricter is in force until the user has looked.
  clash?: boolean;
};

export type CategoryChange = {
  name?: string;
  projects?: string[];
  also?: string[];
  // Those two as the client read them: only what differs from them is changed.
  projects_were?: string[];
  also_were?: string[];
  ways?: WaysChange;
  avatar?: Avatar;
  repos?: string[];
  devices?: string[];
  extensions?: string[];
  auto?: AutoStart;
  settled?: boolean;
  // The conversation of the boss to keep where there are several.
  keep_boss?: string;
  // Does without the boss, or has it back to be started anew.
  off?: boolean;
  reach?: Record<string, ReachMode>;
  clean?: CleanChange;
  clean_more?: CleanMoreChange;
  // A source without a host is allowed for the server it has now.
  models?: ModelLimit;
  worker_model?: ModelChoice;
};

// Who gets what is said to a model: login:<agent> for an agent's own login, provider:<id> for a model provider.
export type ModelSource = string;

// host is the server it had when the user allowed it; with another one it has to be allowed anew.
export type AllowedSource = {
  source: ModelSource;
  host?: string;
};

export type ModelLimit = {
  on: boolean;
  sources: AllowedSource[];
};

export type ModelChoice = {
  agent?: AgentKind;
  provider_id?: string;
  model?: string;
  effort?: Effort;
};

export type ModelLimitRule = {
  n: number;
  limit: ModelLimit;
};

export type WorkerModelRule = {
  n: number;
  choice: ModelChoice;
};

// Rift puts away by itself what is done; what changed no code stays that many hours. since is when it was turned on: what
// was done before is left for the user (decision 0222).
export type AutoClean = {
  on: boolean;
  after_hours: number;
  since?: string;
};

export type CleanRule = {
  n: number;
  how: AutoClean;
};

export type CleanChange = {
  on?: boolean;
  after_hours?: number;
};

// More is cleaned than usual: what is merged but still waits for the user's yes, after idle_hours, 0 for never; and what
// the main branch has the very same changes of in other commits. What was over before since is never cleaned by itself for
// it (decision 0241).
export type CleanMore = {
  idle_hours: number;
  idle_since?: string;
  match: boolean;
  match_since?: string;
};

// It counts its changes apart from CleanRule: a Rift that does not know of it passes that on without it.
export type CleanMoreRule = {
  n: number;
  how: CleanMore;
};

export type CleanMoreChange = {
  idle_hours?: number;
  match?: boolean;
};

// ready loses nothing; open loses nothing either, but the user may not be done with it; careful has what is not merged or
// would be gone for good; busy cannot be cleaned now.
// checking: not known yet, its folder is being looked into or waits for that.
export type CleanState = 'ready' | 'open' | 'careful' | 'busy' | 'checking';

// One finished task of a boss.
export type CleanItem = {
  task_id: string;
  title: string;
  project?: string;
  branch?: string;
  finished_at: string;
  state: CleanState;
  // What keeps it from being ready; what would be gone for good; and what is not merged, whose branch stays.
  why: string[];
  loses: string[];
  unmerged: string[];
  // Some of unmerged is on its own branch, which the user may have deleted as well.
  branch_unmerged?: boolean;
  // Which commits of the main branch have the same changes, where only that shows that it is merged.
  matched?: string[];
  // Merged, and only waits for the user to say that it is right; auto_at is when it is cleaned all the same.
  idle?: boolean;
  auto_at?: string;
  // Open only because another thing took its place, with all of it merged and nothing left behind.
  left_nothing?: boolean;
  // The folder that goes with it and about how much that holds.
  folder?: string;
  bytes?: number;
  // Bytes is still being worked out, and there when the list is read again.
  sizing?: boolean;
  // Stands for what is shown of it; cleaning what loses something takes this back.
  seen: string;
};

// since goes back with the next question, which goes on from there; older devices answer once all is looked into.
export type CleanList = {
  since?: number;
  items: CleanItem[];
  records: CleanRecord[];
  // What the user had cleaned last, or is having cleaned.
  job?: CleanJob;
};

export type CleanPick = {
  task_id: string;
  // The user's word that what seen stands for may go.
  lose?: boolean;
  seen?: string;
  // Its branch goes with it although not all of that is merged.
  drop_branch?: boolean;
};

export type CleanRequest = {
  tasks: CleanPick[];
  // Answered at once with a job; an older device answers when all are cleaned.
  background?: boolean;
  // Leaves what is being cleaned and has not had its turn.
  stop?: boolean;
};

export type CleanOutcome = {
  task_id: string;
  title: string;
  done: boolean;
  why?: string;
  bytes?: number;
};

export type CleanResponse = {
  outcomes: CleanOutcome[];
  job?: CleanJob;
};

// How far one of the tasks of a job is, and how the job ended: cut when Rift stopped.
export type CleanStep =
  | 'waiting'
  | 'cleaning'
  | 'cleaned'
  | 'left'
  | 'untouched';
export type CleanEnd = 'done' | 'stopped' | 'cut';

// What the user had cleaned in one go, which goes on with the window closed.
export type CleanJob = {
  id: string;
  at: string;
  ended?: CleanEnd;
  ended_at?: string;
  items: CleanJobItem[];
};

export type CleanJobItem = {
  task_id: string;
  title: string;
  project?: string;
  state: CleanStep;
  // Why it was left.
  why?: string;
  bytes?: number;
};

// Sums up a job for the conversation of the boss whose tasks they were.
export type CleanedNote = {
  category_id: string;
  job: string;
  ended: CleanEnd;
  cleaned: number;
  left: number;
  bytes?: number;
};

export type CleanJobReply = {
  job?: CleanJob;
};

export type CleanedBy = 'rift' | 'boss' | 'user';

export type CleanRecord = {
  id: string;
  task_id: string;
  category_id: string;
  title: string;
  project?: string;
  folder?: string;
  branch?: string;
  branch_kept?: boolean;
  at: string;
  by: CleanedBy;
  bytes?: number;
  lost?: string[];
  restored_at?: string;
  // How long what was on the deleted branch can still be brought back, where the main branch may not have it.
  kept_until?: string;
  // Which of the rules in CleanMore let it go.
  matched?: boolean;
  idle?: boolean;
};

// A device begins what is next on the board, one thing at a time, while it has nothing to do.
export type AutoStart = {
  on: boolean;
  per_day: number;
  today?: number;
};

// What the user's devices tell each other of the categories.
export type CategoryRule = {
  id: string;
  n: number;
  name: string;
  repos: string[];
  devices: string[];
  extensions: string[];
};

export type BossAt = {
  task_id: string;
  device_id: string;
  n: number;
  ways: BossWays;
};

export type BossRule = {
  id: string;
  n: number;
  ways: BossWays;
  living: BossAt[];
  gone: string[];
  avatar?: AvatarRule;
  off?: OffRule;
  reach?: ReachRule;
  clean?: CleanRule;
  clean_more?: CleanMoreRule;
  models?: ModelLimitRule;
  worker_model?: WorkerModelRule;
  queue?: QueueRule;
};

// What happens before a boss writes to another: the user reads it, it is sent, or it is not.
export type ReachMode = 'ask' | 'free' | 'never';

// devices are those the other could use when the user said free, none for any, and models the models.
export type BossReach = {
  mode: ReachMode;
  devices: string[];
  models?: ModelLimit;
};

export type ReachRule = {
  n: number;
  to: Record<string, BossReach>;
};

export type OffRule = {
  n: number;
  on: boolean;
};

export type CategorySync = {
  rules: CategoryRule[];
  bosses: BossRule[];
};

// What the user set for a project on all of their devices (decision 0272): what is missing they have not said, and each
// client and device goes by its own. Of two devices the one with the higher rev knows more.
export type ProjectMarkView = {
  // repo:<address>#<folder in it>, or dir:<device>:<path> for a folder that is known by nothing else.
  project: string;
  muted?: boolean;
  name?: string;
  rev: number;
};

// PUT /v1/project-marks.
export type MuteProjectsRequest = {
  projects: string[];
  muted: boolean;
};

// POST /v1/project-sync, between the user's own devices only.
export type ProjectSync = {
  marks: ProjectMark[];
  where?: string[];
  found?: Record<string, string>;
};

export type ProjectMark = {
  project: string;
  field: string;
  seen: Record<string, number>;
  said: MarkSaid[];
};

export type MarkSaid = {
  by: string;
  n: number;
  at: number;
  text: string;
  early?: boolean;
};

export type StartBossRequest = {
  fresh?: boolean;
  // For a new one; without them it goes on with those of the old one, or the agent's own login.
  provider_id?: string;
  model?: string;
  effort?: Effort;
};

export type TodoState = 'next' | 'doing' | 'later' | 'done' | 'dropped';
// 'finished' only comes in Todo.shows: a client from before knows no such column (decision 0229).
export type TodoColumn = 'you' | 'now' | 'finished' | 'next' | 'later' | 'done';
export type TodoWait = 'major' | 'ask' | 'test' | 'stopped' | 'remind';

export type TodoRef = {
  id: string;
  title: string;
  why?: string;
  // Set when another device keeps it; device is what that is called.
  device_id?: string;
  device?: string;
  // When the user was asked, for a replace_ask.
  at?: string;
};

// The project a thing is about when the device that keeps the thing does not have it (decision 0280).
export type TodoPlace = {
  name: string;
  repo?: string;
  repo_dir?: string;
  device_id: string;
  path: string;
  group: ProjectGroup;
  // What the devices that have it are called, and whether none of them is there now.
  on?: string[];
  away?: boolean;
};

export type TodoHaltWhy = 'error' | 'user' | 'task' | 'cut';

// Why the task that does a thing stands still: by names the task whose agent stopped it.
export type TodoHalt = {
  why: TodoHaltWhy;
  by?: string;
  cause?: CutCause;
};

// One thing to be done, on the board of the device it was added on (decision 0206).
export type Todo = {
  id: string;
  title: string;
  text?: string;
  why?: string;
  project?: string;
  state: TodoState;
  // Why the user has to agree before anyone starts.
  major?: string;
  approved?: boolean;
  // Missing when the user added it.
  added_by?: MessageFrom;
  // The task that does it.
  // Rift began it by itself, and how many times in a row such work has led to more.
  auto?: boolean;
  gen?: number;
  task_id?: string;
  // The task that did it before it was put back.
  last_task_id?: string;
  // How to try what was done; it then waits for the user.
  ready?: string;
  result?: string;
  // Its task is through with it, until that is at it again.
  rested?: boolean;
  // What the user has to decide about it, as its boss says, empty for nothing; unsaid while the boss has yet to say so.
  decide?: string;
  unsaid?: boolean;
  // What is done instead of one that was dropped, and what a boss asks the user to have done instead of this one.
  replaced_by?: TodoRef;
  replace_ask?: TodoRef;
  // Set while it is over, or put aside, without the user's own click; kept once they took it back from that.
  settled?: TodoSettled;
  kept?: boolean;
  // Why it was put aside or dropped, and the day to ask about it again.
  note?: string;
  remind_at?: string;
  created_at: string;
  updated_at: string;
  done_at?: string;
  version: number;
  // Worked out by riftd when it is read.
  category_id?: string;
  column: TodoColumn;
  wait?: TodoWait;
  // The column for clients that know all of them; missing from a riftd that knows fewer.
  shows?: TodoColumn;
  // With wait 'test', when it is only there to be read.
  read?: TodoRead;
  // With wait 'stopped', when it is known.
  halt?: TodoHalt;
  card?: TaskCard;
  clash?: TodoClash[];
  // Where a boss asked for the user's yes; missing once that is over.
  ask?: TodoAsk;
  // Set while it waits for room, or was taken out of the line; it is among what is next.
  queue?: TodoQueue;
  // Set while it goes to another device: nobody changes or begins it until it is known whether it arrived. came is the
  // task_id of the move by which it came from one (decision 0278).
  moving?: TodoMove;
  came?: string;
  // Clients get none.
  begin?: TodoBegin;
  // Set instead of project when this device does not have that.
  place?: TodoPlace;
  // The work it belongs to; those of one work show as one (decision 0296).
  work?: WorkRef;
  // Its task, which is there already, waits for another to be done with a folder of the work; shows is next then.
  waits_for?: PlaceWait;
};

export type TodoMove = {
  device_id: string;
  task_id: string;
  from?: string;
  at: string;
  // The user agreed to it, or took it up again, with this very move.
  agreed?: boolean;
  later?: boolean;
  // They handed it over themselves, to begin it there.
  by_user?: boolean;
  given?: boolean;
  // Nobody heard what became of it: riftd looks.
  unsure?: boolean;
  // What the other device is called.
  device?: string;
};

// What the user asked for when they began a thing on another device, kept there until its task is made (decision 0285).
export type TodoBegin = {
  request: CreateTaskRequest;
  at: string;
  agreed?: boolean;
  later?: boolean;
  again?: boolean;
};

export type HandoverAsk = 'move' | 'give' | 'came' | 'look' | 'take' | 'done';

// Hands a thing to another device, where the user begins it; without one it is found out what became of that.
export type TodoHand = {
  version?: number;
  device_id?: string;
};

export type TodoHandover = {
  ask: HandoverAsk;
  todo_id: string;
  task_id?: string;
};

export type TodoCame = 'no' | 'soon' | 'here' | 'left';

export type TodoHanded = {
  todo?: Todo;
  talk?: TodoTalk[];
  came?: TodoCame;
  task_id?: string;
};

// Work a boss gave away while there was no room for more: it begins by itself as soon as there is (decision 0270).
export type TodoQueue = {
  // Its place: the lowest goes first. ahead is how many go before it.
  at: number;
  ahead?: number;
  queued_at: string;
  // What the boss wrote.
  start: KeptStart;
  // The user took it out of the line.
  off?: boolean;
  // Why it could not begin when its turn came; those behind it go on.
  stuck?: string;
  // For riftd: the task that is to do it and the device asked to make it and when, and that nobody can tell whether it did.
  task_id?: string;
  device_id?: string;
  asked_at?: string;
  unsure?: boolean;
};

export type QueueMove = 'first' | 'up' | 'down' | 'off' | 'on';

export type MoveTodoRequest = {
  version?: number;
  move: QueueMove;
};

export type SetQueueRequest = {
  on: boolean;
};

// How much a boss has at work, told by the device it lives on. Every place that says so goes by this.
export type BossHands = {
  category_id: string;
  limit: number;
  // The tasks at work, those that are no thing on the board as well; there may be more than limit.
  busy: HandTask[];
  // How many stopped half way for the user: they take no place, but as many as limit hold up the line.
  asking?: number;
  // How many wait for room.
  waiting?: number;
  // Why nothing begins by itself; one with an agent is for what goes to that agent's own login alone.
  stops?: QueueStop[];
};

export type HandTask = {
  task_id: string;
  // Set when it is on another device than the one that tells.
  device_id?: string;
  title: string;
};

export type QueueStopWhy = 'user' | 'spent' | 'failing';

export type QueueStop = {
  why: QueueStopWhy;
  at?: string;
  // Whose login has nothing left, when that ends, and what it said of that.
  agent?: AgentKind;
  until?: string;
  resets?: string;
  // Those that broke down right after they began.
  tasks?: HandTask[];
};

export type QueueRule = {
  n: number;
  off: boolean;
};

// What the user wants gone when they tell a boss to clear the board: what another replaces, what is only to be read, both.
export type Clearing = 'repeats' | 'read' | 'all';

// Words of the user in a conversation with a boss, found there by riftd: text is the part that counts, message all they
// wrote then. device_id is set when the conversation is on another device than the one that keeps the thing.
export type TodoWords = {
  text: string;
  message?: string;
  seq: number;
  ts: string;
  chat_id: string;
  chat?: string;
  device_id?: string;
  // Only between devices: why they do not say that the user tried something.
  untried?: string;
  // Only between devices: they are about the thing itself, and no answer to whether another may be done instead.
  plain?: boolean;
  // Only between devices: they are about the board and not about one thing, and when they were written.
  clears?: Clearing;
  wrote?: string;
};

export type SettledBy = 'said' | 'seen' | 'swept';

// What becomes of a thing that waits for the user and is only there to be read: it goes by itself a while after they have
// read it, or, when they read it before Rift did so, with all others like it once they say so.
export type TodoRead = 'goes' | 'long';

// Only between devices: how the user heard what came of a task.
export type ReadOf = {
  task_id: string;
  shown?: boolean;
  long?: boolean;
  asks?: boolean;
  busy?: boolean;
  mark: string;
};

// How a thing was taken away without the user's own click: by what they said to a boss, or once they had read it.
export type TodoSettled = {
  by: SettledBy;
  boss?: string;
  words?: TodoWords;
  // As it was before, for when the user takes it back; state when it then goes elsewhere than usual.
  ready?: string;
  note?: string;
  state?: TodoState;
};

// What a boss just took away in this conversation; how the thing is now, the board tells. device_id is set when another
// device keeps it.
export type SettledNote = {
  id: string;
  device_id?: string;
  title: string;
  state: TodoState;
  words: TodoWords;
};

// How a boss brought something major to the user: its card shows in that conversation too (decision 0221).
export type TodoAsk = {
  task_id: string;
  // Set when the conversation is on another device than the one that keeps the thing.
  device_id?: string;
  // The user has said what is to become of it, and Rift is at it.
  answered?: boolean;
  // The work that begins, in the words of the boss, once the user agrees.
  start?: KeptStart;
};

export type KeptStart = {
  caller: HubCaller;
  request: AgentHubRequest;
  tried?: boolean;
};

export type TodoSaid = 'yes' | 'later' | 'no' | 'done' | 'deleted';

// What the user said when asked about something major, and what came of it.
export type TodoAnswer = {
  id: string;
  title: string;
  said: TodoSaid;
  // Their reason, or why it could not begin.
  note?: string;
  failed?: boolean;
  // The task that does it, on another device when device_id is set.
  task_id?: string;
  device_id?: string;
};

export type TodoClash = {
  file: string;
  task_id: string;
  title: string;
};

export type TodoList = {
  todos: Todo[];
  more_done?: boolean;
  // How much the bosses that live there have at work; missing from an older riftd.
  hands?: BossHands[];
};

export type TodoChange = {
  version?: number;
  title?: string;
  text?: string;
  why?: string;
  project?: string;
  state?: TodoState;
  major?: string;
  approved?: boolean;
  ready?: string;
  result?: string;
  note?: string;
  remind_at?: string;
  // With state 'dropped' the id in replace_ask, which the user agrees to; empty to keep the thing.
  replaced_by?: string;
  // Only from a boss: the user's own words that end the thing or put it aside.
  said?: string;
  // Only from a boss: what the user has to decide, empty for nothing at all.
  decide?: string;
  // Only from the user, with state 'done': one that is 'long' read goes with the others like it.
  read?: boolean;
};

export type TodoText = {
  text: string;
};

export type TodoStart = {
  // The one the user looked at.
  version?: number;
};

export type TodoTalk = {
  seq: number;
  question: string;
  // Empty until there is one.
  answer?: string;
  failed?: boolean;
  from?: MessageFrom;
  at: string;
};

// Where riftd would make a project a boss was asked for; place is path as the user reads it.
export type ProjectPlan = {
  name: string;
  path: string;
  place: string;
  device_id?: string;
  device: string;
  boss: string;
};

// How a turn a boss was woken for reaches the user; without one, or with one that is not known here, it shows like any
// other (decision 0290).
export type TurnWord =
  | 'progress'
  | 'decide'
  | 'ready'
  | 'read'
  | 'stuck'
  | 'failed'
  | 'asked';

export type Event = {
  task_id: string;
  seq: number;
  ts: string;
  type: EventType;
  text?: string;
  request_id?: string;
  tool?: string;
  tool_use_id?: string;
  input?: Record<string, unknown>;
  is_error?: boolean;
  decision?: Decision;
  reason?: ResolveReason;
  suggested_prefix?: string;
  suggested_read_dir?: string;
  // permission_request to run a command that uses variables of the account (decision 0180).
  env_vars?: EnvVarRef[];
  // permission_request to run a command that saves variables; has_value means it replaces the value here.
  env_saves?: EnvVarRef[];
  // permission_request to make a new project: where it goes, which is what the user agrees to (decision 0261).
  // Set on work.
  work?: WorkNote;
  new_project?: ProjectPlan;
  // permission_request riftd settles itself: nobody is asked.
  auto?: boolean;
  // permission_resolved of an answered AskUserQuestion.
  answers?: Answers;
  plan_mode?: boolean;
  model?: string;
  // effort event: the new level, absent for the agent's default.
  effort?: Effort;
  // Set on events a sub-agent produced: the Agent tool call they belong to.
  parent_tool_use_id?: string;
  status?: TaskStatus;
  // Agent-side task id of a step (task_started / task_finished).
  agent_task_id?: string;
  // task_started: the step runs in the background.
  background?: boolean;
  step_status?: StepStatus;
  cost_usd?: number;
  // On turn_done: the agent's id of the turn's last top-level message, where a fork resumes. On user_message: the
  // message's own id, which the agent keeps its file checkpoint under.
  agent_msg_id?: string;
  // On rewound events.
  rewind?: RewindInfo;
  // api_retry: attempt retry_attempt of retry_max, the next one retry_delay_ms later; no http_status means no response.
  retry_attempt?: number;
  retry_max?: number;
  retry_delay_ms?: number;
  http_status?: number;
  raw?: unknown;
  // Set on queue events: the whole queue after the change; missing means empty.
  queue?: QueuedMessage[];
  queue_paused?: boolean;
  // Lightweight metadata on user_message, init_script_start and tool_result events; bytes are fetched on demand.
  attachments?: AttachmentRef[];
  // On forked: the number of source turns before the fork; absent on forks made before it existed.
  forked_turns?: number;
  // From before the latest page, which it came with because it still holds: the queue, and what started each run still
  // in the background (decision 0176).
  carried?: boolean;
  /** memory_saved 事件：Agent 改了哪条记忆。 */
  memory?: MemoryNote;
  // user_message the user did not write: the tasks it comes from.
  from?: MessageFrom[];
  // On a user_message of work given away: who is to hear what comes of the turn.
  askers?: Asker[];
  // Which words of the user led to the work a report, or what a boss says, is about; on asked events, to the work it just
  // gave away.
  asked?: AskedFor[];
  // The boss, by its category, whose limit on models an event is about: a notice of what was not given away, an error, or
  // a request to write to a task outside it, whose text then says what a yes means (decision 0268).
  limit_of?: string;
  // What the user had cleaned that a notice in the boss's conversation is about.
  clean_job?: string;
  // On settled events.
  settled?: SettledNote;
  // On answer events.
  // On the notice from where on another agent goes on (decision 0267).
  switched?: AgentSwitch;
  // On the first user_message after that: what the agent was told of the conversation so far, and the whole of it.
  handover?: AttachmentRef[];
  question?: string;
  // On the status event of a turn that was cut off. On a turn_done: it did not end well although is_error is not set.
  cut?: boolean;
  // On the user_message that has a cut off task go on: the user pressed a button and wrote nothing.
  resumed?: boolean;
  // On the turn_done of a turn a boss was woken for.
  word?: TurnWord;
};

export type AttachmentKind = 'image' | 'file';

export type AttachmentRef = {
  id: string;
  name: string;
  mime: string;
  size: number;
  kind: AttachmentKind;
};

// Sent by riftd's agent tool to hand an image file to the user (decision 0066).
export type PublishImageRequest = {
  path: string;
};

export type PublishImageResponse = {
  url: string;
  attachment: AttachmentRef;
};

// Starts the address of an image an agent published to its task.
export const attachmentUrlPrefix = 'rift-attachment://';

export type QueuedMessage = {
  id: string;
  text: string;
  created_at: string;
  attachments?: AttachmentRef[];
  // The tasks it comes from, when the user did not write it.
  from?: MessageFrom[];
};

export type CreateTaskRequest = {
  workdir: string;
  agent: AgentKind;
  permission_mode: PermissionMode;
  prompt: string;
  model?: string;
  client_msg_id: string;
  skip_init_script?: boolean;
  plan?: boolean;
  attachment_ids?: string[];
  // Start a conversation in a new folder of its own; workdir must then be empty.
  chat?: boolean;
  agent_device_id?: string;
  provider_id?: string;
  effort?: Effort;
  // Ignored by riftd; only desktops before decision 0123 sent it.
  profile_id?: string;
  // Runs the task in a new git worktree of workdir on a new branch.
  worktree?: NewWorktree;
  // The thing on the board the task is to do. One that todo_device_id keeps was handed over first, for a task with the id
  // todo_task_id.
  todo_id?: string;
  todo_device_id?: string;
  todo_task_id?: string;
};

// An empty base is the repository's default branch.
export type NewWorktreeRepo = {
  name: string;
  base?: string;
  carry_changes?: boolean;
};

// Whether one repository of a project group can get a worktree, and from where by default.
export type WorktreeRepoOption = {
  name: string;
  reason?: string;
  current?: string;
  base?: string;
  has_changes: boolean;
  // The repository lacks the group's default branch, so base is another one.
  no_default?: boolean;
};

export type NewWorktree = {
  branch: string;
  // Local or remote-tracking branch (such as origin/dev) the new branch starts from; empty is HEAD.
  base?: string;
  // Only when base is empty or the current branch.
  carry_changes?: boolean;
  // The repositories of a project group; none means every one that can.
  repos?: NewWorktreeRepo[];
};

export type WorktreeOptions = {
  ok: boolean;
  reason?: string;
  default_branch?: string;
  // Empty when the project's HEAD is detached.
  current?: string;
  branches?: string[];
  has_changes: boolean;
  root?: string;
  // A project group's repositories; current, branches and has_changes are not used then.
  repos?: WorktreeRepoOption[];
};

// Branches a new worktree can start from that match a search; more means a longer search finds others.
export type WorktreeBranches = {
  branches: WorktreeBranch[];
  more: boolean;
};

// How found branches are ordered: those of most repositories first, the latest worked on first, or by name.
export type BranchSort = 'shared' | 'recent' | 'name';

// repos names the project group's repositories that have it.
export type WorktreeBranch = {
  name: string;
  repos?: string[];
};

export type SendMessageRequest = {
  text: string;
  client_msg_id: string;
  mode?: SendMode;
  attachment_ids?: string[];
};

export type SendMessageResponse = {
  queued?: QueuedMessage;
};

export type EditQueuedRequest = {
  text: string;
};

// Answers to AskUserQuestion: question text → chosen label or the user's own words, a list for multiSelect.
export type Answers = Record<string, string | string[]>;

// How much of the model's context the conversation takes up; live is false when read at the last turn's end.
export type ContextUsage = {
  tokens: number;
  max_tokens: number;
  percent: number;
  categories?: ContextUsageCategory[];
  live: boolean;
};

export type ContextUsageCategory = {
  name: string;
  tokens: number;
};

export type ForkOptions = {
  worktree_ok: boolean;
  worktree_reason?: string;
  default_branch?: string;
  dirty?: boolean;
};

// Forks a task at the end of one turn: at_seq is that turn's turn_done.
export type ForkTaskRequest = {
  at_seq: number;
  worktree?: ForkWorktree;
  client_msg_id: string;
};

// What a rewind went back on; with conversation the events from to_seq up to the rewound event are hidden.
export type RewindInfo = {
  to_seq: number;
  conversation?: boolean;
  code?: boolean;
  turns?: number;
  // Files put back, relative to the task's directory when inside it.
  files?: string[];
};

export type RewindOptions = {
  conversation_ok: boolean;
  conversation_reason?: string;
  code_ok: boolean;
  code_reason?: string;
  files?: string[];
  insertions?: number;
  deletions?: number;
};

// Goes back to the user_message at_seq: its conversation, the files the agent changed since, or both.
export type RewindRequest = {
  at_seq: number;
  conversation: boolean;
  code: boolean;
};

export type ForkWorktree = {
  branch: string;
  carry_changes?: boolean;
};

// The end of a background command's output (at most the last 8 KiB).
export type StepOutput = {
  output: string;
  total_bytes: number;
  truncated: boolean;
};

export type TerminalMessageType = 'resize' | 'close' | 'hello' | 'exit';

// A control message on the terminal WebSocket; terminal bytes travel as binary messages (decision 0058).
export type TerminalMessage = {
  type: TerminalMessageType;
  cols?: number;
  rows?: number;
  session_id?: string;
  offset?: number;
  restarted?: boolean;
  truncated?: boolean;
  code?: number;
};

export type SideQuestionStatus = 'pending' | 'answered' | 'failed';

// A question asked beside a task; it never enters the task's conversation.
export type SideQuestion = {
  id: string;
  question: string;
  answer: string;
  status: SideQuestionStatus;
  error: string;
  created_at: string;
  answered_at: string;
};

// One task found by GET /v1/tasks/search; seq is 0 when only the title matched.
export type TaskSearchHit = {
  task: Task;
  title_match: boolean;
  seq: number;
  snippet: string;
  matches: number;
};

export type AskSideQuestionRequest = {
  question: string;
};

export type FileKind =
  | 'dir'
  | 'file'
  | 'other'
  | 'text'
  | 'image'
  | 'binary'
  | 'too_large';

// One item of a project directory; other is a link out of the project, a socket and the like.
export type FileEntry = {
  name: string;
  kind: FileKind;
  size: number;
};

// A project directory, folders first; truncated means entries were left out.
export type DirListing = {
  path: string;
  entries: FileEntry[];
  truncated: boolean;
};

// A project file read for preview; only text and image carry content.
export type FileContent = {
  path: string;
  size: number;
  kind: FileKind;
  text?: string;
  mime?: string;
  data?: string;
};

export type PermissionDecisionRequest = {
  decision: Decision;
  always_prefix?: string;
  always_read_dir?: string;
  always_rift_api?: boolean;
  message?: string;
  answers?: Answers;
};

export type ReadDirs = {
  dirs: string[];
};

export type PermissionDecisionResponse = {
  decision: Decision;
  reason: ResolveReason;
};

export type SetPermissionModeRequest = {
  permission_mode: PermissionMode;
};

export type SetPlanModeRequest = {
  plan: boolean;
};

export type SetTaskAgentRequest = {
  agent: AgentKind;
  provider_id?: string;
  model?: string;
  effort?: Effort;
};

export type SetModelRequest = {
  model: string;
};

export type SetEffortRequest = {
  effort: Effort | '';
};

export type SetTitleRequest = {
  title: string;
};

export type SetPinnedRequest = {
  pinned: boolean;
};

export type SetSeenRequest = {
  seen_at?: string;
  opened_at?: string;
  read_to?: string;
  // The replies all of which has been on their screen, by the event each ended with.
  shown?: number[];
};

// Optional body of POST /v1/tasks/{id}/archive; riftd archives a chat only with delete_chat_folder.
export type ArchiveTaskRequest = {
  delete_chat_folder?: boolean;
  // Also deletes a worktree task's worktree, and its branch when that is merged.
  delete_worktree?: boolean;
};

// Switches a task to a model of another provider.
export type SetTaskProviderRequest = {
  provider_id: string;
  model: string;
};

// Where a task's folder stands in git; all empty outside a repository.
export type RepoGit = {
  name: string;
  branch?: string;
  commit?: string;
};

export type TaskGit = {
  branch?: string;
  // Set instead of branch when HEAD is on none.
  commit?: string;
  worktree: boolean;
  // Each repository of a project group's task instead.
  repos?: RepoGit[];
};

export type RepoWorktreeStatus = {
  name: string;
  has_changes: boolean;
  branch_merged: boolean;
};

export type WorktreeStatus = {
  exists: boolean;
  has_changes: boolean;
  branch?: string;
  // The branch is part of the project's HEAD, origin's main branch or the one it started from: it goes with the worktree.
  branch_merged: boolean;
  // Why the worktree cannot be deleted now.
  blocker?: string;
  // Each repository of a project group's task; has_changes and branch_merged then sum them up.
  repos?: RepoWorktreeStatus[];
  // What else is in a project group task's folder, neither a repository nor a link to the group.
  extra_files?: string[];
};

export type FolderState = 'deleted' | 'kept' | 'failed';

// What became of a deleted task's folder; reason says why it is still there.
export type FolderOutcome = {
  state: FolderState;
  reason?: string;
};

// Answers DELETE /v1/tasks/{id} (decision 0129); worktree is set only when the request asked for it to go too.
export type DeleteTaskResponse = {
  chat_folder?: FolderOutcome;
  worktree?: FolderOutcome;
};

// The event stream's removed frame: the task was deleted.
export type TaskRemoved = {
  id: string;
};

export type ArchiveTasksRequest = {
  workdir: string;
};

export type ArchiveTasksResponse = {
  task_ids: string[];
};

// SlashCommand is one entry of GET /v1/commands; name has no leading slash.
export type SlashCommand = {
  name: string;
  description: string;
  argument_hint: string;
};

// Per-agent startup environment settings for a project (decision 0114).
export type AgentStartupEnv = {
  script?: string;
  no_inherit?: boolean;
};

export type DeviceAgentEnv = {
  agents: Partial<Record<AgentKind, string>>;
};

export type AgentEnvScope = 'device' | 'project';

export type TestAgentEnvRequest = {
  agent: AgentKind;
  scope: AgentEnvScope;
  project_path?: string;
  script: string;
  no_inherit?: boolean;
};

export type TestAgentEnvResponse = {
  ok: boolean;
  exit_code: number;
  timed_out?: boolean;
  error?: string;
  added?: string[];
  changed?: string[];
  removed?: string[];
  warnings?: string[];
  stderr?: string;
  elapsed_ms?: number;
};

export type GroupMode = 'auto' | 'alone' | 'with';

// Which projects task lists show this one together with; device_id and path name the other project when mode is with.
export type ProjectGroup = {
  mode: GroupMode;
  device_id?: string;
  path?: string;
};

// Project is an allowlisted directory with its settings (decision 0040).
export type RepoState = 'ready' | 'cloning' | 'failed';

// url and error are only there until the repository is ready.
export type ProjectRepo = {
  name: string;
  state: RepoState;
  url?: string;
  error?: string;
};

// Downloads repositories into the project group at path; without path the folder name in parent becomes a new group.
export type AddReposRequest = {
  path?: string;
  parent?: string;
  name?: string;
  default_branch?: string;
  urls: string[];
};

export type RemoveRepoRequest = {
  path: string;
  name: string;
};

export type RuleFileState = 'missing' | 'ready' | 'blocked';

// AGENTS.md or CLAUDE.md in a project group's top folder. version is of its content, and absent while there is none;
// problem says why riftd neither reads nor writes a blocked one.
export type RuleFile = {
  name: string;
  state: RuleFileState;
  text?: string;
  version?: string;
  changed_at?: string;
  problem?: string;
};

// What a CLAUDE.md makes of the AGENTS.md next to it: only names it, has rules of its own as well, or is a link to it.
export type AgentsUse = 'only' | 'also' | 'same';

export type ProjectRules = {
  path: string;
  agents: RuleFile;
  claude: RuleFile;
  claude_uses?: AgentsUse;
};

export type SaveRulesRequest = {
  path: string;
  file: string;
  text: string;
  // Of the content the user was shown; empty for none.
  version: string;
  // The user's word that the file is to be left empty.
  clear?: boolean;
};

export type Project = {
  path: string;
  name: string;
  default_name: boolean;
  init_script: string;
  agent_startup_env?: Partial<Record<AgentKind, AgentStartupEnv>>;
  last_used_at?: string;
  // The git origin such as github.com/x/y, and the project's folder inside that repository (decision 0130).
  repo?: string;
  repo_dir?: string;
  // Absent from a riftd that does not know it, which counts as auto.
  group?: ProjectGroup;
  // A project group: a folder that is no repository itself and holds several (decision 0138).
  multi_repo?: boolean;
  repos?: ProjectRepo[];
  // The branch a project group's new worktrees start from where a repository has it.
  default_branch?: string;
};

// An empty name restores the default.
export type ChatRoot = {
  path: string;
  default: boolean;
};

export type SetChatRootRequest = {
  path: string;
};

export type WorktreeRoot = {
  path: string;
  default: boolean;
};

export type SetWorktreeRootRequest = {
  path: string;
};

export type UpdateProjectRequest = {
  path: string;
  name: string;
  // The name as the client read it: with the same in name the project keeps the one it has by now.
  name_was?: string;
  init_script: string;
  agent_startup_env?: Partial<Record<AgentKind, AgentStartupEnv>>;
  // Left out, the project keeps the group it has.
  group?: ProjectGroup;
  default_branch?: string;
};

export type WorkdirRequest = {
  path: string;
};

// FolderList is one folder on a device and the folders directly inside it, for picking a project there.
export type FolderList = {
  path: string;
  // Empty at the filesystem root.
  parent: string;
  dirs: Folder[];
};

export type Folder = {
  name: string;
  path: string;
};

// An error a client acts on instead of only showing it.
export type ErrorCode =
  | 'background_running'
  | 'looks_secret'
  | 'rules_changed'
  | 'rules_empty';

export type ErrorResponse = {
  error: string;
  code?: ErrorCode;
};

export type RegisterDeviceRequest = {
  node_id: string;
  name: string;
  platform: string;
};

export type TokenResponse = {
  token: string;
  expires_at: string;
};

export type PubkeyResponse = {
  pubkey: string;
};

export type ConnectionPath = 'direct' | 'tailnet_relay' | 'server_relay';

export type ServerInfo = {
  protocol: number;
  tailnet: boolean;
  relay: boolean;
};

export type TailnetKeyResponse = {
  auth_key: string;
};

/** Message on the control connection between a device and rift-server. */
export type RelayControl = {
  type: string;
  stream?: string;
};

export type Device = {
  info: Info;
  online: boolean;
  last_seen?: string;
  local: boolean;
  error?: string;
  kind?: string;
  owner_id?: string;
  owner_name?: string;
  mine?: boolean;
  path?: ConnectionPath;
  path_since?: string;
  rtt_ms?: number;
  // The peer's address in use while path is direct, as ip:port.
  direct_addr?: string;
};

// This device's own settings, changed from any of the owner's devices (decision 0116). A change sends only what it
// changes; relay_providers changes only the providers it names.
export type DeviceSettings = {
  // Absent means off; on when on for any agent. Writing it sets every agent (decision 0123).
  host_extensions?: boolean;
  // Per agent; a change names only the agents it changes.
  host_extensions_agents?: Partial<Record<AgentKind, boolean>>;
  relay_providers?: Record<string, boolean>;
  // Absent means allowed.
  remote_terminal?: boolean;
  // Absent means allowed.
  remote_ports?: boolean;
  // Missing means yes: riftd installs a new version by itself once the device has nothing to do.
  auto_update?: boolean;
  // Stays awake while plugged in; absent when read means the device cannot.
  keep_awake?: boolean;
  // Absent means on.
  memory?: boolean;
  // The other devices a new project shares its memories with; absent means none.
  memory_devices?: string[];
  // What the user says the device has; a change replaces the list.
  tools?: OwnTool[];
  // By provider ID, or 'agent:' and its kind for the account an agent is signed in with. Always there when read from a
  // riftd that knows proxies (decision 0202); a change names only those it changes.
  proxies?: Record<string, ProxySetting> | null;
};

export type ProxyMode = 'follow' | 'none' | 'custom';

export type ProxySetting = {
  mode: ProxyMode;
  // Never read back with its password, which has_password stands for.
  url?: string;
  has_password?: boolean;
};

export type ProxyTestRequest = {
  source: string;
  proxy: ProxySetting;
};

export type ProxyTestResult = {
  ok: boolean;
  latency_ms?: number;
  message?: string;
};

// A port of another device made reachable on this one (decision 0167).
export type OpenPortRequest = {
  device_id: string;
  port: number;
  // The task there whose page this is, and whether the page is https; both only say so in the list.
  task_id?: string;
  https?: boolean;
  // Asked for by its number rather than by opening a page.
  manual?: boolean;
};

// A port opened to someone the device is shared with (decision 0169).
export type PortGrant = {
  port: number;
  user_id: string;
  user_name: string;
  expires_at: string;
};

export type PortPerson = {
  user_id: string;
  name: string;
};

export type PortGrants = {
  grants: PortGrant[];
  // Only for the owner: who a port can be opened to.
  people?: PortPerson[];
};

export type PutPortGrantRequest = {
  port: number;
  user_id: string;
};

// A page served on a device, shown by rift-server under its own address (decision 0168).
export type CreatePreviewRequest = {
  device_id: string;
  port: number;
  // Where to begin, with its query; starts with a slash.
  path: string;
};

export type Preview = {
  // Goes after the server's address. Whoever has it can open the page until it ends.
  path: string;
  expires_at: string;
};

export type PortMap = {
  id: string;
  device_id: string;
  port: number;
  // Differs from port when that was taken here.
  local_port: number;
  task_id?: string;
  https?: boolean;
  manual?: boolean;
  // How many connections are open now. With none the port closes at closes_at; an older riftd tells neither.
  connected?: number;
  closes_at?: string;
  // Why the latest connection did not come about.
  error?: string;
};

// Accounts (internal/protocol/account.go, accounts-and-devices.md).
export type DeviceKind = 'computer' | 'server' | 'phone';

export type LoginDevice = {
  name: string;
  kind: DeviceKind;
  platform: string;
  pubkey?: string;
};

export type LoginRequest = {
  login?: string;
  password?: string;
  code?: string;
  device: LoginDevice;
  require_user?: string;
};

export type Account = {
  user_id: string;
  login: string;
  display_name: string;
  is_admin: boolean;
  must_change_password: boolean;
};

export type LoginResponse = {
  device_id: string;
  device_credential: string;
  auth_key?: string;
  server_pubkey: string;
  account: Account;
};

export type AcceptInviteRequest = {
  login: string;
  password: string;
  device?: LoginDevice;
};

export type AcceptInviteResponse = {
  account: Account;
  login?: LoginResponse;
};

export type Share = {
  user_id: string;
  login: string;
  display_name: string;
  workdirs: string[];
  created_at: string;
};

export type PutShareRequest = {
  user_id: string;
  workdirs?: string[];
};

export type Trust = {
  owner_id: string;
  shares: Share[];
  removed_devices: string[];
  disabled_users: string[];
  /** Who may run agents on this device through which execution device (decision 0072). */
  delegations: DelegationGrant[];
  issued_at_ms: number;
};

export type DelegationGrant = {
  user_id: string;
  exec_device_id: string;
};

export type CreateDelegationRequest = {
  exec_device_id: string;
  agent_device_id: string;
};

export type DelegationTokenRequest = {
  user_id: string;
  agent_device_id: string;
};

export type DelegationTokenResponse = {
  token: string;
  expires_at: string;
  agent: AccessibleDevice;
};

export type AccountDevice = {
  device_id: string;
  name: string;
  kind: DeviceKind;
  platform: string;
  node_id: string;
  created_at: string;
  last_seen_at: string;
  current: boolean;
};

export type RenameDeviceRequest = {
  name: string;
};

export type AccessibleDevice = {
  device_id: string;
  name: string;
  kind: DeviceKind;
  platform: string;
  node_id: string;
  pubkey?: string;
  protocol?: number;
  relay_online?: boolean;
  owner_id: string;
  owner_name: string;
  mine?: boolean;
  workdirs: string[];
};

export type ChangePasswordRequest = {
  old_password: string;
  new_password: string;
};

export type LoginCodeResponse = {
  command: string;
  link: string;
  expires_at: string;
};

export type UserSummary = {
  user_id: string;
  login: string;
  display_name: string;
};

export type AdminUser = {
  user_id: string;
  login: string;
  display_name: string;
  is_admin: boolean;
  disabled: boolean;
  must_change_password: boolean;
  devices: number;
  created_at: string;
};

export type CreateInviteRequest = {
  display_name: string;
};

export type InviteResponse = {
  link: string;
  expires_at: string;
};

export type ResetPasswordResponse = {
  temporary_password: string;
};

export type LocalLoginRequest = {
  server_url?: string;
  login?: string;
  password?: string;
  invite_link?: string;
  code_link?: string;
  confirm_switch?: boolean;
  kind?: string;
};

export type LocalAccount = {
  logged_in: boolean;
  server_url?: string;
  account?: Account;
  device_id?: string;
  server_online: boolean;
  server_offline_since?: string;
  token_expires_at?: string;
  tailnet?: boolean;
  relay_online?: boolean;
  server_tailnet?: boolean;
  server_relay?: boolean;
  try_direct?: boolean;
};

export type SetDirectRequest = {
  try_direct: boolean;
};

export type SwitchAccountResponse = {
  error: string;
  switch_from: string;
};

// Where an agent install on a device stands (decision 0099).
export type InstallStatus = 'idle' | 'running' | 'done' | 'failed';

export type AgentInstallState = {
  agent: AgentKind;
  status: InstallStatus;
  started_at?: string;
  ended_at?: string;
  error?: string;
  manual_command?: string;
  output?: string;
};

// Skills and MCP servers in a device's Rift library (plan agent-extensions).
export type ExtensionKind = 'skill' | 'mcp';
export type ExtensionOrigin = 'link' | 'copy';
export type ExtensionStatus = 'ok' | 'missing' | 'invalid';

export type ExtensionSource = {
  // Absent is the folder several agents share (~/.agents/skills).
  agent?: AgentKind;
  path: string;
  plugin?: string;
  server?: string;
};

// An MCP server without the values of its environment variables or headers.
export type MCPSummary = {
  type: string;
  command?: string;
  url?: string;
  env_keys?: string[];
  header_keys?: string[];
};

export type Extension = {
  id: string;
  kind: ExtensionKind;
  name: string;
  description?: string;
  origin: ExtensionOrigin;
  source?: ExtensionSource;
  copied_from?: string;
  // Whether it loads for any agent; enabled_agents says which (decision 0123).
  enabled: boolean;
  enabled_agents: AgentKind[];
  status: ExtensionStatus;
  status_text?: string;
  mcp?: MCPSummary;
  agents: AgentKind[];
};

export type FoundExtension = {
  id: string;
  agent?: AgentKind;
  kind: ExtensionKind;
  name: string;
  description?: string;
  path: string;
  plugin?: string;
  mcp?: MCPSummary;
  imported: boolean;
  status: ExtensionStatus;
  status_text?: string;
};

export type ExtensionsResponse = {
  items: Extension[];
};

export type ScanExtensionsResponse = {
  found: FoundExtension[];
};

export type ImportExtensionsRequest = {
  ids: string[];
};

export type ImportFromDeviceRequest = {
  device_id: string;
  ids: string[];
};

// enabled alone (an older client) means every agent or none.
export type SetExtensionRequest = {
  enabled?: boolean;
  enabled_agents?: AgentKind[];
};

// Device to device only: an exported skill's files and an MCP server's full config (base64).
export type ExportFile = {
  path: string;
  mode: number;
  data: string;
};

export type ExtensionExport = {
  kind: ExtensionKind;
  name: string;
  description?: string;
  files?: ExportFile[];
  mcp_config?: string;
};

// A work is a conversation with a boss, the folders of a few projects, and the tasks that are done in them (decision 0296).
// The device the folders are on keeps it; the boss may live on another one.

// copy is a git worktree of its own, look a link to the project that is only looked at, direct a link to a folder that is
// no repository and is changed right there.
export type WorkHow = 'copy' | 'look' | 'direct';

// What is the matter with a folder; empty when nothing is. away: its disk is not connected; gone: it was deleted, and is
// made again for the next task that needs it unless why says what was lost; lost: its project is not where it was.
export type WorkPlaceState = '' | 'away' | 'gone' | 'lost';

// Where a work stands as a whole. checking: all tasks are through and the boss has yet to say how to try it; empty: no task
// yet, or none that is still to be done. Any other value reads like now.
export type WorkColumn = 'you' | 'now' | 'checking' | 'empty' | 'ended';

export type Work = {
  id: string;
  title: string;
  // That of what the user and the boss change; a change names the one it was made on.
  version: number;
  category_id: string;
  // The conversation with the boss.
  talk: Asker;
  created_at: string;
  // When something last happened in it, which lists go by.
  active_at: string;
  // The folder that holds those of the places.
  root: string;
  places: WorkPlace[];
  tasks: WorkTask[];
  record: WorkRecord;
  // When the user said that it is right, and when its folders were done away with.
  ended_at?: string;
  archived_at?: string;
  // The folders that are still there although it is archived, and why.
  left?: WorkFate[];
  // Worked out when it is read.
  stand: WorkStand;
};

export type WorkStand = {
  column: WorkColumn;
  // With you: what for, and whom or what to see to; all of them with test.
  wait?: TodoWait;
  task_ids?: string[];
  todo_ids?: string[];
  // How to try it.
  ready?: string;
  // How many of its tasks are at work, have yet to begin, and are through.
  doing?: number;
  waiting?: number;
  done?: number;
};

export type WorkPlace = {
  id: string;
  name: string;
  how: WorkHow;
  // The path of the project, and where the work has it: a folder of its own for copy, else a link.
  project: string;
  dir: string;
  branch?: string;
  base?: string;
  // When riftd saw that all there is in a copy is in its project; missing while that is not so or not known.
  merged_at?: string;
  // Worked out when it is read: what is the matter with the folder, and the task that may change it now.
  state?: WorkPlaceState;
  why?: string;
  task_id?: string;
};

// One task of a work, or what is to become one. What it is at is for the task and the thing on the board to say.
export type WorkTask = {
  // task_id is missing for one that has yet to begin, todo_id for one that is not on the board.
  task_id?: string;
  todo_id?: string;
  title: string;
  // The places it may change: none, or one by now.
  changes: string[];
};

export type WorkRecord = {
  goal?: string;
  decided: WorkDecided[];
  // The places in the order in which they are to be merged into their projects.
  order: string[];
};

// Something the user settled: in a line, and in their own words when riftd found those, with where they said so.
export type WorkDecided = {
  text: string;
  at: string;
  said?: string;
  task_id?: string;
  seq?: number;
};

export type WorkRef = {
  id: string;
  title: string;
  // Set when another device than the one this is read on keeps the work.
  device_id?: string;
  // The places it may change, and what those are called.
  changes?: string[];
  names?: string[];
  // Set on the conversation of the work, which is none of its tasks.
  talk?: boolean;
};

// What something waits for that is to change a folder another task (task_id) is changing. halfway: that one stopped half
// way, so nothing goes on before the user sees to it.
export type PlaceWait = {
  work_id: string;
  // The folder by the name of its project.
  place: string;
  task_id: string;
  title: string;
  halfway?: boolean;
};

// On a task that keeps others from changing a folder of a work. halfway: the user may let the others go first.
export type PlaceHold = {
  work_id: string;
  place: string;
  waiting?: number;
  halfway?: boolean;
};

export type WorkList = {
  works: Work[];
  // Why what was kept of works could not be read; nothing of them can be changed or cleaned up then.
  broken?: string;
};

export type ChangeWorkRequest = {
  version: number;
  title?: string;
};

// What the work made is right: all of it is over then.
export type EndWorkRequest = {
  version: number;
};

// Without confirm nothing changes and the answer says what would become of each folder.
export type ArchiveWorkRequest = {
  version: number;
  confirm?: boolean;
};

// goes: all of it is in the project, it is deleted; stays: some is not, or may not be; link: only the link goes.
export type WorkFateKind = 'goes' | 'stays' | 'link';

export type WorkFate = {
  place_id: string;
  name: string;
  kind: WorkFateKind;
  // For one that stays: what would be lost, and where the folder is.
  why?: string;
  dir?: string;
  // The tasks that changed it.
  task_ids?: string[];
};

export type ArchiveWorkResponse = {
  work: Work;
  fates: WorkFate[];
  // Why it cannot be archived now.
  busy?: string;
};

// What a line in the conversation of a boss says of a work.
export type WorkNote = {
  id: string;
  title: string;
  did: WorkNoteDid;
  // The device that keeps the work, when that is another one than where this is read, and the work's conversation.
  device_id?: string;
  talk_id?: string;
};

export type WorkNoteDid = 'made' | 'archived';

// What a boss wants of a work, or a task in it; only the bosses' tools send it.
export type WorkAsk = {
  id?: string;
  title?: string;
  goal?: string;
  places?: WorkAskPlace[];
  // The user was told how little space is left, and wants it made all the same.
  anyway?: boolean;
  change?: string;
  look?: string;
  decided?: string[];
  order?: string[];
  said?: AskedWords[];
  talk?: string;
};

export type WorkAskPlace = {
  project: string;
  place?: HubPlace;
  how: WorkHow;
  base?: string;
};
