// Package tasks runs agent sessions for tasks: event logging, broadcast, permission handling and recovery.
package tasks

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"rift/internal/agent"
	"rift/internal/agenttools"
	"rift/internal/envvars"
	"rift/internal/policy"
	"rift/internal/projectmarks"
	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/wake"
	"rift/internal/workdirs"
	reg "rift/internal/works"
)

// UserError carries a message meant for the person using the app (HTTP 400).
type UserError struct{ Msg string }

func (e *UserError) Error() string { return e.Msg }

var (
	ErrNotFound       = errors.New("任务不存在")
	ErrWaiting        = errors.New("任务正在等待审批，请先处理审批")
	ErrBoardOwnerOnly = &UserError{"任务板只有设备主人能用"}
	ErrNotRunning     = errors.New("任务没有在运行")
	ErrDuplicate      = errors.New("这个任务已经创建过了")
	// ErrQueuedGone covers both sent and withdrawn: riftd keeps no record of either.
	ErrQueuedGone = errors.New("这条消息已经发出或撤回了")

	ErrStepNotFound = errors.New("找不到这一步")
	ErrStepFinished = errors.New("这一步已经结束了")
)

// ResolvedError reports that a permission request was already settled, and how.
type ResolvedError struct {
	Resp protocol.PermissionDecisionResponse
}

func (e *ResolvedError) Error() string { return "这个审批已经处理过了" }

// Notice is one broadcast item: a task snapshot, a stored event, or a deleted task as it last was.
type Notice struct {
	Task    *protocol.Task
	Event   *protocol.Event
	Removed *protocol.Task
	// Todos means that the board changed, Projects that what the user set for projects did.
	Todos, Projects bool
	// Works means that something about the works did.
	Works bool
}

type Options struct {
	// Bosses keeps the categories and how their bosses work; nil leaves both out.
	Bosses Bosses
	// Marks is what the user set for projects on all of their devices; nil leaves each device its own.
	Marks *projectmarks.Store
	// Works keeps the works, and who may change which of their folders; nil means there are none.
	Works *reg.Store
	// Guard keeps every task from the files riftd has credentials in; nil keeps them from nothing.
	Guard *policy.Guard
	// Keys are the credentials riftd keeps, as value to what the user calls them: what an agent shows is recorded without
	// them (decision 0230). nil hides none.
	Keys func() (map[string]string, error)
	// AgentProcess is told of each process that runs commands for a task's agent, and returns what to call once it has
	// ended; nil keeps no account of them.
	AgentProcess func(pid int, task string) (gone func())
	Store        *store.Store
	Workdirs     *workdirs.List
	Adapters     []agent.Adapter
	// IdleTimeout closes an agent process that has had nothing to do for this long.
	IdleTimeout time.Duration
	// HushTimeout is how long a message may go without anything done about it after its turn seemed to end; 0 means 30s.
	HushTimeout time.Duration
	// InterruptGrace is how long an interrupted turn may take to wind down before the process is killed.
	InterruptGrace time.Duration
	// StepTimeout is how long a stop, background or context usage request waits for the agent's answer.
	StepTimeout time.Duration
	// WaitShown is how long a task waits for a command before clients are told, and WaitLong before a message it has not
	// seen goes in and the command on in the background (decision 0282), WaitBoss before one of a boss does; 0 means the
	// usual.
	WaitShown, WaitLong, WaitBoss time.Duration
	// InitScriptTimeout stops a project init script that runs longer than this.
	InitScriptTimeout time.Duration
	// EnvInitTimeout stops an agent startup environment script that runs longer than this.
	EnvInitTimeout time.Duration
	// ReportDelay is how long a resting task is left alone after its last background step ended, before the one that gave
	// it its work is told.
	ReportDelay time.Duration
	// FreeSpace is how much is left on the disk a folder is on; nil looks.
	FreeSpace func(dir string) (uint64, error)
	// WakeGrace is how long a task keeps its folder of a work after its last background step ended: its agent is woken by
	// that and goes on, but is not heard of before its model answers.
	WakeGrace time.Duration
	// SideTimeout is how long a side question may wait for its answer.
	SideTimeout time.Duration
	// DataDir holds riftd's data including the attachments/ directory; empty disables attachment storage.
	DataDir string
	// StagingTTL is how long unclaimed pre-task uploads remain in _staging/; defaults to 30m.
	StagingTTL time.Duration
	// Shared returns the directories this device is currently shared with userID in; nil disables sharing.
	Shared func(userID string) (workdirs []string, ok bool)
	// AgentTools gives agents riftd's MCP tools; nil (or no DataDir) starts them without.
	AgentTools *AgentTools
	// ChatRoot is the default home of chat folders when the settings name none (decisions 0070, 0087); empty means no chats.
	ChatRoot string
	// WorktreeRoot holds the git worktrees forks get, outside every project; empty means none.
	WorktreeRoot string
	// GroupRoot is where new project groups go unless another folder is picked; empty means one must be (decision 0138).
	GroupRoot string
	// Home is the user's home folder, which new projects of a boss stay in; empty makes none.
	Home string
	// RemoteAgent returns an adapter hosting the agent on another device; nil disables cross-device agents.
	// onBehalfOf is the shared user who created the task, for whom the agent device must see a delegation (decision 0072).
	RemoteAgent func(ctx context.Context, deviceID string, kind protocol.AgentKind, onBehalfOf string) (agent.Adapter, error)
	// SelfDeviceID is this device's server ID, so choosing it as the agent device means "here"; nil means none.
	SelfDeviceID func() string
	// AutoEvery and AutoIdle are how often to look for something to begin by itself, and for how long nothing must have
	// gone on; 0 means the usual.
	AutoEvery, AutoIdle time.Duration
	// LineEvery is how often to look whether something that waits for room can begin, besides whenever something changed,
	// and LineRetry how often to try again what could not. AskGrace and AwayGrace are how long a task keeps its place while
	// it waits for the user, or while its device is away (decision 0270).
	LineEvery, LineRetry, AskGrace, AwayGrace time.Duration
	// AwayRest is for how long an older device has to say that a task is over before it gives up its place (decision 0284).
	AwayRest time.Duration
	// ReadEvery is how often this device looks whether the user has read what is only there to be read, and ReadWait how
	// long that has to be ago for it to go.
	ReadEvery, ReadWait time.Duration
	// CleanEvery is how often to look for finished tasks to clean up; 0 means the usual. Terminals are what the user has
	// open for tasks; nil means none.
	CleanEvery time.Duration
	Terminals  Terminals
	// Peers are the account's other computers and servers; nil when there are none to work with.
	Peers Peers
	// Tools is what this device has that a task may need; nil means nothing is known.
	Tools func(ctx context.Context) protocol.DeviceTools
	// CopyExtension copies a skill or an MCP server from another device's library and returns its name.
	CopyExtension func(ctx context.Context, device, id string) (string, error)
	// DeviceName is what the user calls one of their devices; empty when it is none.
	DeviceName func(id string) string
	// Provider resolves how this device reaches a model provider now, for one task when taskID is given; nil means
	// providers are unavailable (logged out).
	// env is the environment the task's agent starts with.
	Provider func(ctx context.Context, taskID, providerID string, env []string) (ProviderRoute, error)
	// Providers are all model providers of the account, also those only other devices can use; nil when there are none.
	Providers func(ctx context.Context) ([]protocol.ProviderConfig, error)
	// Extensions supplies the skills and MCP servers local tasks load; nil leaves the agents' own setup alone.
	Extensions Extensions
	// EnvVars are the variables the owner's tasks may use by name; nil offers none.
	EnvVars EnvVars
	// Memory is what the owner's agents remember; nil gives them no memory tools.
	Memory Memory
	// MemoryOn is the device's switch for Memory; nil means on.
	MemoryOn func() bool
	// ProjectsMoved is called when a project came or went, or may be another boss's now; nil for nobody to tell.
	ProjectsMoved func()
	// Clock tells sleep from time passing, and Now what time it is; nil are the real ones.
	Clock wake.Clock
	Now   func() time.Time
	// Online is whether this device has a network; nil means always. A cut off task that is to go on waits for it, but
	// not longer than OnlineWait, 0 meaning a minute.
	Online     func() bool
	OnlineWait time.Duration
}

// ProviderRoute is how a task's process reaches its model provider: straight there, or through another device by
// sending to a loopback entry here (decision 0107). Either way Claude Code runs on this device with Env.
type ProviderRoute struct {
	// Protocols are the ones the provider speaks; empty means Anthropic Messages only.
	Protocols   []protocol.ModelProtocol
	ViaDeviceID string
	// Host is the server of the provider.
	Host string
	Env  []string
	// Switch makes a model of a provider the running task's from its next model request on; the agent does not notice
	// that the provider is another one (decision 0137).
	Switch func(providerID, model string)
	// Release gives back what Env borrowed for this task, its relay token; nil when there is none. Called once its process is gone.
	Release func()
}

// Creator is who asks for a task: the zero value is the device owner, otherwise a user the device is shared with.
type Creator struct {
	UserID string
	Name   string
}

type Manager struct {
	opt      Options
	adapters map[protocol.AgentKind]agent.Adapter

	mu    sync.Mutex
	tasks map[string]*task

	// chatDirs lists every chat's folder, wherever its root was, to keep shared users out (decision 0087).
	// Its own lock: allowed runs with a task's mu held.
	chatMu   sync.Mutex
	chatDirs []string
	// worktreeDirs lists every worktree task's folder, wherever its root was, and the folders deleted tasks left behind,
	// to keep shared users out.
	worktreeDirs []string
	// dirMu is held while a folder several tasks may share gets another task or is deleted. Taken before any task's mu.
	dirMu sync.Mutex

	subMu sync.Mutex
	subs  map[chan Notice]struct{}

	pumps   sync.WaitGroup
	cleanWG sync.WaitGroup

	cmdMu           sync.Mutex
	cmdCache        map[string]cachedCommands
	cmdWait         map[string]chan struct{}
	now             func() time.Time
	commandsTimeout time.Duration
	stopClean       chan struct{}
	cleanOnce       sync.Once

	repoMu sync.Mutex
	// rulesMu has one at a time read or write the rules of project groups.
	rulesMu sync.Mutex
	// placedAll are the projects here with their repositories, as of placedAt.
	placedMu  sync.Mutex
	placedAll []placed
	placedAt  time.Time
	// calls are what other devices asked for lately; outMu is held while reports are sent to them.
	callMu sync.Mutex
	calls  map[string]*called
	outMu  sync.Mutex
	// outAgain asks whoever holds outMu to look for more before it is done.
	outAgain atomic.Bool

	// told is what other devices said of their projects, by category and device; toldMu is a leaf but for what Bosses
	// locks. surveying is held while they are asked.
	toldMu    sync.Mutex
	told      map[string]map[string]saidThere
	toldAt    time.Time
	surveying sync.Mutex

	repoCache   map[string]*projectRepo // by the project's path
	repoTimeout time.Duration

	cloneMu   sync.Mutex
	clones    map[string]map[string]*cloneJob // by the project group's path, then the repository's name
	cloneCtx  context.Context
	stopClone context.CancelFunc
	cloneWG   sync.WaitGroup
	// making counts the tasks being created or forked, which may check out a worktree first.
	making    atomic.Int32
	cloneSlot chan struct{}

	tokMu  sync.Mutex
	tokens map[string]*task // agent tool token -> task
	// agentTemp are the scratch directories an owner's agent may deliver images from.
	agentTemp []string

	// kins is each task's kin; see kinship.
	kinMu sync.Mutex
	kins  map[string]kin
	// board is what tasks do of what is on it; boardMu is a leaf, addMu is held while something is added by an agent.
	boardMu sync.Mutex
	board   board
	addMu   sync.Mutex
	// arriving are the things that are being taken over from other devices, gone when what one of them brought here left
	// again, by the id of that move; moveMu is a leaf.
	moveMu   sync.Mutex
	arriving map[string]bool
	// again are those the user began here just before riftd was stopped, under moveMu as well.
	again []string
	gone  map[string]string
	// yesMu is held while what the user said of something major is acted on.
	yesMu sync.Mutex
	// claims has, by project, the task whose turn it is at what the project has only one of.
	claimMu sync.Mutex
	claims  map[string]*claim
	// passes are the bosses whose last turn had nothing for the user; passMu is a leaf.
	passMu sync.Mutex
	passes map[string]bool
	// takeMu is held while a copy of another task's image is saved: two at once would undo each other.
	takeMu sync.Mutex
	// readMu is held while this device looks at what the user has read, over readings; readCall asks for that.
	readMu   sync.Mutex
	readings readings
	readCall chan struct{}
	talks    bossTalks
	// workMu is held while a task is made in a work, and while it is settled what becomes of the folders of one. Taken before
	// any task's mu.
	workMu sync.Mutex
	// handMu is held while a task gives work away, over the count of how much it has given already.
	handMu sync.Mutex
	// placeMu is held while the order of what waits for room changes; handMu may be held then.
	placeMu sync.Mutex
	// lineCall has the line looked at. lineMu is a leaf over what goes with it: when what could not begin was last tried,
	// what began by itself and is still at its first turn, which of that broke down at once in a row, by category, and
	// since when a device is away.
	lineCall chan struct{}
	lineMu   sync.Mutex
	tried    map[string]time.Time
	begun    map[string]time.Time
	fails    map[string][]protocol.HandTask
	wentOff  map[string]time.Time
	// awayCall has other devices asked what they are still at. awayMu is held over notes of work they have: awayGiven goes
	// up each time one gets more to do, oldLooks is what older ones said.
	awayCall  chan struct{}
	awayMu    sync.Mutex
	awayGiven int
	oldLooks  map[string]oldLook
	// awayWaits are the tasks on other devices that are said to wait for a folder of a work, each with its device: they take no
	// place. Whatever is not known to wait counts as at work.
	awayWaits map[string]string
	// untold are the categories whose line stopped by itself while the user was not to be disturbed.
	untold map[string]bool
	// there are the devices that were online last.
	there string
	// makeMu is held while a new project is made.
	makeMu sync.Mutex
	// followMu is held while the projects here are brought together with what goes for all devices.
	followMu sync.Mutex
	// bossMu is held while a category gets its boss.
	bossMu sync.Mutex
	// cleans is what was cleaned up; nil without a DataDir.
	cleans *cleanLog
	looked looked
	sizes  sizes
	sweeps sweeps
	jobs   jobs
	// cutJobs are those the last riftd did not come to the end of, until the user is told.
	cutJobs []keptJob
	// ready is set once every stored task is loaded, closing once riftd is on its way out: before and after, nobody is
	// told of anything.
	ready, closing atomic.Bool
	// keysUnread is set while Keys fails, to say so once.
	keysUnread atomic.Bool
	// naps knows when this device slept; began is when this riftd started.
	naps  *wake.Watch
	began string
	// left is when it began to stop; it is set before closing is.
	left string
}

type pendingReq struct {
	tool    string
	input   map[string]any
	readDir string
	// answer gets the decision on a request riftd made itself (see AgentCalls); nil for one of the agent's.
	answer chan apiAnswer
	// plan is the new project it is about.
	plan *protocol.ProjectPlan
}

type task struct {
	mu   sync.Mutex
	t    protocol.Task
	sess agent.Session
	// pumped is closed once the last event of the process started most recently has been handled.
	pumped  chan struct{}
	started bool // the agent was sent something, so later starts resume its conversation if it has one; see hasBegun
	// anew is set when it had none, and unsaid is what was said without getting there, until the next message.
	anew   bool
	unsaid []protocol.Event
	// copied is set when the conversation it was to begin from is already in its own; see Manager.copied.
	copied  bool
	pending map[string]pendingReq
	always  []string
	turnErr string
	// kept are the bosses clients were last told have a limit that holds for it, if they have one.
	kept []string
	// silent is set from when a message is sent until the agent does something about it, and leftover once word of a
	// step an earlier process left behind came first; hush then ends a turn nothing more comes of.
	silent, leftover bool
	hush             *time.Timer
	// told is set once the one that gave the task its work heard of the last turn.
	told bool
	// askers are those yet to hear what comes of what t is at, and askedLast those it was last at something for; known is
	// set once they are recalled after a start of riftd.
	askers, askedLast []protocol.Asker
	askersKnown       bool
	interrupting      bool
	// interruptWhy explains an interrupt that did not come from the user.
	interruptWhy string
	trouble
	// again is what a turn that goes on after being cut off was cut off by, until the model says something.
	again *protocol.CutOff
	// stop is who stopped the task, until it is given something to do again; nil when nobody did.
	stop *store.Stop
	// paused stops the queue from advancing after an interrupted or failed turn, until Resume.
	paused bool
	// wrote is, by the task that wrote it, what that takes to be waiting for this one.
	wrote map[string][]wrote
	// next are the queued messages the user sent while the turn was being stopped: they go out as soon as it is over.
	next   []string
	idle   *time.Timer
	killer *time.Timer
	steps  map[string]*stepRun // by tool_use_id
	// remembers is whether the agent running now was given Rift's memory.
	remembers bool
	// keepsOwnMemory is set when it was not because Claude Code has memories of its own to decide about.
	keepsOwnMemory bool
	// memoryMissing is set when the agent started without the memories there are.
	memoryMissing bool
	// firstPrompt and firstAttachments hold the first message while it waits for the init script.
	firstPending     bool
	firstPrompt      string
	firstAttachments []protocol.AttachmentRef
	firstFrom        []protocol.MessageFrom
	scriptCancel     context.CancelFunc
	// checkInit is set on tasks loaded from the store until restoreInit has looked at their events.
	checkInit bool
	// sideBusy is set while the agent answers a side question; one at a time per task. Busy reads it without mu.
	sideBusy atomic.Bool
	// titling is held while the agent finds the task a title; it is taken without mu.
	titling sync.Mutex
	// toolToken authenticates this task's MCP server to riftd; only in memory and the 0600 config file.
	toolToken string
	// envOK holds the variables the user approved in this task; only in memory, so a restart of riftd asks again.
	envOK map[string]bool
	// kin is who gave the task its work and where it is; it never changes.
	kin kin
	// hubOK is what the user approved about reaching other tasks; only in memory, like envOK.
	hubOK map[string]bool
	// projectOK are the new projects the user agreed to in this turn, and looking the requests riftd still looks into
	// before it asks them.
	projectOK map[string]*protocol.ProjectPlan
	looking   map[string]bool
	// wakes counts how often the task went on by itself since the user last wrote, and retries how often in a row it did
	// so after a turn that failed.
	wakes, retries int
	// offline is set while word of others' work waits for a network, or for the computer to be up for good.
	offline bool
	// hearing is set while t, cut off, is to go on by itself, so that the user is not reminded of it; dismissed is
	// whether they did not want to be before that.
	hearing, dismissed bool
	// byOthers is set while the turn is about something the user did not write.
	byOthers bool
	// said is what the user last wrote here; heard what others answered them here that the agent does not know of yet.
	said  string
	heard []string
	// sent is what came with said.
	sent []protocol.AttachmentRef
	// asks are the messages of the user in this turn that what is given away next comes from, once anything was: given.
	// turnFrom is the message the turn began with.
	asks     []protocol.AskedWords
	given    bool
	turnFrom int64
	// over is what the agent has not been told yet since it goes on for another one; see takingOver for overKnown.
	over      *takeover
	overKnown bool
	// stale has the agent start anew at the next message, to be told how it works now.
	stale bool
	// knew is which projects a boss's agent was told of when it began; see projectsKey.
	knew string
	// apiOK is set once the user let the agent call riftd's own interface for the rest of the task; only in memory too.
	apiOK bool
	// held is what was kept back of texts that come in pieces, and warned names the keys the user was told of; see veil.
	held   map[stream][]byte
	warned map[string]bool
	// envSaveOK holds the variables the user approved saving and that are not saved yet.
	envSaveOK map[string]bool
	// forking is set while the agent runs from a fork's copied conversation that no turn has finished in yet.
	forking bool
	// switchTo is how the running process gets a model of another provider; nil when it uses none.
	switchTo func(providerID, model string)
	// extRoots are the skill folders the running agent loaded, open to its read-only tools.
	extRoots []string
	// forkInit is set on a fork in a new worktree until its first message: the project's init script runs before it.
	forkInit bool
	// deleting is set with mu held when the task's deletion begins, and stays set once it is gone; see lock.
	deleting atomic.Bool
	// inBackground is t.BackgroundRunning for the task list, which is read without mu.
	inBackground atomic.Int32
	// waits is t.Waits for the same.
	waits atomic.Pointer[protocol.TaskWait]
	letIn
	// wakeTurn is what is known of the turn of a boss; see passing.go.
	wakeTurn wakeTurn
	// overdue is set while only the time riftd was away holds the queue; see holdNext.
	overdue bool
	// lost is what a boss left in the background and will not be woken by any more, until it is told, and vain how often in a
	// row that had happened before; see lostwait.go.
	lost []lostStep
	vain int
	// taking is set from when t took a folder of a work until its turn has begun there, waitsPlace while it waits for one,
	// and endingBehind while what it left in the background is ended for others to go first; see workplace.go.
	taking, waitsPlace, endingBehind bool
	// woken is until when its agent may still go on by itself, woken by what it had left in the background.
	woken time.Time
}

// stepRun is what riftd knows about one tool call of the running agent.
type stepRun struct {
	agentTaskID string
	background  bool
	resulted    bool // got a tool_result; a backgrounded step returns one at once and keeps running
	notified    bool // got task_finished
	ended       bool // its turn or process ended
	memory      bool // a memory tool, whose text is not kept
	users       bool // begun in a turn the user had said something in
	unwanted    bool // the user has it stopped
	// viewed is the attachment it looks at.
	viewed string
	// waits is what its command waits for, empty for any other tool; only is whether that is all it does, and began since
	// when it runs.
	waits protocol.WaitKind
	only  bool
	began time.Time
	// inner is set for what a sub-agent does.
	inner bool
}

func (s *stepRun) finished() bool {
	return s.notified || ((s.resulted || s.ended) && !s.background)
}

func (t *task) step(id string) *stepRun {
	if t.steps == nil {
		t.steps = map[string]*stepRun{}
	}
	s := t.steps[id]
	if s == nil {
		s = &stepRun{}
		t.steps[id] = s
	}
	return s
}

func (t *task) backgroundCount() int {
	n := 0
	for _, s := range t.steps {
		if s.background && !s.finished() {
			n++
		}
	}
	return n
}

func (t *task) backgroundRunning() bool { return t.backgroundCount() > 0 }

// New loads stored tasks; anything left running or waiting by a previous riftd becomes interrupted.
func New(ctx context.Context, opt Options) (*Manager, error) {
	if opt.HushTimeout == 0 {
		opt.HushTimeout = 30 * time.Second
	}
	if opt.IdleTimeout == 0 {
		opt.IdleTimeout = 30 * time.Minute
	}
	if opt.InterruptGrace == 0 {
		opt.InterruptGrace = 5 * time.Second
	}
	if opt.StepTimeout == 0 {
		opt.StepTimeout = 10 * time.Second
	}
	if opt.InitScriptTimeout == 0 {
		opt.InitScriptTimeout = initScriptTimeout
	}
	if opt.EnvInitTimeout == 0 {
		opt.EnvInitTimeout = agent.DefaultEnvInitTimeout
	}
	if opt.AutoEvery == 0 {
		opt.AutoEvery = autoEvery
	}
	if opt.AutoIdle == 0 {
		opt.AutoIdle = autoIdle
	}
	for d, usual := range map[*time.Duration]time.Duration{&opt.LineEvery: lineEvery, &opt.LineRetry: lineRetry, &opt.AskGrace: askGrace, &opt.AwayGrace: awayGrace, &opt.AwayRest: awayRest, &opt.ReadEvery: readEvery, &opt.ReadWait: readWait, &opt.WaitShown: waitShown, &opt.WaitLong: waitLong, &opt.WaitBoss: waitBoss} {
		if *d == 0 {
			*d = usual
		}
	}
	if opt.CleanEvery == 0 {
		opt.CleanEvery = cleanEvery
	}
	if opt.ReportDelay == 0 {
		opt.ReportDelay = 15 * time.Second
	}
	if opt.FreeSpace == nil {
		opt.FreeSpace = freeSpace
	}
	if opt.WakeGrace == 0 {
		opt.WakeGrace = time.Minute
	}
	if opt.SideTimeout == 0 {
		opt.SideTimeout = 5 * time.Minute
	}
	if opt.Clock == nil {
		opt.Clock = wake.System()
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.OnlineWait == 0 {
		opt.OnlineWait = time.Minute
	}
	m := &Manager{naps: wake.New(opt.Clock), began: time.Now().UTC().Format(time.RFC3339Nano), opt: opt, adapters: map[protocol.AgentKind]agent.Adapter{}, tasks: map[string]*task{}, subs: map[chan Notice]struct{}{},
		cmdCache: map[string]cachedCommands{}, cmdWait: map[string]chan struct{}{}, now: opt.Now, commandsTimeout: commandsTimeout, stopClean: make(chan struct{}),
		repoCache: map[string]*projectRepo{}, repoTimeout: repoTimeout, clones: map[string]map[string]*cloneJob{}, cloneSlot: make(chan struct{}, maxClones), tokens: map[string]*task{}, kins: map[string]kin{}, passes: map[string]bool{}, claims: map[string]*claim{}, calls: map[string]*called{}, told: loadTold(opt.DataDir), arriving: map[string]bool{}, gone: loadLeft(opt.DataDir), board: board{doing: map[string]string{}, only: map[string]bool{}},
		lineCall: make(chan struct{}, 1), readCall: make(chan struct{}, 1), awayCall: make(chan struct{}, 1), oldLooks: map[string]oldLook{}, awayWaits: map[string]string{}, tried: map[string]time.Time{}, begun: map[string]time.Time{}, fails: map[string][]protocol.HandTask{}, wentOff: map[string]time.Time{}, untold: map[string]bool{}, agentTemp: claudeTempDirs()}
	var err error
	if m.cleans, err = openCleanLog(opt.DataDir); err != nil {
		return nil, err
	}
	m.cloneCtx, m.stopClone = context.WithCancel(context.Background())
	if opt.DataDir != "" {
		_, _ = m.CleanStaging(ctx)
		interval := max(m.stagingTTL()/3, time.Second)
		if interval > 10*time.Minute {
			interval = 10 * time.Minute
		}
		m.cleanWG.Go(func() {
			tick := time.NewTicker(interval)
			defer tick.Stop()
			for {
				select {
				case <-m.stopClean:
					return
				case <-tick.C:
					_, _ = m.CleanStaging(context.Background())
				}
			}
		})
	}
	for _, a := range opt.Adapters {
		m.adapters[a.Kind()] = a
	}
	all, err := opt.Store.Tasks(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := opt.Store.FailPendingSideQuestions(ctx, "riftd 重启，这个追问没有答完"); err != nil {
		return nil, err
	}
	kept, err := opt.Store.KeptDirs(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range kept {
		m.worktreeDirs = append(m.worktreeDirs, d.Path)
	}
	stops, err := opt.Store.Stops(ctx)
	if err != nil {
		return nil, err
	}
	var due []string
	var turns []turn
	for _, pt := range all {
		t := &task{t: pt, started: true, checkInit: true, pending: map[string]pendingReq{}}
		if by, ok := stops[pt.ID]; ok {
			t.stop = &by
		}
		m.tasks[pt.ID] = t
		m.know(t)
		m.recallPassing(ctx, pt)
		if pt.Chat {
			m.chatDirs = append(m.chatDirs, pt.Workdir)
		}
		if pt.WorktreeOf != "" {
			m.worktreeDirs = append(m.worktreeDirs, pt.Workdir)
		}
		q, err := opt.Store.Queue(ctx, pt.ID)
		if err != nil {
			return nil, err
		}
		t.paused = len(q) > 0
		t.recalls(q)
		if pt.CutOff != nil {
			c := *pt.CutOff
			if c.Going && c.Later {
				// It was to go on by itself; if it still is, that comes in a moment.
				c.Later = false
			}
			c.Going = false
			if t.paused && !c.HeldQueue {
				// What came after it was cut off is only held by this start, unless the user had stopped the queue before.
				evs, err := opt.Store.Events(ctx, pt.ID, 0, 0)
				if err != nil {
					return nil, err
				}
				c.HeldQueue = !queuePaused(evs)
			}
			if c != *pt.CutOff {
				if err := m.setCut(ctx, t, &c); err != nil {
					return nil, err
				}
			}
		}
		if !active(t) && (!t.paused || pt.Status != protocol.TaskIdle) {
			if err := m.showPaused(ctx, t); err != nil {
				return nil, err
			}
			continue
		}
		evs, err := opt.Store.Events(ctx, pt.ID, 0, 0)
		if err != nil {
			return nil, err
		}
		end, ended := howItEnded(evs, pt.Agent, m.hearsOfLost(t))
		if !active(t) {
			if ended && end.status == protocol.TaskIdle {
				m.holdNext(t, evs, end)
			}
			if t.paused && m.stillWaits(t, evs) {
				t.paused = false
				turns = append(turns, turn{pt.ID, q[0].CreatedAt})
			} else if !t.paused {
				due = append(due, pt.ID)
			} else if err := m.showPaused(ctx, t); err != nil {
				return nil, err
			}
			continue
		}
		for _, rid := range openRequests(evs) {
			if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventPermissionResolved, RequestID: rid,
				Decision: protocol.DecisionDeny, Reason: protocol.ResolvedByExpiry}); err != nil {
				return nil, err
			}
		}
		if t.stop != nil {
			// It was told to stop, so this start did not cut it off.
			err = m.setStatus(ctx, t, protocol.TaskInterrupted, stopWord(*t.stop))
		} else if ended {
			if err = m.endedBefore(ctx, t, evs, end); err == nil && end.status == protocol.TaskIdle && len(q) > 0 && !t.paused {
				due = append(due, pt.ID)
			}
		} else if pt.Status == protocol.TaskWaiting {
			err = m.setStatus(ctx, t, protocol.TaskInterrupted, askGone)
		} else if err = m.restoreInit(ctx, t); err == nil {
			err = m.cutOff(ctx, t, &protocol.CutOff{Cause: protocol.CutRestart, Break: m.began, HeldQueue: t.paused && !queuePaused(evs)})
		}
		if err != nil {
			return nil, err
		}
		if t.paused {
			if err := m.emitQueue(ctx, t); err != nil {
				return nil, err
			}
		}
	}
	loaded := make([]*task, 0, len(all))
	for _, pt := range all {
		loaded = append(loaded, m.tasks[pt.ID])
	}
	m.findPlaces(loaded)
	missed := m.missedBefore(ctx, all)
	if err := m.goOnCleaning(ctx); err != nil {
		log.Printf("go on cleaning: %v", err)
	}
	m.dropBriefs()
	m.resumeClones()
	if err := m.loadBoard(ctx); err != nil {
		return nil, err
	}
	halfDone := m.opt.Works.All()
	m.ready.Store(true)
	for _, j := range m.cutJobs {
		m.cleanWG.Go(func() { m.tellJob(m.cloneCtx, j.CategoryID, j.CleanJob) })
	}
	m.cleanWG.Go(func() { m.autoLoop(m.opt.AutoEvery) })
	m.cleanWG.Go(func() { m.cleanLoop(m.opt.CleanEvery) })
	m.cleanWG.Go(m.watchSleep)
	for _, id := range due {
		m.pumps.Go(func() { m.sendNext(id) })
	}
	m.cleanWG.Go(func() {
		// Nobody begins in a work that is being taken back or archived.
		m.recoverWorks(m.cloneCtx, halfDone)
		m.goOnInTurn(turns)
	})
	err = m.catchUp(ctx)
	for _, id := range missed {
		m.rested(id)
	}
	m.cleanWG.Go(func() { m.lineLoop(m.opt.LineEvery) })
	m.cleanWG.Go(func() { m.readLoop(m.opt.ReadEvery) })
	m.cleanWG.Go(func() {
		tick := time.NewTicker(m.opt.LineEvery)
		defer tick.Stop()
		for {
			select {
			case <-m.cloneCtx.Done():
				return
			case <-tick.C:
				m.callForgotten(m.cloneCtx)
				m.followWorks(m.cloneCtx)
			}
		}
	})
	m.cleanWG.Go(func() { m.awayLoop(m.opt.LineEvery) })
	return m, err
}

// showPaused lets the user see that a queue is held, and have it go on: it may have been waiting without that being said.
func (m *Manager) showPaused(ctx context.Context, t *task) error {
	if !t.paused {
		return nil
	}
	shown, err := m.opt.Store.QueueShownPaused(ctx, t.t.ID)
	if err != nil || shown {
		return err
	}
	return m.emitQueue(ctx, t)
}

// openRequests lists permission requests in the log that never got a permission_resolved event.
func openRequests(evs []protocol.Event) []string {
	var order []string
	open := map[string]bool{}
	for _, ev := range evs {
		switch ev.Type {
		case protocol.EventPermissionRequest:
			open[ev.RequestID] = true
			order = append(order, ev.RequestID)
		case protocol.EventPermissionResolved:
			delete(open, ev.RequestID)
		}
	}
	var out []string
	for _, rid := range order {
		if open[rid] {
			out = append(out, rid)
		}
	}
	return out
}

func (m *Manager) Subscribe(buffer int) (<-chan Notice, func()) {
	ch := make(chan Notice, buffer)
	m.subMu.Lock()
	m.subs[ch] = struct{}{}
	m.subMu.Unlock()
	return ch, func() {
		m.subMu.Lock()
		defer m.subMu.Unlock()
		if _, ok := m.subs[ch]; ok {
			delete(m.subs, ch)
			close(ch)
		}
	}
}

// broadcast never blocks: a subscriber that falls behind is dropped and has to reconnect with its last seq.
func (m *Manager) broadcast(n Notice) {
	if n.Task != nil {
		t := *n.Task
		m.quieted(&t)
		t.KeptBy, t.LineStop = m.keptBy(kinOf(t)), m.lineStop(t)
		t = m.withWork(context.Background(), t)
		n.Task = &t
	}
	m.subMu.Lock()
	defer m.subMu.Unlock()
	for ch := range m.subs {
		select {
		case ch <- n:
		default:
			delete(m.subs, ch)
			close(ch)
		}
	}
}

// emit records ev without the keys kept on this device. Caller holds t.mu.
func (m *Manager) emit(ctx context.Context, t *task, ev protocol.Event) error {
	evs, found := m.veil(t, ev)
	for _, ev := range evs {
		if err := m.record(ctx, t, ev); err != nil {
			return err
		}
	}
	return m.warn(ctx, t, found)
}

// record stores ev before broadcasting it, so every pushed event can be fetched again. Caller holds t.mu.
func (m *Manager) record(ctx context.Context, t *task, ev protocol.Event) error {
	ev.TaskID = t.t.ID
	stored, err := m.opt.Store.AppendEvent(ctx, ev)
	if err != nil {
		return err
	}
	t.t.LastSeq, t.t.UpdatedAt = stored.Seq, stored.TS
	t.t.ActiveAt = max(t.t.ActiveAt, stored.ActiveAt())
	m.broadcast(Notice{Event: &stored})
	m.minds(t, ev.Type)
	m.hear(ctx, t, stored)
	if ev.Type == protocol.EventTaskStarted || ev.Type == protocol.EventTaskFinished {
		m.countBackground(t)
	}
	if ev.Type == protocol.EventToolCall {
		m.edited(t, stored)
	}
	return nil
}

// countBackground tells clients when the number of steps running in the background changed. Caller holds t.mu.
func (m *Manager) countBackground(t *task) {
	n := t.backgroundCount()
	if n == t.t.BackgroundRunning {
		return
	}
	if n == 0 && !active(t) {
		m.maySayMore(t)
	}
	t.t.BackgroundRunning = n
	t.inBackground.Store(int32(n))
	snap := t.t
	m.broadcast(Notice{Task: &snap})
	m.settlePlace(t)
	m.fillSoon()
}

// setStatus persists the task and records the change in the log. Caller holds t.mu.
func (m *Manager) setStatus(ctx context.Context, t *task, s protocol.TaskStatus, lastErr string) error {
	return m.setState(ctx, t, s, lastErr, nil)
}

// setState also says what cut the turn off, if anything did. Caller holds t.mu.
func (m *Manager) setState(ctx context.Context, t *task, s protocol.TaskStatus, lastErr string, cut *protocol.CutOff) error {
	lastErr = m.hide(lastErr)
	if s == protocol.TaskRunning {
		m.begunIn(t)
	}
	if t.t.Status == s && t.t.LastError == lastErr && t.t.CutOff == nil && cut == nil {
		return nil
	}
	t.t.Status, t.t.LastError, t.t.CutOff = s, lastErr, cut
	// A task that starts working again must not stay hidden in the archive (decision 0055).
	if s == protocol.TaskRunning || s == protocol.TaskWaiting {
		t.t.Archived = false
	}
	if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventStatus, Status: s, Text: lastErr, Cut: cut != nil}); err != nil {
		return err
	}
	if !active(t) {
		m.rested(t.t.ID)
		m.cameToRest(ctx, t)
	}
	if err := m.saveTask(ctx, t); err != nil {
		return err
	}
	m.todoMoves(ctx, t)
	m.fillSoon()
	return nil
}

func (m *Manager) saveTask(ctx context.Context, t *task) error {
	saved, err := m.opt.Store.UpdateTask(ctx, t.t)
	if err != nil {
		return err
	}
	m.stored(t, saved)
	return nil
}

// stored takes over the row a change was written to and tells clients; what runs in the background is not in the row.
// Caller holds t.mu.
func (m *Manager) stored(t *task, saved protocol.Task) {
	saved.BackgroundRunning, saved.Waits = t.t.BackgroundRunning, t.t.Waits
	t.t = saved
	m.broadcast(Notice{Task: &saved})
	m.settlePlace(t)
}

func (m *Manager) get(id string) (*task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tasks[id]
	if !ok || t.deleting.Load() {
		return nil, ErrNotFound
	}
	return t, nil
}

// lock returns task id with its mu held. Everything that changes a task takes it this way, so once its deletion has begun
// nothing writes a row for it any more (decision 0129).
func (m *Manager) lock(id string) (*task, error) {
	t, err := m.get(id)
	if err != nil {
		return nil, err
	}
	if err := t.lock(); err != nil {
		return nil, err
	}
	return t, nil
}

// lockSettled is lock for a message of the user: it waits for a process that RelayFailed ends, which would take the
// message with it.
func (m *Manager) lockSettled(ctx context.Context, id string) (*task, error) {
	for {
		t, err := m.lock(id)
		if err != nil || !t.interrupting || !t.routeLost {
			return t, err
		}
		pumped := t.pumped
		t.mu.Unlock()
		select {
		case <-pumped:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// lock takes t.mu, or fails when t is being deleted; for work that let go of the lock in between.
func (t *task) lock() error {
	t.mu.Lock()
	if t.deleting.Load() {
		t.mu.Unlock()
		return ErrNotFound
	}
	return nil
}

func (m *Manager) Tasks(ctx context.Context) ([]protocol.Task, error) {
	list, err := m.opt.Store.Tasks(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		for i := range list {
			list[i].KeptBy = m.keptBy(kinOf(list[i]))
			list[i] = m.withWork(ctx, list[i])
		}
	}()
	m.mu.Lock()
	defer m.mu.Unlock()
	// One that is only just being made, or is being deleted, is stored but cannot be asked for: clients hear of it by itself.
	list = slices.DeleteFunc(list, func(x protocol.Task) bool { return m.tasks[x.ID] == nil })
	for i := range list {
		list[i].BackgroundRunning = int(m.tasks[list[i].ID].inBackground.Load())
		list[i].Waits = m.tasks[list[i].ID].waits.Load()
		m.quieted(&list[i])
		list[i].LineStop = m.lineStop(list[i])
	}
	return list, nil
}

func (m *Manager) Task(ctx context.Context, id string) (protocol.Task, error) {
	t, err := m.lock(id)
	if err != nil {
		return protocol.Task{}, err
	}
	defer t.mu.Unlock()
	got := t.t
	got.KeptBy = m.keptBy(t.kin)
	return m.withWork(ctx, got), nil
}

func (m *Manager) Events(ctx context.Context, id string, since int64, limit int) ([]protocol.Event, error) {
	if _, err := m.get(id); err != nil {
		return nil, err
	}
	return m.opt.Store.ClientEvents(ctx, id, since, limit)
}

func (m *Manager) EventsBefore(ctx context.Context, id string, before int64, limit int, carry bool) ([]protocol.Event, error) {
	if _, err := m.get(id); err != nil {
		return nil, err
	}
	return m.opt.Store.ClientEventsBefore(ctx, id, before, limit, carry)
}

// allowed checks p against the owner's whitelist, or for a shared user's task against what is shared with them now.
func (m *Manager) allowed(createdBy, p, base string) bool {
	if createdBy == "" {
		return m.opt.Workdirs.Allowed(p, base)
	}
	if m.opt.Shared == nil {
		return false
	}
	dirs, ok := m.opt.Shared(createdBy)
	return ok && workdirs.Within(p, base, dirs) && !m.inPrivateFolders(p, base)
}

// inPrivateFolders reports whether p is in a chat or worktree root, or any chat's or worktree task's folder: the owner may put those inside a share.
func (m *Manager) inPrivateFolders(p, base string) bool {
	m.chatMu.Lock()
	roots := append([]string{m.chatRoot(), m.worktreeRoot()}, m.chatDirs...)
	roots = append(roots, m.worktreeDirs...)
	m.chatMu.Unlock()
	roots = append(roots, m.opt.ChatRoot, m.opt.WorktreeRoot)
	return workdirs.Within(p, base, slices.DeleteFunc(roots, func(r string) bool { return r == "" }))
}

// taskAllows checks a path one of t's tools wants: the owner's chat has no allowlist unless its agent is borrowed
// (decision 0115), a chat or a worktree task may also use its own folder. Caller holds t.mu.
func (m *Manager) taskAllows(t *task, p string) bool {
	if t.t.Chat && m.ownAgent(t) {
		return true
	}
	if t.t.Chat && workdirs.Within(p, t.t.Workdir, []string{t.t.Workdir}) || m.seesPlace(t, p) {
		return true
	}
	return m.inOwnWorktree(t.t, p, t.t.Workdir) || m.allowed(t.t.CreatedBy, p, t.t.Workdir)
}

func (m *Manager) Create(ctx context.Context, req protocol.CreateTaskRequest) (protocol.Task, error) {
	return m.CreateAs(ctx, Creator{}, req)
}

// CreateAs creates a task on behalf of by; a shared user may only use the directories shared with them.
func (m *Manager) CreateAs(ctx context.Context, by Creator, req protocol.CreateTaskRequest) (protocol.Task, error) {
	// What the first of two has used up, such as its files and its branch, would look like a mistake in the second.
	if saw, err := m.opt.Store.SawClientMsg(ctx, "", req.ClientMsgID); err != nil {
		return protocol.Task{}, err
	} else if saw && req.TodoDeviceID == "" {
		return protocol.Task{}, ErrDuplicate
	}
	if req.TodoID == "" {
		return m.create(ctx, by, req, lineage{})
	}
	if by.UserID != "" {
		return protocol.Task{}, ErrBoardOwnerOnly
	}
	if req.TodoDeviceID != "" && req.TodoDeviceID != m.self() {
		return m.createMoved(ctx, by, req)
	}
	_, placed, err := m.holdTodo(ctx, req.TodoID, true)
	if err != nil {
		return protocol.Task{}, err
	}
	t, err := m.create(ctx, by, req, lineage{})
	placed(t.ID)
	return t, err
}

// lineage is how a task came about when the user did not ask for it themselves.
type lineage struct {
	parent string
	role   protocol.TaskRole
	// device is where parent is when that is another one, and giver then what it is for.
	device string
	giver  protocol.TaskRole
	from   []protocol.MessageFrom
	// category is that of the boss it works for, when that is not the one the project belongs to.
	category string
	// title is what it is about, when the prompt does not begin with it.
	title string
	// id is the one it is to have, when that was settled before.
	id string
	// at is where in a work it is to be.
	at *workSpot
}

func (m *Manager) create(ctx context.Context, by Creator, req protocol.CreateTaskRequest, born lineage) (protocol.Task, error) {
	m.making.Add(1)
	defer m.making.Add(-1)
	prompt := strings.TrimSpace(req.Prompt)
	switch {
	case prompt == "" && len(req.AttachmentIDs) == 0:
		return protocol.Task{}, &UserError{"请先写下要做的事或添加附件"}
	case !req.PermissionMode.Valid():
		return protocol.Task{}, &UserError{"不认识的权限档位"}
	case req.ClientMsgID == "":
		return protocol.Task{}, &UserError{"缺少 client_msg_id"}
	}
	if req.Chat {
		switch {
		case req.Workdir != "":
			return protocol.Task{}, &UserError{"对话不需要选择项目"}
		case req.Worktree != nil:
			return protocol.Task{}, &UserError{"对话不能新建 worktree"}
		case by.UserID != "":
			return protocol.Task{}, ErrChatOwnerOnly
		case m.chatRoot() == "":
			return protocol.Task{}, &UserError{"这台设备不支持对话"}
		}
	} else if fi, err := os.Stat(req.Workdir); err != nil || !fi.IsDir() || !m.allowed(by.UserID, req.Workdir, "") {
		return protocol.Task{}, &UserError{"这个目录不在允许的工作目录里：" + req.Workdir}
	}
	if _, ok := m.adapters[req.Agent]; !ok {
		return protocol.Task{}, &UserError{"不支持这个 Agent"}
	}
	if err := checkEffort(req.Agent, req.Effort); err != nil {
		return protocol.Task{}, err
	}
	agentDevice := strings.TrimSpace(req.AgentDeviceID)
	if m.opt.SelfDeviceID != nil && agentDevice == m.opt.SelfDeviceID() {
		agentDevice = ""
	}
	category := ""
	if !req.Chat {
		category = m.categoryOfProject(m.projectOf(req.Workdir))
	}
	works := kin{place: req.Workdir}
	if born.category != "" && born.category != category && m.looksAfter(born.category, m.projectOf(req.Workdir)) {
		category, works.category = born.category, born.category
	}
	if req.Chat {
		works.place = ""
	}
	if err := m.beyond(works, agentDevice, ""); err != nil {
		return protocol.Task{}, err
	}
	providerID := strings.TrimSpace(req.ProviderID)
	begun := works
	begun.owner, begun.role, begun.parent, begun.parentDevice, begun.parentRole = by.UserID == "", born.role, born.parent, born.device, born.giver
	if err := m.beyondLimitOn(begun, req.Agent, providerID, agentDevice); err != nil {
		return protocol.Task{}, err
	}
	if providerID != "" {
		// A provider task always runs its agent here (decision 0107): the model requests are what travels.
		if agentDevice != "" {
			return protocol.Task{}, &UserError{"选了模型供应商的任务，Agent 只能在这台设备上运行"}
		}
		if err := m.providerUsable(ctx, by, req.Agent, providerID, category); err != nil {
			return protocol.Task{}, err
		}
	}
	if agentDevice != "" && m.opt.RemoteAgent == nil {
		return protocol.Task{}, &UserError{"这台设备还没有登录，不能使用其他设备上的 Agent"}
	}
	ad, err := m.adapterOf(ctx, req.Agent, agentDevice, by.UserID)
	if err != nil {
		return protocol.Task{}, err
	}
	staged, err := m.checkStagingAttachments(ctx, by, req.AttachmentIDs)
	if err != nil {
		return protocol.Task{}, err
	}
	var wt worktreePlan
	if req.Worktree != nil {
		if wt, err = m.planWorktree(ctx, by, req.Workdir, *req.Worktree); err != nil {
			return protocol.Task{}, err
		}
	}
	fresh, err := m.opt.Store.ClaimClientMsg(ctx, "", req.ClientMsgID)
	if err != nil {
		return protocol.Task{}, err
	}
	if !fresh {
		return protocol.Task{}, ErrDuplicate
	}
	// abandon fails a request that never became a task: the same client_msg_id may try again.
	undo := func() {}
	id := cmp.Or(born.id, "t_"+randHex(12))
	abandon := func(err error) (protocol.Task, error) {
		undo()
		m.letPlace(id)
		return protocol.Task{}, errors.Join(err, m.opt.Store.ReleaseClientMsg(ctx, "", req.ClientMsgID))
	}
	t := &task{pending: map[string]pendingReq{}, t: protocol.Task{
		ID: id, Title: cmp.Or(title(born.title), taskTitle(prompt, staged)), Agent: req.Agent, Workdir: req.Workdir,
		PermissionMode: req.PermissionMode, Status: protocol.TaskRunning, AgentSessionID: newUUID(), Model: req.Model, PlanMode: req.Plan,
		CreatedBy: by.UserID, CreatedByName: by.Name, AgentDeviceID: agentDevice, ProviderID: providerID,
		Effort: req.Effort, ParentTaskID: born.parent, ParentDeviceID: born.device, ParentRole: born.giver, Role: born.role, CategoryID: works.category,
	}, firstFrom: born.from}
	if req.Chat {
		dir, err := m.makeChatDir(t.t.ID)
		if err != nil {
			return abandon(err)
		}
		m.chatMu.Lock()
		m.chatDirs = append(m.chatDirs, dir)
		m.chatMu.Unlock()
		t.t.Workdir, t.t.Chat = dir, true
	} else if req.Worktree != nil {
		if err := makeWorktree(ctx, wt); err != nil {
			return abandon(err)
		}
		undo = func() { undoWorktree(wt) }
		m.chatMu.Lock()
		m.worktreeDirs = append(m.worktreeDirs, wt.dir)
		m.chatMu.Unlock()
		t.t.Workdir, t.t.WorktreeOf, t.t.Branch, t.t.WorktreeBase = wt.dir, wt.project, wt.branch, wt.base
		for _, r := range wt.repos {
			t.t.WorktreeRepos = append(t.t.WorktreeRepos, protocol.TaskRepo{Name: r.name, Base: r.base})
		}
	}
	if p := born.at; p != nil {
		if t.t.Workdir = p.place.Project; p.place.How == protocol.WorkCopy {
			t.t.Workdir, t.t.WorktreeOf, t.t.Branch, t.t.WorktreeBase, t.t.WorktreeRepos = p.place.Dir, p.place.Project, p.place.Branch, p.place.Base, p.place.Repos
		}
	}
	m.know(t)
	if w := m.opt.Works.Take(id, realOrClean(t.t.Workdir), false); w != nil {
		return m.createWaiting(ctx, t, prompt, staged, born.from, abandon)
	}
	if proj, script := m.taskInitScript(t.t); !t.t.Chat && script != "" && !req.SkipInitScript {
		return m.createWithInit(ctx, t, prompt, staged, proj, script, abandon)
	}
	spec, release, err := m.spec(ctx, t, false)
	if err != nil {
		why := notStarted(t, err)
		if t.t.Chat {
			_ = os.Remove(t.t.Workdir)
		}
		return abandon(&UserError{why})
	}
	if err := m.withExtensions(ctx, t, &spec, false); err != nil {
		release()
		if t.t.Chat {
			_ = os.Remove(t.t.Workdir)
		}
		return abandon(err)
	}
	sess, err := ad.Start(ctx, spec)
	if err != nil {
		why := notStarted(t, err)
		if errors.Is(err, agent.ErrNotImplemented) {
			why = "这个 Agent 还不能用来创建任务"
		}
		release()
		if t.t.Chat {
			_ = os.Remove(t.t.Workdir)
		}
		return abandon(&UserError{why})
	}
	adoptSessionID(t, sess)
	created, err := m.store(ctx, t)
	if err != nil {
		_ = sess.Close()
		release()
		return abandon(err)
	}
	refs, err := m.claimStagingAttachments(ctx, staged, created.ID)
	if err != nil {
		_ = sess.Close()
		release()
		m.letPlace(id)
		return protocol.Task{}, err
	}
	t.t = created
	t.mu.Lock()
	defer t.mu.Unlock()
	m.mu.Lock()
	m.tasks[t.t.ID] = t
	m.mu.Unlock()
	snap := t.t
	m.broadcast(Notice{Task: &snap})
	m.noteSkipped(ctx, t, spec.Extensions)
	m.noteMemory(ctx, t, true)
	m.attach(t, sess, release)
	// It took its folder above.
	t.taking = true
	if err := m.send(ctx, t, prompt, refs, born.from...); err != nil {
		var held *heldError
		if errors.As(err, &held) {
			// Its folder became one of a work in this very moment.
			if err := m.setStatus(ctx, t, protocol.TaskIdle, ""); err != nil {
				return protocol.Task{}, err
			}
			err = m.queueFirst(ctx, t, prompt, refs, born.from)
			return t.t, err
		}
		return protocol.Task{}, err
	}
	return t.t, nil
}

// createWaiting stores a task whose folder another task is changing: what it is to begin with is queued for it.
func (m *Manager) createWaiting(ctx context.Context, t *task, prompt string, staged []store.AttachmentRecord, from []protocol.MessageFrom, abandon func(error) (protocol.Task, error)) (protocol.Task, error) {
	t.t.Status = protocol.TaskIdle
	created, err := m.store(ctx, t)
	if err != nil {
		return abandon(err)
	}
	refs, err := m.claimStagingAttachments(ctx, staged, created.ID)
	if err != nil {
		m.letPlace(created.ID)
		return protocol.Task{}, err
	}
	t.t, t.waitsPlace = created, true
	t.mu.Lock()
	defer t.mu.Unlock()
	m.mu.Lock()
	m.tasks[t.t.ID] = t
	m.mu.Unlock()
	snap := t.t
	m.broadcast(Notice{Task: &snap})
	if err := m.queueFirst(ctx, t, prompt, refs, from); err != nil {
		return protocol.Task{}, err
	}
	if w := m.opt.Works.WaitOf(t.t.ID); w != nil {
		m.pumps.Go(func() { m.sayAgainOf(w.By) })
	}
	// The folder may have become free before anyone knew of t, and those that waited been called then.
	m.pumps.Go(func() { m.tryTurn(created.ID) })
	return t.t, nil
}

// store keeps a new task, and that it owes word on its work to the one that gave it.
func (m *Manager) store(ctx context.Context, t *task) (protocol.Task, error) {
	created, err := m.opt.Store.CreateTask(ctx, t.t)
	if err == nil && t.t.ParentTaskID != "" {
		err = m.opt.Store.SetOwed(ctx, t.t.ID)
	}
	return created, err
}

// createWithInit stores the task and runs the init script; the agent starts once it succeeds.
func (m *Manager) createWithInit(ctx context.Context, t *task, prompt string, staged []store.AttachmentRecord, proj protocol.Project, script string, abandon func(error) (protocol.Task, error)) (protocol.Task, error) {
	created, err := m.store(ctx, t)
	if err != nil {
		return abandon(err)
	}
	refs, err := m.claimStagingAttachments(ctx, staged, created.ID)
	if err != nil {
		m.letPlace(created.ID)
		return protocol.Task{}, err
	}
	t.t, t.firstPending, t.firstPrompt, t.firstAttachments = created, true, prompt, refs
	t.mu.Lock()
	defer t.mu.Unlock()
	m.mu.Lock()
	m.tasks[t.t.ID] = t
	m.mu.Unlock()
	snap := t.t
	m.broadcast(Notice{Task: &snap})
	if err := m.startInit(ctx, t, proj, script); err != nil {
		return protocol.Task{}, err
	}
	return t.t, nil
}

// Send delivers a follow-up message, restarting the agent with --resume when its process is gone.
// In queue mode during a turn the message is held instead and sent when the turn ends normally.
func (m *Manager) Send(ctx context.Context, id string, req protocol.SendMessageRequest) (protocol.SendMessageResponse, error) {
	var none protocol.SendMessageResponse
	text := strings.TrimSpace(req.Text)
	switch {
	case text == "" && len(req.AttachmentIDs) == 0:
		return none, &UserError{"消息不能为空"}
	case req.ClientMsgID == "":
		return none, &UserError{"缺少 client_msg_id"}
	case req.Mode != "" && req.Mode != protocol.SendQueue && req.Mode != protocol.SendSteer:
		return none, &UserError{"mode 只能是 queue 或 steer"}
	}
	t, err := m.lockSettled(ctx, id)
	if err != nil {
		return none, err
	}
	defer t.mu.Unlock()
	if chatArchived(t) {
		return none, ErrChatArchived
	}
	if err := m.stays(t); err != nil {
		return none, err
	}
	t.wakes, t.retries = 0, 0
	if err := m.restoreInit(ctx, t); err != nil {
		return none, err
	}
	if t.userStopped() {
		if err := m.unstop(ctx, t); err != nil {
			return none, err
		}
	}
	// Before the first message reaches the agent only queueing is possible (decision 0040).
	initPending := t.firstPending
	// A turn that is being stopped would take it down with it: it waits for the end of that, and goes out then.
	ending := t.interrupting
	queue := ending || req.Mode == protocol.SendQueue && (active(t) || initPending)
	waits := false
	if !queue {
		if err := initBlocked(t); err != nil {
			return none, err
		}
		if t.t.Status == protocol.TaskWaiting {
			return none, ErrWaiting
		}
		defer m.notBegunIn(t)
		free, err := m.inPlace(ctx, t)
		if err != nil {
			return none, err
		}
		// Another task is changing its folder: it goes out as soon as that is over.
		waits = !free
		queue = waits
	}
	refs, err := m.resolveTaskAttachments(ctx, id, req.AttachmentIDs)
	if err != nil {
		return none, err
	}
	fresh, err := m.opt.Store.ClaimClientMsg(ctx, id, req.ClientMsgID)
	if err != nil || !fresh {
		return none, err
	}
	// A message the task did not take frees its client_msg_id, so sending it again is not taken for a duplicate.
	untaken := func(err error) error {
		if err == nil {
			return nil
		}
		return errors.Join(err, m.opt.Store.ReleaseClientMsg(ctx, id, req.ClientMsgID))
	}
	if queue {
		q, err := m.opt.Store.Enqueue(ctx, id, "q_"+randHex(8), text, refs...)
		if err != nil {
			return none, untaken(err)
		}
		// A failed or interrupted init script holds the queue until it is rerun.
		if initPending && !active(t) {
			t.paused = true
		}
		if ending || waits {
			t.next = append(t.next, q.ID)
		}
		return protocol.SendMessageResponse{Queued: &q}, m.emitQueue(ctx, t)
	}
	if t.forkInit {
		t.forkInit = false
		if proj, script := m.taskInitScript(t.t); script != "" {
			t.firstPending, t.firstPrompt, t.firstAttachments = true, text, refs
			return none, untaken(m.startInit(ctx, t, proj, script))
		}
	}
	err = m.deliver(ctx, t, text, refs)
	var held *heldError
	if errors.As(err, &held) {
		// It was let in, and the folder was shut before it got anywhere.
		q, err := m.opt.Store.Enqueue(ctx, id, "q_"+randHex(8), text, refs...)
		if err != nil {
			return none, untaken(err)
		}
		t.next = append(t.next, q.ID)
		return protocol.SendMessageResponse{Queued: &q}, m.emitQueue(ctx, t)
	}
	return none, untaken(err)
}

// adapterOf picks the local adapter, or one that hosts the agent on deviceID.
func (m *Manager) adapterOf(ctx context.Context, kind protocol.AgentKind, deviceID, onBehalfOf string) (agent.Adapter, error) {
	if deviceID == "" {
		ad, ok := m.adapters[kind]
		if !ok {
			return nil, &UserError{"不支持这个 Agent"}
		}
		return ad, nil
	}
	if m.opt.RemoteAgent == nil {
		return nil, &UserError{"这台设备还没有登录，不能使用其他设备上的 Agent"}
	}
	ad, err := m.opt.RemoteAgent(ctx, deviceID, kind, onBehalfOf)
	if err != nil {
		return nil, &UserError{err.Error()}
	}
	return ad, nil
}

// start launches the task's agent, here or on its agent device; release frees what the start borrowed once the process
// is gone. Caller holds t.mu.
func (m *Manager) start(ctx context.Context, t *task, resume bool) (agent.Session, func(), error) {
	if t.t.WorktreeOf != "" && !m.allowed(t.t.CreatedBy, t.t.WorktreeOf, "") {
		return nil, nil, ErrProjectGone
	}
	// Before model requests were relayed the agent was hosted on the device holding the key; started here, such a task
	// would quietly use this device's subscription.
	if t.t.ProviderID != "" && t.t.AgentDeviceID != "" {
		return nil, nil, errors.New("这个任务用的是旧的借用方式，请新建一个任务")
	}
	m.renewLogin(t)
	if err := m.stays(t); err != nil {
		return nil, nil, err
	}
	ad, err := m.adapterOf(ctx, t.t.Agent, t.t.AgentDeviceID, t.t.CreatedBy)
	if err != nil {
		return nil, nil, err
	}
	// Before the agent is told: what changes meanwhile is news to it.
	knew := m.projectsKey(t.kin)
	spec, release, err := m.spec(ctx, t, resume)
	if err != nil {
		return nil, nil, err
	}
	t.anew, t.unsaid, t.copied = false, nil, false
	id := t.t.AgentSessionID
	if resume {
		if resume, err = m.hasBegun(ctx, t, ad, &spec); err != nil {
			release()
			return nil, nil, err
		}
		spec.Resume, t.anew = resume, !resume
	}
	home := t.t.AgentHome
	if err := m.withExtensions(ctx, t, &spec, resume); err != nil {
		release()
		return nil, nil, err
	}
	from, at, err := m.opt.Store.PendingFork(ctx, t.t.ID)
	if err != nil {
		release()
		return nil, nil, err
	}
	switch {
	case t.copied:
	// A rewind to the first turn starts the conversation over.
	case from != "" && at == "":
		spec.Resume = false
	case from != "":
		spec.ForkFrom, spec.ForkAt, spec.Resume = from, at, false
	}
	sess, err := ad.Start(ctx, spec)
	if err != nil {
		release()
		return nil, nil, err
	}
	t.stale, t.knew = false, knew
	t.forking = from != ""
	m.noteSkipped(ctx, t, spec.Extensions)
	m.noteMemory(ctx, t, !resume)
	if adoptSessionID(t, sess) || spec.AgentHome != home || t.t.AgentSessionID != id {
		if err := m.saveTask(ctx, t); err != nil {
			_ = sess.Close()
			release()
			return nil, nil, err
		}
	}
	return sess, release, nil
}

// adoptSessionID keeps the conversation ID an agent assigned itself (agy), so a later start resumes it.
func adoptSessionID(t *task, sess agent.Session) bool {
	p, ok := sess.(agent.SessionIDProvider)
	if !ok || p.SessionID() == "" || p.SessionID() == t.t.AgentSessionID {
		return false
	}
	t.t.AgentSessionID = p.SessionID()
	return true
}

// providerUsable checks that a new task of category can run here on providerID: its route resolves and passes no device
// the category is not for, and it is neither off nor broken.
func (m *Manager) providerUsable(ctx context.Context, by Creator, kind protocol.AgentKind, providerID, category string) error {
	switch {
	case by.UserID != "":
		return &UserError{"模型供应商只能设备主人自己使用"}
	case kind != protocol.AgentClaudeCode:
		return &UserError{"模型供应商目前只支持 Claude Code"}
	case m.opt.Provider == nil:
		return &UserError{"这台设备还没有登录，不能使用模型供应商"}
	}
	route, err := m.opt.Provider(ctx, "", providerID, nil)
	if err != nil {
		return &UserError{err.Error()}
	}
	if !protocol.Speaks(route.Protocols, protocol.ProtocolAnthropic) {
		return &UserError{"这个供应商不支持 Claude Code 使用的协议，请换一个"}
	}
	return m.outside(category, "", route.ViaDeviceID)
}

// spec is the session spec for the next start and what to release once its process is gone; a provider task reads its
// route again, since keys and routes may change between turns.
func (m *Manager) spec(ctx context.Context, t *task, resume bool) (agent.SessionSpec, func(), error) {
	t.remembers = m.remembers(ctx, t)
	spec, release, err := m.routedSpec(ctx, t, resume)
	if err != nil {
		return spec, nothing, err
	}
	release = m.offerBrief(ctx, t, &spec, release)
	return spec, release, nil
}

func (m *Manager) routedSpec(ctx context.Context, t *task, resume bool) (agent.SessionSpec, func(), error) {
	spec := m.specOf(t, resume)
	if t.t.AgentDeviceID == "" {
		lookup := t.t.Workdir
		switch {
		case t.t.Chat:
			lookup = ""
		case t.t.WorktreeOf != "":
			lookup = t.t.WorktreeOf
		}
		baseEnv, err := m.prepareAgentEnv(ctx, t.t.Agent, t.t.Workdir, lookup, m.withPlain(t))
		if err != nil {
			return spec, nothing, err
		}
		spec.BaseEnv = baseEnv
		m.offerEnv(t, &spec)
	}
	t.switchTo = nil
	if t.t.ProviderID == "" {
		return spec, nothing, nil
	}
	if m.opt.Provider == nil {
		return spec, nothing, errors.New("这台设备还没有登录，不能使用模型供应商")
	}
	env := spec.BaseEnv
	if env == nil {
		env = os.Environ()
	}
	route, err := m.opt.Provider(ctx, t.t.ID, t.t.ProviderID, env)
	if err != nil {
		return spec, nothing, err
	}
	err = m.beyond(t.kin, "", route.ViaDeviceID)
	if err == nil {
		err = m.beyondLimitAt(t.kin, protocol.SourceOf(t.t.Agent, t.t.ProviderID), route.Host)
	}
	if err != nil {
		if route.Release != nil {
			route.Release()
		}
		return spec, nothing, err
	}
	spec.Env, spec.CustomProvider = route.Env, true
	if route.Switch != nil {
		route.Switch(t.t.ProviderID, t.t.Model)
		t.switchTo = route.Switch
	}
	if route.Release == nil {
		return spec, nothing, nil
	}
	return spec, route.Release, nil
}

// nothing is the release of a start that borrowed nothing, so no caller has to check for one.
func nothing() {}

func (m *Manager) specOf(t *task, resume bool) agent.SessionSpec {
	spec := agent.SessionSpec{SessionID: t.t.AgentSessionID, Resume: resume, Workdir: t.t.Workdir, Model: t.t.Model,
		Effort: t.t.Effort, Plan: t.t.PlanMode, Guard: m.opt.Guard}
	if m.opt.AgentProcess != nil {
		id := t.t.ID
		spec.OnProcess = func(pid int) func() { return m.opt.AgentProcess(pid, id) }
	}
	if t.t.AgentDeviceID == "" {
		spec.ToolsConfig = m.toolsConfig(t)
	}
	if t.kin.bossy() {
		spec.DisallowedTools = bossNever
	} else if m.opt.Works.Needs(t.t.ID, realOrClean(t.t.Workdir)) {
		// With these Claude Code goes on by itself later, when the folder may be another task's.
		spec.DisallowedTools = append(slices.Clone(spec.DisallowedTools), "ScheduleWakeup", "CronCreate")
	}
	return spec
}

func active(t *task) bool {
	return t.t.Status == protocol.TaskRunning || t.t.Status == protocol.TaskWaiting
}

// deliver starts a turn with text and attachments, restarting the agent when its process is gone. Caller holds t.mu.
func (m *Manager) deliver(ctx context.Context, t *task, text string, refs []protocol.AttachmentRef, from ...protocol.MessageFrom) error {
	defer m.notBegunIn(t)
	if err := m.occupy(ctx, t); err != nil {
		return err
	}
	// Checked for a process that is still up, too: the rule may have changed since it started.
	if err := m.stays(t); err != nil {
		_ = m.emit(ctx, t, protocol.Event{Type: protocol.EventError, Text: err.Error(), LimitOf: offLimits(err)})
		_ = m.setStatus(ctx, t, protocol.TaskError, err.Error())
		return err
	}
	if err := m.rouse(ctx, t); err != nil {
		var folder *ChatFolderError
		if errors.As(err, &folder) {
			return err
		}
		why := notStarted(t, err)
		_ = m.emit(ctx, t, protocol.Event{Type: protocol.EventError, Text: why, LimitOf: offLimits(err)})
		_ = m.setStatus(ctx, t, protocol.TaskError, why)
		return &UserError{why}
	}
	return m.send(ctx, t, text, refs, from...)
}

// rouse has t's agent there to be sent something, starting it when its process is gone. Caller holds t.mu.
func (m *Manager) rouse(ctx context.Context, t *task) error {
	if t.sess != nil && !active(t) && !t.backgroundRunning() && (t.stale || m.projectsKey(t.kin) != t.knew) {
		old := m.detach(t)
		go old.Close()
	}
	if t.sess != nil {
		return nil
	}
	if t.t.Chat {
		// The user may have deleted the folder; the agent cannot start without its working directory.
		if err := os.MkdirAll(t.t.Workdir, 0o700); err != nil {
			return &ChatFolderError{err}
		}
	}
	sess, release, err := m.launch(ctx, t)
	if err != nil {
		return err
	}
	m.attach(t, sess, release)
	return nil
}

// RelayFailed ends the process of a running task whose model requests can no longer go the way it started, showing why;
// the next message starts it again on the route there is now (decision 0107).
func (m *Manager) RelayFailed(ctx context.Context, id, why string) error {
	t, err := m.lock(id)
	if err != nil {
		return err
	}
	defer t.mu.Unlock()
	if t.sess == nil || (t.t.Status != protocol.TaskRunning && t.t.Status != protocol.TaskWaiting) {
		return ErrNotRunning
	}
	if t.interrupting {
		return nil
	}
	// What the user took away is not a way that was lost: nothing is to go on by itself.
	t.interrupting, t.interruptWhy, t.routeLost = true, why, m.beyondOwn(t.kin, t.t) == nil
	if err := m.setStatus(ctx, t, protocol.TaskRunning, ""); err != nil {
		return err
	}
	// Close waits for the process, whose pump needs t.mu.
	go t.sess.Close()
	return nil
}

// emitQueue records the task's current queue; an emptied queue is no longer paused. Caller holds t.mu.
func (m *Manager) emitQueue(ctx context.Context, t *task) error {
	q, err := m.opt.Store.Queue(ctx, t.t.ID)
	if err != nil {
		return err
	}
	if len(q) == 0 {
		t.paused = false
		m.noLongerWaits(t)
	}
	for _, x := range q {
		withoutSaid(x.From)
	}
	return m.emit(ctx, t, protocol.Event{Type: protocol.EventQueue, Queue: q, QueuePaused: t.paused})
}

// pauseQueue holds a non-empty queue after a turn that did not end normally. Caller holds t.mu.
func (m *Manager) pauseQueue(ctx context.Context, t *task) error {
	if t.paused {
		return nil
	}
	q, err := m.opt.Store.Queue(ctx, t.t.ID)
	if err != nil || len(q) == 0 {
		return err
	}
	t.paused = true
	return m.emitQueue(ctx, t)
}

// advance sends the first queued message as a new turn unless the queue is paused. While riftd stops, the agent is going
// and would not get it: the next riftd sends it. Caller holds t.mu.
func (m *Manager) advance(ctx context.Context, t *task) error {
	if t.paused || m.closing.Load() {
		return nil
	}
	q, err := m.opt.Store.Queue(ctx, t.t.ID)
	if err != nil || len(q) == 0 {
		return err
	}
	defer m.notBegunIn(t)
	// One that waits for its folder keeps its queue as it is, not paused: takeTurns has it go on.
	if ok, err := m.inPlace(ctx, t); !ok {
		return err
	}
	return m.deliverQueued(ctx, t, q[0])
}

// deliverQueued hands a queued message to the agent and takes it out of the queue once the agent has it: one the
// agent does not take stays where it was, and the queue is paused as after any turn that did not end well.
// Caller holds t.mu.
func (m *Manager) deliverQueued(ctx context.Context, t *task, q protocol.QueuedMessage) error {
	defer m.notBegunIn(t)
	if ok, err := m.inPlace(ctx, t); err != nil {
		return err
	} else if !ok {
		if !slices.Contains(t.next, q.ID) {
			t.next = append(t.next, q.ID)
		}
		return m.emitQueue(ctx, t)
	}
	if begun, err := m.beginQueued(ctx, t, q); begun || err != nil {
		return err
	}
	// What was owed for it may have been settled while it waited for the user, with word that the task was stopped.
	if by := t.askersIn(q.From); len(by) > 0 {
		if err := m.reportFirst(ctx, t, by); err != nil {
			return err
		}
		if err := m.owes(ctx, t); err != nil {
			return err
		}
	}
	withoutSaid(q.From)
	if err := m.deliver(ctx, t, q.Text, q.Attachments, q.From...); err != nil {
		var held *heldError
		if errors.As(err, &held) {
			if !slices.Contains(t.next, q.ID) {
				t.next = append(t.next, q.ID)
			}
			return m.emitQueue(ctx, t)
		}
		return errors.Join(err, m.pauseQueue(ctx, t))
	}
	if _, err := m.opt.Store.Dequeue(ctx, t.t.ID, q.ID); err != nil {
		return err
	}
	return m.emitQueue(ctx, t)
}

// withoutSaid leaves out what only the queue needs to know: the text has the words already.
func withoutSaid(from []protocol.MessageFrom) {
	for i := range from {
		from[i].Said = nil
	}
}

// EditQueued replaces the text of a message that is still queued.
func (m *Manager) EditQueued(ctx context.Context, id, qid, text string) error {
	text = strings.TrimSpace(text)
	t, err := m.lock(id)
	if err != nil {
		return err
	}
	defer t.mu.Unlock()
	q, err := m.opt.Store.Queued(ctx, id, qid)
	if errors.Is(err, store.ErrNotFound) {
		return ErrQueuedGone
	} else if err != nil {
		return err
	}
	if text == "" && len(q.Attachments) == 0 {
		return &UserError{"消息不能为空"}
	}
	for i := range q.From {
		q.From[i].Edited = q.From[i].Edited || text != q.Text
	}
	if err := m.opt.Store.EditQueued(ctx, id, qid, text, q.From...); errors.Is(err, store.ErrNotFound) {
		return ErrQueuedGone
	} else if err != nil {
		return err
	}
	return m.emitQueue(ctx, t)
}

// WithdrawQueued removes a queued message so it is never sent and cleans up any unreferenced attachments.
func (m *Manager) WithdrawQueued(ctx context.Context, id, qid string) error {
	t, err := m.lock(id)
	if err != nil {
		return err
	}
	defer t.mu.Unlock()
	return m.withdraw(ctx, t, qid)
}

// withdraw is WithdrawQueued for a caller that holds t.mu.
func (m *Manager) withdraw(ctx context.Context, t *task, qid string) error {
	q, err := m.opt.Store.Dequeue(ctx, t.t.ID, qid)
	if errors.Is(err, store.ErrNotFound) {
		return ErrQueuedGone
	} else if err != nil {
		return err
	}
	t.userTook(qid)
	m.cleanupUnreferencedAttachments(ctx, t.t.ID, q.Attachments)
	return m.emitQueue(ctx, t)
}

// SteerQueued takes a message out of the queue and hands it to the agent now.
func (m *Manager) SteerQueued(ctx context.Context, id, qid string) error {
	t, err := m.lockSettled(ctx, id)
	if err != nil {
		return err
	}
	defer t.mu.Unlock()
	return m.steer(ctx, t, qid, false)
}

// steer is SteerQueued for a caller that holds t.mu; bySender means that whoever wrote the message wants it said now,
// which the conversation shows.
func (m *Manager) steer(ctx context.Context, t *task, qid string, bySender bool) error {
	if chatArchived(t) {
		return ErrChatArchived
	}
	if err := m.restoreInit(ctx, t); err != nil {
		return err
	}
	if err := initBlocked(t); err != nil {
		return err
	}
	if t.t.Status == protocol.TaskWaiting {
		return ErrWaiting
	}
	q, err := m.opt.Store.Queued(ctx, t.t.ID, qid)
	if errors.Is(err, store.ErrNotFound) {
		return ErrQueuedGone
	} else if err != nil {
		return err
	}
	if t.interrupting {
		if !slices.Contains(t.next, qid) {
			t.next = append(t.next, qid)
		}
		return nil
	}
	for i := range q.From {
		q.From[i].Steered = bySender
	}
	t.pressing = t.pressing || bySender
	err = m.deliverQueued(ctx, t, q)
	t.pressing = t.pressing && t.unheard
	return err
}

// ResumeQueue lifts the pause; when no turn is running the first queued message goes out now.
func (m *Manager) ResumeQueue(ctx context.Context, id string) error {
	t, err := m.lock(id)
	if err != nil {
		return err
	}
	defer t.mu.Unlock()
	if chatArchived(t) {
		return ErrChatArchived
	}
	if err := m.restoreInit(ctx, t); err != nil {
		return err
	}
	if err := initBlocked(t); err != nil {
		return err
	}
	if !t.paused {
		return nil
	}
	t.paused, t.retries = false, 0
	if err := errors.Join(m.unstop(ctx, t), m.emitQueue(ctx, t)); err != nil {
		return err
	}
	if active(t) {
		return nil
	}
	return m.advance(ctx, t)
}

// send is called with t.mu held and t.sess set.
func (m *Manager) send(ctx context.Context, t *task, text string, refs []protocol.AttachmentRef, from ...protocol.MessageFrom) error {
	t.byOthers = !byUser(from)
	if len(from) == 0 {
		t.said, t.sent = text, refs
	}
	told := protocol.QuotesForAgent(m.checkRefs(t.kin, text))
	if len(from) > 0 {
		told = protocol.NoQuotes(shorter(from, text))
	}
	if c := t.t.CutOff; c != nil {
		evs, err := m.opt.Store.Events(ctx, t.t.ID, 0, 0)
		if err != nil {
			return err
		}
		_, open := lastTurn(evs)
		told = m.cutContext(c.Cause, open) + "\n【下面是这次的消息】\n" + told
	}
	if note := t.unfinished(); note != "" && len(from) > 0 {
		told = note + "\n\n" + told
	}
	if t.aside {
		told += "\n\n" + goesOnBehind
	}
	return m.hand(ctx, t, protocol.Event{Type: protocol.EventUserMessage, Text: text, Attachments: refs, From: from}, told)
}

// hand starts a turn with ev, which the conversation shows, and text, which the agent gets. Caller holds t.mu; t.sess is
// set.
func (m *Manager) hand(ctx context.Context, t *task, ev protocol.Event, text string) error {
	defer m.notBegunIn(t)
	// Whoever calls it asked before, so as not to start an agent for nothing; this is what counts.
	if err := m.occupy(ctx, t); err != nil {
		return err
	}
	before, files, err := m.tellBefore(ctx, t)
	if err != nil {
		if t.sess != nil && !active(t) {
			m.armIdle(t, t.sess)
		}
		return err
	}
	text, ev.Handover = before+text, files
	if t.idle != nil {
		t.idle.Stop()
	}
	if err := m.unstop(ctx, t); err != nil {
		return err
	}
	if t.hush != nil {
		// It was for what was sent before.
		t.hush.Stop()
		t.hush = nil
	}
	m.begins(t)
	t.hearing = false
	t.silent, t.leftover, t.told = true, false, false
	into := active(t)
	text, refs := t.withUnsaid(text, ev.Attachments, func(msg string) string { return m.checkRefs(t.kin, msg) })
	atts, err := m.agentAttachments(ctx, t.t.ID, refs)
	if err != nil {
		return err
	}
	// Claude Code keeps its file checkpoint for the message under this id, which a rewind names (decision 0144).
	if t.t.Agent == protocol.AgentClaudeCode && t.t.AgentDeviceID == "" {
		ev.AgentMsgID = newUUID()
	}
	if ids := resultsIn(ev.From); len(ids) > 0 && t.kin.bossy() {
		ev.Asked = m.askedFor(ctx, t, ids, ev.From...)
	}
	if err := m.takesOn(ctx, t, &ev); err != nil {
		return err
	}
	if err := m.emit(ctx, t, ev); err != nil {
		return err
	}
	t.asked(ev, into)
	// What a process is told first begins its turn, though the task counts as at work from when it was made.
	t.unheard = t.unheard || into && t.spoken
	t.spoken = true
	if err := m.setStatus(ctx, t, protocol.TaskRunning, ""); err != nil {
		if !into {
			// As when the disk is full: the agent is told nothing, so nothing would ever end this turn.
			err = errors.Join(err, m.setStatus(ctx, t, protocol.TaskError, "这句话没能交给 Agent"))
		}
		return err
	}
	text = t.withLost(t.withHeard(text))
	// They are to see what it makes of that.
	t.wakeTurn.alone = t.wakeTurn.alone || len(t.lost) > 0
	if t.kin.bossy() && len(ev.From) == 0 {
		text = withAddresses(text, refs)
	}
	if err := t.sess.Send(ctx, agent.UserInput{ID: ev.AgentMsgID, Text: text, Attachments: atts}); err != nil {
		// A process that exited before this write reports its exit through the pump, which ends the turn;
		// failing the send too would make the outcome depend on which happened first.
		if !errors.Is(err, agent.ErrClosed) {
			return fmt.Errorf("send to agent: %w", err)
		}
	}
	t.lost = nil
	if t.over != nil {
		t.over.told = true
	}
	first := !t.started || t.anew
	t.started, t.anew, t.unsaid = true, false, nil
	if first {
		m.autoTitle(t, t.sess, false)
	}
	return nil
}

func (m *Manager) attach(t *task, sess agent.Session, release func()) {
	pumped := make(chan struct{})
	t.sess, t.pumped = sess, pumped
	t.letIn = letIn{}
	m.pumps.Go(func() {
		defer close(pumped)
		m.pump(t, sess, release)
	})
	if m.closing.Load() {
		// Whoever ends the processes may have been past this task already, and would wait for this one.
		go sess.Close()
	}
}

// pump turns agent events into stored events and task state until the process exits.
func (m *Manager) pump(t *task, sess agent.Session, release func()) {
	ctx := context.Background()
	for ev := range sess.Events() {
		// A task being deleted only waits for its process to end: what that still says must not start anything.
		if t.lock() != nil {
			continue
		}
		// A process a rewind took off the task has nothing more to say to it.
		if t.sess != sess {
			t.mu.Unlock()
			continue
		}
		if err := m.handle(ctx, t, sess, ev); err != nil {
			log.Printf("task %s: %v", t.t.ID, err)
		}
		t.mu.Unlock()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.sess != sess {
		release()
		return
	}
	t.sess = nil
	if err := m.expireAll(ctx, t); err != nil {
		log.Printf("task %s: %v", t.t.ID, err)
	}
	// The process is gone, so what it borrowed for its model requests is given back.
	release()
	lost := t.backgroundRunning()
	if err := m.endSteps(ctx, t); err != nil {
		log.Printf("task %s: %v", t.t.ID, err)
	}
	if lost {
		// Nothing wakes its agent any more, so who gave it the work is told now.
		m.backgroundEnded(t)
	}
	if t.killer != nil {
		t.killer.Stop()
	}
	if t.idle != nil {
		t.idle.Stop()
	}
	if t.hush != nil {
		t.hush.Stop()
	}
	var err error
	switch c := m.cutBy(t); {
	case c != nil:
		t.interrupting, t.interruptWhy = false, ""
		err = m.cutOff(ctx, t, c)
	case t.interrupting:
		why := t.interruptWhy
		t.interrupting, t.interruptWhy = false, ""
		err = errors.Join(m.setStatus(ctx, t, protocol.TaskInterrupted, why), m.stopped(ctx, t))
	case t.t.Status != protocol.TaskRunning && t.t.Status != protocol.TaskWaiting:
	case t.turnErr != "":
		err = errors.Join(m.setStatus(ctx, t, protocol.TaskError, t.turnErr), m.pauseQueue(ctx, t))
	default:
		why := "Agent 的进程自己结束了，没有说明原因"
		switch {
		case t.lostAsk && m.closing.Load():
			why = askGone
		case t.t.AgentDeviceID != "":
			why = "另一台设备上的 Agent 会话结束了，没有说明原因"
		}
		err = errors.Join(m.setStatus(ctx, t, protocol.TaskInterrupted, why), m.pauseQueue(ctx, t))
	}
	if err != nil {
		log.Printf("task %s: %v", t.t.ID, err)
	}
	m.missed(ctx, t)
}

// endSteps closes every step of an exited process; background ones get a task_finished so clients stop showing them as running.
func (m *Manager) endSteps(ctx context.Context, t *task) error {
	for id, s := range t.steps {
		if s.finished() {
			continue
		}
		s.ended = true
		if s.background {
			s.notified = true
			if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventTaskFinished, ToolUseID: id, AgentTaskID: s.agentTaskID,
				StepStatus: protocol.StepStopped, Text: wentWithIt, Cut: true}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *Manager) handle(ctx context.Context, t *task, sess agent.Session, ev protocol.Event) error {
	t.hideMemory(&ev)
	if err := m.goesOn(ctx, t, ev); errors.Is(err, errNotItsTurn) {
		return nil
	} else if err != nil {
		return err
	}
	m.watch(t, ev)
	if t.over != nil && t.over.told && spoke(ev) {
		t.over = nil
	}
	switch ev.Type {
	case protocol.EventToolCall:
		if ev.ToolUseID != "" {
			t.step(ev.ToolUseID).viewed = m.viewed(ctx, t.t.ID, ev)
			t.step(ev.ToolUseID).starts(ev, t.t.Workdir)
		}
		return m.emit(ctx, t, ev)
	case protocol.EventToolResult:
		s := t.steps[ev.ToolUseID]
		if s != nil {
			s.resulted = true
			t.seesNews(s)
		}
		if s != nil && s.viewed != "" && len(ev.Images) > 0 {
			if rec, err := m.opt.Store.Attachment(ctx, s.viewed); err == nil {
				ev.Attachments, ev.Images = []protocol.AttachmentRef{rec.AttachmentRef}, nil
			}
		}
		if len(ev.Images) > 0 {
			ev.Attachments = m.saveResultImages(ctx, t, ev.Images)
			ev.Images = nil
		}
		return m.emit(ctx, t, ev)
	case protocol.EventAssistantText:
		if t.kin.bossy() && ev.ParentToolUseID == "" {
			ev.Asked = m.askedAbout(ctx, t, ev.Text)
		}
		return m.emit(ctx, t, ev)
	case protocol.EventTaskStarted:
		if ev.ToolUseID == "" {
			return m.movedToBackground(ctx, t, ev.AgentTaskID)
		}
		s := t.step(ev.ToolUseID)
		s.agentTaskID = ev.AgentTaskID
		s.background = s.background || ev.Background
		if !ev.Background {
			// Before that it may have waited for the user's leave.
			s.began = time.Now()
		}
		return m.emit(ctx, t, ev)
	case protocol.EventTaskFinished:
		if ev.ToolUseID == "" {
			for id, s := range t.steps {
				if s.agentTaskID == ev.AgentTaskID {
					ev.ToolUseID = id
				}
			}
		}
		if s := t.steps[ev.ToolUseID]; s != nil {
			s.notified = true
			// Told to go, Claude Code stops what it runs before it does. If it stays, it says something about that.
			ev.Cut = ev.StepStatus == protocol.StepStopped && s.background && !s.unwanted && !active(t)
		}
		t.leftover = t.leftover || t.silent
		m.backgroundEnded(t)
		return m.emit(ctx, t, ev)
	case protocol.EventPermissionRequest:
		return m.permissionRequest(ctx, t, sess, ev)
	case protocol.EventPlanMode:
		return m.setPlan(ctx, t, ev.PlanMode)
	case protocol.EventTitle:
		return m.pushedTitle(ctx, t, ev.Text)
	case protocol.EventPermissionResolved:
		delete(t.looking, ev.RequestID)
		if _, ok := t.pending[ev.RequestID]; !ok {
			return nil
		}
		delete(t.pending, ev.RequestID)
		if err := m.emit(ctx, t, ev); err != nil {
			return err
		}
		if len(t.pending) == 0 && t.t.Status == protocol.TaskWaiting {
			return m.setStatus(ctx, t, protocol.TaskRunning, "")
		}
		return nil
	case protocol.EventError:
		// A remote agent stopped because its share was taken back ends the turn as an interrupt (decision 0102).
		if ev.Status == protocol.TaskInterrupted && (t.t.Status == protocol.TaskRunning || t.t.Status == protocol.TaskWaiting) {
			t.interrupting, t.interruptWhy = true, ev.Text
			return nil
		}
		t.turnErr = ev.Text
		if c := m.cutBy(t); c != nil && c.Cause != protocol.CutUnknown {
			// The status says it in words the user understands.
			return nil
		}
		return m.emit(ctx, t, ev)
	case protocol.EventTurnDone:
		if m.onlyLeftovers(t, sess, ev) {
			return nil
		}
		for _, s := range t.steps {
			s.ended = true
		}
		t.unheard, t.pressing = false, false
		// A command left in the background may still wait for an answer; without a turn there is nobody it could be asked for.
		if err := m.expireAPI(ctx, t); err != nil {
			return err
		}
		// What went wrong may be told by the status alone, which comes later (decision 0288).
		ev.Cut = !ev.IsError && (t.turnErr != "" || t.interrupting || t.routeLost)
		if t.kin.bossy() {
			ev.Word = m.wordOf(ctx, t, ev)
			m.setPassing(t.t.ID, ev.Word == protocol.WordProgress)
		}
		if err := m.emit(ctx, t, ev); err != nil {
			return err
		}
		if err := m.countUnread(ctx, t); err != nil {
			return err
		}
		if t.killer != nil {
			t.killer.Stop()
		}
		// What was approved for a command that never got to saving must not serve a later one.
		t.envSaveOK = nil
		t.projectOK, t.looking = nil, nil
		// The agent has written the fork's own conversation by now; later starts resume it. A turn that broke down before
		// it said anything may not have got that far: the next start looks.
		if t.forking && (!ev.IsError || ev.AgentMsgID != "") {
			if err := m.opt.Store.ClearPendingFork(ctx, t.t.ID); err != nil {
				return err
			}
			t.forking = false
		}
		next, lastErr := protocol.TaskIdle, ""
		var cut *protocol.CutOff
		if ev.IsError || t.turnErr != "" || t.routeLost {
			cut = m.cutBy(t)
		}
		switch {
		case cut != nil:
			t.interrupting, t.interruptWhy = false, ""
		case t.interrupting:
			next, lastErr = protocol.TaskInterrupted, t.interruptWhy
			t.interrupting, t.interruptWhy = false, ""
		case ev.IsError || t.turnErr != "":
			next, lastErr = protocol.TaskError, t.turnErr
			if lastErr == "" {
				lastErr = ev.Text
			}
			if lastErr == "" {
				lastErr = "这一轮没有正常结束"
			}
		}
		m.armIdle(t, sess)
		if r, ok := sess.(agent.ContextReader); ok {
			id := t.t.ID
			m.pumps.Go(func() { _, _ = m.readContext(context.Background(), id, t, r) })
		}
		if t.routeLost {
			// RelayFailed is closing it.
			m.retire(ctx, t)
		}
		if cut != nil {
			return m.cutOff(ctx, t, cut)
		}
		if err := m.setStatus(ctx, t, next, lastErr); err != nil {
			return err
		}
		switch next {
		case protocol.TaskInterrupted:
			return m.stopped(ctx, t)
		case protocol.TaskError:
			return m.pauseQueue(ctx, t)
		}
		t.retries = 0
		m.autoTitle(t, sess, true)
		return m.advance(ctx, t)
	default:
		return m.emit(ctx, t, ev)
	}
}

// ownAgent is true for the owner's task whose agent runs on this device: only then do reads outside the allowlist
// go to the owner rather than being refused (decision 0115).
func (m *Manager) ownAgent(t *task) bool {
	return t.t.CreatedBy == "" && t.t.AgentDeviceID == ""
}

// decide is what the task's settings say about a tool call. Caller holds t.mu.
func (m *Manager) decide(t *task, tool string, input map[string]any) (policy.Outcome, string) {
	if why := m.guarded(t, tool, input); why != "" {
		return policy.Deny, why
	}
	if why := m.notItsPlace(t, tool, input); why != "" {
		return policy.Deny, why
	}
	if t.t.CreatedBy != "" && !policy.Confined(tool) {
		return policy.Deny, "分享给你的设备上不能运行命令或使用这个工具"
	}
	if m.readsHandover(t, tool, input) {
		return policy.Allow, ""
	}
	if tool == policy.RequestEnv {
		return m.decideRequestEnv(t, input)
	}
	if tool == policy.RiftAPI {
		if t.apiOK {
			return policy.Allow, ""
		}
		return policy.Ask, ""
	}
	if req, ok := agenttools.HubRequestOf(tool, input); ok {
		return m.decideHub(t, req), ""
	}
	if t.kin.bossy() && tool != "Bash" {
		return m.decideBoss(t, tool, input)
	}
	mode := m.modeOf(t)
	names, inner := m.envUse(t, tool, input)
	sets := m.envSets(t, tool, input)
	if len(sets) > 0 && len(m.secretsOf(sets)) < len(sets) {
		return policy.Deny, "这个名字是普通变量，所有设备上都有，Agent 能直接看到，不能把凭证存进去。请换一个名字"
	}
	if len(m.envUnapproved(t, names)) > 0 || !t.fullAccess() && len(sets) > 0 {
		return policy.Ask, ""
	}
	if tool == "Bash" && m.opt.EnvVars != nil && m.ownAgent(t) && strings.TrimSpace(inner) == policy.ListEnvCommand {
		return policy.Allow, ""
	}
	if cmd, _ := input["command"].(string); tool == "Bash" && inner != cmd {
		// With its variables approved, the command inside goes by the rules it would without them.
		input = maps.Clone(input)
		input["command"] = inner
	}
	if tool == "Bash" && m.ownAgent(t) {
		if ok, _ := m.look(t, input, t.always).Harmless(commandOf(input)); ok {
			return policy.Allow, ""
		}
	}
	return policy.Decide(mode, tool, input, func(p string) bool { return m.toolAllows(t, tool, p) }, m.ownAgent(t), t.always)
}

// guarded says why a tool may not open what it is pointed at, however the task is set (decision 0230).
func (m *Manager) guarded(t *task, tool string, input map[string]any) string {
	return m.opt.Guard.Refuses(tool, input, runsIn(t, input))
}

// runsIn is the folder a tool of t runs in. Only agy's commands can be told another one than the task's, before 1.6.5.
func runsIn(t *task, input map[string]any) string {
	if t.t.Agent != protocol.AgentAntigravity {
		return t.t.Workdir
	}
	for _, k := range []string{"Cwd", "cwd"} {
		if v, _ := input[k].(string); filepath.IsAbs(v) {
			return v
		} else if v != "" {
			return t.t.Workdir + "/" + v
		}
	}
	return t.t.Workdir
}

func commandOf(input map[string]any) string {
	cmd, _ := input["command"].(string)
	return cmd
}

// look is what a command of the owner's task may do without asking: with "auto", to look at the task's own project or
// folder; other projects a file tool may read are still asked for (decision 0210). Caller holds t.mu.
func (m *Manager) look(t *task, input map[string]any, always []string) policy.Look {
	l := policy.Look{Dir: runsIn(t, input), Always: always}
	roots := []string{t.t.Workdir}
	switch {
	case t.kin.bossy():
		roots = append(roots, m.projectsOf(t.kin.category)...)
	case !t.t.Chat:
		roots = append(roots, m.projectDir(t))
	}
	may := func(p string) bool { return workdirs.Within(p, t.t.Workdir, roots) }
	if m.modeOf(t) == protocol.PermissionAuto && may(l.Dir) {
		l.May = may
	}
	return l
}

// wouldDo is whether prefix is what a longer command still needs to be allowed. Caller holds t.mu.
func (m *Manager) wouldDo(t *task, input map[string]any, cmd, prefix string) bool {
	if !m.ownAgent(t) {
		return false
	}
	_, needs := m.look(t, input, t.always).Harmless(cmd)
	return needs != "" && needs == strings.Join(strings.Fields(prefix), " ")
}

func (m *Manager) permissionRequest(ctx context.Context, t *task, sess agent.Session, ev protocol.Event) error {
	outcome, why := m.decide(t, ev.Tool, ev.Input)
	if req, ok := agenttools.HubRequestOf(ev.Tool, ev.Input); ok && outcome == policy.Ask {
		if err := m.carries(ctx, t.t.ID, t.kin, req); err != nil {
			ev.LimitOf, ev.Text = offLimits(err), m.carryNote(ctx, err, req.TaskID)
		}
	}
	if req, ok := agenttools.HubRequestOf(ev.Tool, ev.Input); ok && req.Action == protocol.HubMakeProject && outcome == policy.Ask {
		m.lookFirst(t, sess, ev, req)
		return nil
	}
	if p, ok := policy.ToolPath(ev.Tool, ev.Input); ok && outcome == policy.Ask && m.ownAgent(t) && p != "" && !m.toolAllows(t, ev.Tool, p) {
		if !filepath.IsAbs(p) {
			p = filepath.Join(t.t.Workdir, p)
		}
		home, _ := os.UserHomeDir()
		ev.SuggestedReadDir = policy.SuggestReadDir(p, home)
	}
	if names, inner := m.envUse(t, ev.Tool, ev.Input); ev.Tool == "Bash" && inner != ev.Input["command"] {
		ev.EnvVars, ev.SuggestedPrefix = m.envShown(names), policy.SuggestPrefix(inner)
		if policy.StartsRiftEnv(inner) {
			ev.SuggestedPrefix = ""
		}
	} else if policy.StartsRiftEnv(inner) {
		ev.SuggestedPrefix = ""
	}
	if ev.Tool == "Bash" && outcome == policy.Ask && m.ownAgent(t) && ev.SuggestedPrefix == "" && len(ev.EnvVars) == 0 {
		_, ev.SuggestedPrefix = m.look(t, ev.Input, t.always).Harmless(commandOf(ev.Input))
	}
	if sets := m.envSets(t, ev.Tool, ev.Input); len(sets) > 0 {
		// Each save is asked for, so there is nothing to allow from now on.
		ev.EnvSaves, ev.SuggestedPrefix = m.envShown(sets), ""
	}
	if name, _ := ev.Input["name"].(string); ev.Tool == policy.RequestEnv && outcome == policy.Ask {
		ev.EnvVars = m.envShown([]string{name})
		if note, _ := ev.Input["note"].(string); ev.EnvVars[0].Note == "" {
			ev.EnvVars[0].Note = envvars.CleanNote(note)
		}
	}
	if outcome == policy.Ask {
		if err := m.emit(ctx, t, ev); err != nil {
			return err
		}
		t.pending[ev.RequestID] = pendingReq{tool: ev.Tool, input: ev.Input, readDir: ev.SuggestedReadDir}
		return m.setStatus(ctx, t, protocol.TaskWaiting, "")
	}
	return m.settleRequest(ctx, t, sess, ev, outcome != policy.Deny, why)
}

// settleRequest answers a request of the agent without asking the user. Caller holds t.mu.
func (m *Manager) settleRequest(ctx context.Context, t *task, sess agent.Session, ev protocol.Event, allow bool, why string) error {
	ev.Auto = true
	if err := m.emit(ctx, t, ev); err != nil {
		return err
	}
	d := protocol.DecisionAllow
	if !allow {
		d = protocol.DecisionDeny
	}
	if err := sess.Respond(ctx, ev.RequestID, d, why, nil); err != nil {
		return err
	}
	return m.emit(ctx, t, protocol.Event{Type: protocol.EventPermissionResolved, RequestID: ev.RequestID, Decision: d, Reason: protocol.ResolvedByPolicy, Text: why})
}

// armIdle closes the process after IdleTimeout without a new message; the next message resumes it.
func (m *Manager) armIdle(t *task, sess agent.Session) {
	if t.idle != nil {
		t.idle.Stop()
	}
	t.idle = time.AfterFunc(m.opt.IdleTimeout, func() {
		t.mu.Lock()
		quiet := t.sess == sess && t.t.Status != protocol.TaskRunning && t.t.Status != protocol.TaskWaiting
		// Closing the process would also kill the steps still running in the background, or a side question.
		reap := quiet && !t.backgroundRunning() && !t.sideBusy.Load()
		if quiet && !reap {
			m.armIdle(t, sess)
		}
		if reap {
			// A message that comes while it ends starts another one.
			m.detach(t)
		}
		t.mu.Unlock()
		if reap {
			_ = sess.Close()
		}
	})
}

// Respond settles a pending permission request; the first answer wins, later ones get ResolvedError.
func (m *Manager) Respond(ctx context.Context, id, rid string, req protocol.PermissionDecisionRequest) (protocol.PermissionDecisionResponse, error) {
	if req.Decision != protocol.DecisionAllow && req.Decision != protocol.DecisionDeny {
		return protocol.PermissionDecisionResponse{}, &UserError{"decision 只能是 allow 或 deny"}
	}
	t, err := m.lock(id)
	if err != nil {
		return protocol.PermissionDecisionResponse{}, err
	}
	defer t.mu.Unlock()
	p, ok := t.pending[rid]
	if !ok {
		return protocol.PermissionDecisionResponse{}, m.settled(ctx, id, rid)
	}
	if name, _ := p.input["name"].(string); p.tool == policy.RequestEnv && req.Decision == protocol.DecisionAllow && !m.envHere(name) {
		return protocol.PermissionDecisionResponse{}, &UserError{"请先在电脑上填写 " + name + " 的值"}
	}
	if req.AlwaysPrefix != "" {
		_, cmd := m.envUse(t, p.tool, p.input)
		if p.tool != "Bash" || req.Decision != protocol.DecisionAllow || policy.StartsRiftEnv(req.AlwaysPrefix) || !policy.MatchPrefix(cmd, req.AlwaysPrefix) && !m.wouldDo(t, p.input, cmd, req.AlwaysPrefix) {
			return protocol.PermissionDecisionResponse{}, &UserError{"“总是允许”只能用于这条命令开头的几个词"}
		}
	}
	if req.AlwaysReadDir != "" && (req.Decision != protocol.DecisionAllow || p.readDir == "" || req.AlwaysReadDir != p.readDir) {
		return protocol.PermissionDecisionResponse{}, &UserError{"“以后都允许读”只能用于这次请求建议的目录"}
	}
	if req.AlwaysRiftAPI && (req.Decision != protocol.DecisionAllow || p.tool != policy.RiftAPI) {
		return protocol.PermissionDecisionResponse{}, &UserError{"“这个任务以后都允许”只能用于直接操作 Rift 的请求"}
	}
	var updated map[string]any
	switch {
	case req.Decision == protocol.DecisionAllow && p.tool == policy.AskUserQuestion:
		if updated, err = policy.MergeAnswers(p.input, req.Answers); err != nil {
			return protocol.PermissionDecisionResponse{}, &UserError{err.Error()}
		}
	case len(req.Answers) > 0:
		return protocol.PermissionDecisionResponse{}, &UserError{"只有批准提问时才能带回答"}
	}
	if req.AlwaysReadDir != "" {
		if _, err := m.opt.Workdirs.AddReadDir(req.AlwaysReadDir); err != nil {
			return protocol.PermissionDecisionResponse{}, &UserError{err.Error()}
		}
	}
	// Before the agent hears of it: the command may ask for its values at once.
	if req.Decision == protocol.DecisionAllow {
		names, _ := m.envUse(t, p.tool, p.input)
		t.approveEnv(names)
		m.approveHub(t, p.tool, p.input)
		if req, ok := agenttools.HubRequestOf(p.tool, p.input); ok && p.plan != nil {
			if t.projectOK == nil {
				t.projectOK = map[string]*protocol.ProjectPlan{}
			}
			t.projectOK[hubKey(req)] = p.plan
		}
		t.approveSaves(m.envSets(t, p.tool, p.input))
	}
	if err := t.answer(ctx, rid, p, req.Decision, req.Message, updated); err != nil {
		return protocol.PermissionDecisionResponse{}, err
	}
	t.apiOK = t.apiOK || req.AlwaysRiftAPI
	if req.AlwaysPrefix != "" {
		t.always = append(t.always, strings.Join(strings.Fields(req.AlwaysPrefix), " "))
	}
	delete(t.pending, rid)
	// However long it took the user, what it does next is a new request to its model.
	t.alive, _, _ = m.naps.Look()
	resp := protocol.PermissionDecisionResponse{Decision: req.Decision, Reason: protocol.ResolvedByUser}
	resolved := protocol.Event{Type: protocol.EventPermissionResolved, RequestID: rid, Decision: req.Decision, Reason: protocol.ResolvedByUser, Text: req.AlwaysPrefix}
	if updated != nil {
		resolved.Answers = req.Answers
	}
	if req.Decision == protocol.DecisionDeny {
		resolved.Text = req.Message
	}
	if err := m.emit(ctx, t, resolved); err != nil {
		return resp, err
	}
	if req.AlwaysRiftAPI {
		if err := m.settlePending(ctx, t); err != nil {
			return resp, err
		}
	}
	if len(t.pending) == 0 {
		return resp, m.setStatus(ctx, t, protocol.TaskRunning, "")
	}
	return resp, nil
}

func (m *Manager) settled(ctx context.Context, id, rid string) error {
	evs, err := m.opt.Store.Events(ctx, id, 0, 0)
	if err != nil {
		return err
	}
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Type == protocol.EventPermissionResolved && evs[i].RequestID == rid {
			return &ResolvedError{protocol.PermissionDecisionResponse{Decision: evs[i].Decision, Reason: evs[i].Reason}}
		}
	}
	return ErrNotFound
}

// Interrupt denies open requests, asks the agent to stop, and kills it if the turn does not end in time.
func (m *Manager) Interrupt(ctx context.Context, id string) error {
	return m.interrupt(ctx, id, store.Stop{})
}

func (m *Manager) interrupt(ctx context.Context, id string, by store.Stop) error {
	t, err := m.lock(id)
	if err != nil {
		return err
	}
	defer t.mu.Unlock()
	if t.scriptCancel != nil {
		if err := m.noteStop(ctx, t, by); err != nil {
			return err
		}
		t.scriptCancel()
		return nil
	}
	if !active(t) && t.waitsPlace {
		// It has not begun: what it was to begin with is held, as after any stop.
		t.next = nil
		m.noLongerWaits(t)
		return errors.Join(m.noteStop(ctx, t, by), m.pauseQueue(ctx, t))
	}
	if t.sess == nil || (t.t.Status != protocol.TaskRunning && t.t.Status != protocol.TaskWaiting) {
		return ErrNotRunning
	}
	if err := m.noteStop(ctx, t, by); err != nil {
		return err
	}
	why := orElse(stopWord(by), "用户中断了任务")
	for rid, p := range t.pending {
		if err := t.answer(ctx, rid, p, protocol.DecisionDeny, why, nil); err != nil && !errors.Is(err, agent.ErrUnknownRequest) {
			return err
		}
		delete(t.pending, rid)
		if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventPermissionResolved, RequestID: rid, Decision: protocol.DecisionDeny, Reason: protocol.ResolvedByInterrupt}); err != nil {
			return err
		}
	}
	for rid := range t.looking {
		if err := t.sess.Respond(ctx, rid, protocol.DecisionDeny, why, nil); err != nil && !errors.Is(err, agent.ErrUnknownRequest) {
			return err
		}
		delete(t.looking, rid)
	}
	if t.interrupting {
		if by.ByTask == "" {
			// They stopped it once more: what they sent since is not to begin either.
			t.next = nil
		}
		return nil
	}
	t.interrupting = true
	if err := m.setStatus(ctx, t, protocol.TaskRunning, ""); err != nil {
		return err
	}
	sess := t.sess
	if err := sess.Interrupt(ctx); err != nil {
		go sess.Close()
		return nil
	}
	t.killer = time.AfterFunc(m.opt.InterruptGrace, func() {
		t.mu.Lock()
		kill := t.sess == sess && t.interrupting
		t.mu.Unlock()
		if kill {
			_ = sess.Close()
		}
	})
	return nil
}

// StopStep asks the agent to stop one running step, identified by its tool_use_id.
func (m *Manager) StopStep(ctx context.Context, id, toolUseID string) error {
	sc, s, err := m.stepControl(id, toolUseID)
	if err != nil {
		return err
	}
	if s.agentTaskID == "" {
		return &UserError{"这一步不能单独终止，可以停止整轮"}
	}
	want := func(is bool) {
		if t, err := m.lock(id); err == nil {
			t.step(toolUseID).unwanted = is
			t.mu.Unlock()
		}
	}
	want(true)
	ctx, cancel := context.WithTimeout(ctx, m.opt.StepTimeout)
	defer cancel()
	if err := sc.StopTask(ctx, s.agentTaskID); err != nil {
		want(false)
		return stepErr(err)
	}
	return nil
}

// BackgroundStep asks the agent to move a running step to the background, like Ctrl+B in Claude Code.
func (m *Manager) BackgroundStep(ctx context.Context, id, toolUseID string) error {
	sc, s, err := m.stepControl(id, toolUseID)
	if err != nil {
		return err
	}
	if s.background {
		return &UserError{"这一步已经在后台运行"}
	}
	ctx, cancel := context.WithTimeout(ctx, m.opt.StepTimeout)
	defer cancel()
	ok, err := sc.BackgroundTask(ctx, toolUseID)
	if err != nil {
		return stepErr(err)
	}
	if !ok {
		return &agent.RefusedError{Msg: "Claude Code 没有把这一步转到后台"}
	}
	t, err := m.lock(id)
	if err != nil {
		return err
	}
	defer t.mu.Unlock()
	return m.isBehind(ctx, t, toolUseID)
}

// isBehind notes that a step was moved to the background. Caller holds t.mu.
func (m *Manager) isBehind(ctx context.Context, t *task, toolUseID string) error {
	run := t.step(toolUseID)
	if run.background || run.notified {
		return nil
	}
	run.background = true
	return m.emit(ctx, t, protocol.Event{Type: protocol.EventTaskStarted, ToolUseID: toolUseID, AgentTaskID: run.agentTaskID, Background: true})
}

// movedToBackground marks the step of an agent task the agent lists as in the background. Only what is
// news is sent: a task started in the background, or moved there from the client, was announced already.
func (m *Manager) movedToBackground(ctx context.Context, t *task, agentTaskID string) error {
	for id, s := range t.steps {
		if agentTaskID == "" || s.agentTaskID != agentTaskID {
			continue
		}
		if s.background || s.notified {
			return nil
		}
		s.background = true
		return m.emit(ctx, t, protocol.Event{Type: protocol.EventTaskStarted, ToolUseID: id, AgentTaskID: agentTaskID, Background: true})
	}
	return nil
}

// stepControl checks that a step can be controlled and returns a copy of its state; the agent is
// asked without holding the task lock, because its answer arrives through the event pump.
func (m *Manager) stepControl(id, toolUseID string) (agent.StepController, stepRun, error) {
	t, err := m.lock(id)
	if err != nil {
		return nil, stepRun{}, err
	}
	defer t.mu.Unlock()
	sc, ok := t.sess.(agent.StepController)
	if t.sess != nil && !ok {
		return nil, stepRun{}, &UserError{"这个 Agent 不支持单独终止或转到后台"}
	}
	s := t.steps[toolUseID]
	switch {
	case s == nil:
		return nil, stepRun{}, ErrStepNotFound
	case s.finished() || t.sess == nil:
		return nil, stepRun{}, ErrStepFinished
	}
	return sc, *s, nil
}

func stepErr(err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return &agent.RefusedError{Msg: "Claude Code 10 秒内没有应答"}
	case errors.Is(err, agent.ErrClosed):
		return &agent.RefusedError{Msg: "Claude Code 已退出"}
	}
	return err
}

// InterruptOthers interrupts the running tasks of shared users for whom drop is true, e.g. after a share is revoked.
func (m *Manager) InterruptOthers(ctx context.Context, drop func(userID string) bool) {
	m.mu.Lock()
	var ids []string
	for id, t := range m.tasks {
		t.mu.Lock()
		by := t.t.CreatedBy
		t.mu.Unlock()
		if by != "" && drop(by) {
			ids = append(ids, id)
		}
	}
	m.mu.Unlock()
	for _, id := range ids {
		if err := m.Interrupt(ctx, id); err != nil && !errors.Is(err, ErrNotRunning) && !errors.Is(err, ErrNotFound) {
			log.Printf("中断任务 %s 失败：%v", id, err)
		}
	}
}

func (m *Manager) SetPermissionMode(ctx context.Context, id string, mode protocol.PermissionMode) (protocol.Task, error) {
	if !mode.Valid() {
		return protocol.Task{}, &UserError{"不认识的权限档位"}
	}
	t, err := m.lock(id)
	if err != nil {
		return protocol.Task{}, err
	}
	defer t.mu.Unlock()
	if t.kin.bossy() {
		return protocol.Task{}, &UserError{"总管没有权限档位，它怎么做事在总管的设置里改"}
	}
	t.t.PermissionMode = mode
	if err := m.saveTask(ctx, t); err != nil {
		return protocol.Task{}, err
	}
	if err := m.settlePending(ctx, t); err != nil {
		return protocol.Task{}, err
	}
	return t.t, nil
}

// settlePending approves the waiting requests the task's mode allows by now. Caller holds t.mu.
func (m *Manager) settlePending(ctx context.Context, t *task) error {
	settled := false
	for rid, p := range t.pending {
		if outcome, _ := m.decide(t, p.tool, p.input); outcome != policy.Allow {
			continue
		}
		if err := t.answer(ctx, rid, p, protocol.DecisionAllow, "", nil); err != nil {
			return err
		}
		delete(t.pending, rid)
		settled = true
		if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventPermissionResolved, RequestID: rid, Decision: protocol.DecisionAllow, Reason: protocol.ResolvedByPolicy}); err != nil {
			return err
		}
	}
	if settled && len(t.pending) == 0 {
		return m.setStatus(ctx, t, protocol.TaskRunning, "")
	}
	return nil
}

// setPlan records a plan mode change once; Claude repeats its mode in every init. Caller holds t.mu.
func (m *Manager) setPlan(ctx context.Context, t *task, on bool) error {
	if t.t.PlanMode == on {
		return nil
	}
	t.t.PlanMode = on
	if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventPlanMode, PlanMode: on}); err != nil {
		return err
	}
	return m.saveTask(ctx, t)
}

// SetPlanMode switches the agent into or out of plan mode; without a running process the next start uses it.
func (m *Manager) SetPlanMode(ctx context.Context, id string, on bool) (protocol.Task, error) {
	t, err := m.lock(id)
	if err != nil {
		return protocol.Task{}, err
	}
	sess, before := t.sess, t.t.PlanMode
	t.mu.Unlock()
	if sess != nil {
		pc, ok := sess.(agent.PlanController)
		if !ok {
			return protocol.Task{}, &UserError{"这个 Agent 不支持计划模式"}
		}
		// Asked without the task lock: Claude's reply and its status event share the event pump.
		ctx, cancel := context.WithTimeout(ctx, m.opt.StepTimeout)
		err := pc.SetPlanMode(ctx, on)
		cancel()
		if err != nil {
			return protocol.Task{}, stepErr(err)
		}
	}
	if err := t.lock(); err != nil {
		return protocol.Task{}, err
	}
	defer t.mu.Unlock()
	// The status event may have switched the task first, and a save that failed there is not heard here.
	byEvent := sess != nil && before != on && t.t.PlanMode == on
	if err := m.setPlan(ctx, t, on); err != nil {
		return protocol.Task{}, err
	}
	if byEvent {
		if err := m.saveTask(ctx, t); err != nil {
			return protocol.Task{}, err
		}
	}
	return t.t, nil
}

// SetModel switches the task's model; without a running process the next start uses it.
func (m *Manager) SetModel(ctx context.Context, id, model string) (protocol.Task, error) {
	model = strings.TrimSpace(model)
	if model == "" || len(model) > 200 {
		return protocol.Task{}, &UserError{"请选择一个模型"}
	}
	t, err := m.lock(id)
	if err != nil {
		return protocol.Task{}, err
	}
	sess := t.sess
	t.mu.Unlock()
	if sess != nil {
		mc, ok := sess.(agent.ModelController)
		if !ok {
			return protocol.Task{}, &UserError{"这个 Agent 不支持在对话中切换模型"}
		}
		ctx, cancel := context.WithTimeout(ctx, m.opt.StepTimeout)
		err := mc.SetModel(ctx, model)
		cancel()
		if err != nil {
			return protocol.Task{}, stepErr(err)
		}
	}
	if err := t.lock(); err != nil {
		return protocol.Task{}, err
	}
	defer t.mu.Unlock()
	if t.t.Model == model {
		return t.t, nil
	}
	t.t.Model = model
	if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventModel, Model: model}); err != nil {
		return protocol.Task{}, err
	}
	if err := m.saveTask(ctx, t); err != nil {
		return protocol.Task{}, err
	}
	return t.t, nil
}

// SetProvider switches the task to a model of another provider. A running process goes on as it is: the loopback entry
// sends its model requests elsewhere, so the turn, the conversation and background work are kept (decision 0137).
func (m *Manager) SetProvider(ctx context.Context, id, providerID, model string) (protocol.Task, error) {
	providerID, model = strings.TrimSpace(providerID), strings.TrimSpace(model)
	if providerID == "" || model == "" || len(model) > 200 {
		return protocol.Task{}, &UserError{"请选择一个供应商的模型"}
	}
	t, err := m.lock(id)
	if err != nil {
		return protocol.Task{}, err
	}
	was, sess, switchTo := t.t, t.sess, t.switchTo
	t.mu.Unlock()
	switch {
	case was.ProviderID == providerID:
		return m.SetModel(ctx, id, model)
	case was.ProviderID == "":
		return protocol.Task{}, &UserError{"用登录账号的任务不能换到模型供应商，请新开任务"}
	case was.AgentDeviceID != "":
		return protocol.Task{}, &UserError{"这个任务用的是旧的借用方式，请新建一个任务"}
	}
	if err := m.beyondLimit(t.kin, was.Agent, providerID); err != nil {
		return protocol.Task{}, err
	}
	if err := m.providerUsable(ctx, Creator{UserID: was.CreatedBy}, was.Agent, providerID, m.categoryOf(t.kin)); err != nil {
		return protocol.Task{}, err
	}
	if sess != nil {
		mc, ok := sess.(agent.ModelController)
		if !ok || switchTo == nil {
			return protocol.Task{}, &UserError{"这个 Agent 不支持在对话中切换模型"}
		}
		// The entry learns the model first: the agent may ask for it as soon as it is told.
		switchTo(providerID, model)
		stepCtx, cancel := context.WithTimeout(ctx, m.opt.StepTimeout)
		err := mc.SetModel(stepCtx, model)
		cancel()
		if err != nil {
			switchTo(was.ProviderID, was.Model)
			return protocol.Task{}, stepErr(err)
		}
	}
	if err := t.lock(); err != nil {
		return protocol.Task{}, err
	}
	defer t.mu.Unlock()
	if t.sess != nil && t.sess != sess {
		return protocol.Task{}, &ConflictError{Msg: "这个任务刚刚重新启动，请再选一次模型"}
	}
	t.t.ProviderID, t.t.Model = providerID, model
	if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventModel, Model: model}); err != nil {
		return protocol.Task{}, err
	}
	if err := m.saveTask(ctx, t); err != nil {
		return protocol.Task{}, err
	}
	return t.t, nil
}

// checkEffort refuses levels the agent would not honor: Claude Code takes any value silently, agy's ACP has no such setting.
func checkEffort(kind protocol.AgentKind, e protocol.Effort) error {
	switch {
	case !e.Valid():
		return &UserError{"不认识的推理强度"}
	case e != "" && kind != protocol.AgentClaudeCode:
		return &UserError{"这个 Agent 暂不支持设置推理强度"}
	}
	return nil
}

// SetEffort changes the task's reasoning effort; without a running process the next start uses it.
func (m *Manager) SetEffort(ctx context.Context, id string, effort protocol.Effort) (protocol.Task, error) {
	t, err := m.lock(id)
	if err != nil {
		return protocol.Task{}, err
	}
	sess, kind := t.sess, t.t.Agent
	t.mu.Unlock()
	if err := checkEffort(kind, effort); err != nil {
		return protocol.Task{}, err
	}
	if sess != nil {
		ec, ok := sess.(agent.EffortController)
		if !ok {
			return protocol.Task{}, &UserError{"这个 Agent 不支持在对话中修改推理强度"}
		}
		ctx, cancel := context.WithTimeout(ctx, m.opt.StepTimeout)
		err := ec.SetEffort(ctx, effort)
		cancel()
		if err != nil {
			return protocol.Task{}, stepErr(err)
		}
	}
	if err := t.lock(); err != nil {
		return protocol.Task{}, err
	}
	defer t.mu.Unlock()
	if t.t.Effort == effort {
		return t.t, nil
	}
	t.t.Effort = effort
	if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventEffort, Effort: effort}); err != nil {
		return protocol.Task{}, err
	}
	if err := m.saveTask(ctx, t); err != nil {
		return protocol.Task{}, err
	}
	return t.t, nil
}

// MaxTitleLen is the longest title a user may set, in characters.
const MaxTitleLen = 100

// SetTitle renames a task and logs a title event so watching clients update.
func (m *Manager) SetTitle(ctx context.Context, id, title string) (protocol.Task, error) {
	title = strings.TrimSpace(title)
	switch {
	case title == "":
		return protocol.Task{}, &UserError{"任务名称不能为空"}
	case utf8.RuneCountInString(title) > MaxTitleLen:
		return protocol.Task{}, &UserError{fmt.Sprintf("任务名称最长 %d 个字", MaxTitleLen)}
	}
	t, err := m.lock(id)
	if err != nil {
		return protocol.Task{}, err
	}
	defer t.mu.Unlock()
	if t.t.Title == title {
		return t.t, nil
	}
	t.t.Title = title
	if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventTitle, Text: title}); err != nil {
		return protocol.Task{}, err
	}
	if err := m.saveTask(ctx, t); err != nil {
		return protocol.Task{}, err
	}
	return t.t, nil
}

// Close stops every agent process; their tasks end up interrupted.
func (m *Manager) Close() {
	if m.left == "" {
		m.left = time.Now().UTC().Format(time.RFC3339Nano)
	}
	m.closing.Store(true)
	m.cleanOnce.Do(func() { close(m.stopClean) })
	m.stopClone()
	m.closeSessions()
	m.pumps.Wait()
	m.cleanWG.Wait()
	// What was just beginning by itself may have got its process meanwhile.
	m.closeSessions()
	m.pumps.Wait()
	m.cloneWG.Wait()
}

// Purge stops every agent and deletes all tasks and attachments, for logging in as another account.
func (m *Manager) Purge(ctx context.Context) error {
	m.closeSessions()
	m.pumps.Wait()
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.opt.Store.DeleteAll(ctx); err != nil {
		return err
	}
	m.forgetTold()
	if err := m.opt.Works.Reset(); err != nil {
		return err
	}
	if m.opt.DataDir != "" {
		_ = os.RemoveAll(filepath.Join(m.opt.DataDir, "attachments"))
		_ = os.RemoveAll(filepath.Join(m.opt.DataDir, "agent-tools"))
		if err := m.cleans.change(func(f *cleanFile) { *f = cleanFile{} }); err != nil {
			return err
		}
	}
	for _, t := range m.tasks {
		t.mu.Lock()
		if t.idle != nil {
			t.idle.Stop()
		}
		if t.killer != nil {
			t.killer.Stop()
		}
		t.mu.Unlock()
	}
	m.tasks = map[string]*task{}
	m.boardMu.Lock()
	m.board = board{doing: map[string]string{}, only: map[string]bool{}}
	m.boardMu.Unlock()
	m.tokMu.Lock()
	m.tokens = map[string]*task{}
	m.tokMu.Unlock()
	return nil
}

func (m *Manager) closeSessions() {
	m.mu.Lock()
	var sessions []agent.Session
	for _, t := range m.tasks {
		t.mu.Lock()
		if t.sess != nil {
			sessions = append(sessions, t.sess)
		}
		if t.scriptCancel != nil {
			t.scriptCancel()
		}
		t.mu.Unlock()
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, s := range sessions {
		wg.Go(func() {
			_ = s.Close()
			<-s.Done()
		})
	}
	wg.Wait()
}

func taskTitle(prompt string, staged []store.AttachmentRecord) string {
	text, pastes := protocol.SplitMessage(prompt)
	if text != "" {
		return title(text)
	}
	if len(pastes) > 0 {
		return title("复制的文本：" + strings.TrimSpace(pastes[0]))
	}
	if len(staged) > 0 {
		prefix := "附件："
		if staged[0].Kind == protocol.AttachmentImage {
			prefix = "图片："
		}
		return title(prefix + staged[0].Name)
	}
	return "新任务"
}

func title(prompt string) string {
	line, _, _ := strings.Cut(prompt, "\n")
	if utf8.RuneCountInString(line) <= 40 {
		return line
	}
	return string([]rune(line)[:40]) + "…"
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// ErrProjectGone means the task's project directory was removed or taken off the allowlist.
var ErrProjectGone = errors.New("项目目录已不在允许的工作目录里")

// TerminalDir is where the task's terminal starts: its project directory, checked against the allowlist again.
func (m *Manager) TerminalDir(ctx context.Context, id string) (string, error) {
	t, err := m.lock(id)
	if err != nil {
		return "", err
	}
	snap := t.t
	t.mu.Unlock()
	dir := snap.Workdir
	if snap.Chat {
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			return "", ErrChatFolderGone
		}
		return dir, nil
	}
	if snap.WorktreeOf != "" {
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() || !m.inOwnWorktree(snap, dir, "") {
			return "", ErrProjectGone
		}
		return dir, nil
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() || !m.opt.Workdirs.Allowed(dir, "") {
		return "", ErrProjectGone
	}
	return dir, nil
}
