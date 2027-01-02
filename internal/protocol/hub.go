package protocol

// TaskRole says what a task is for; empty is an ordinary one.
type TaskRole string

// RoleBoss is a task that hands work to others, sees to what they need and tells the user how it goes (decision 0204).
const RoleBoss TaskRole = "boss"

// RoleBossChat is a conversation of the user with a boss about one thing, beside the boss's own. What it gives away
// comes back to it (decision 0213).
const RoleBossChat TaskRole = "boss_chat"

// GivenByUser and GivenByBoard are only ever a task's ParentRole: work from another device for a task the user began
// themselves, and work begun from the board in the way of a boss, with or without one there. No limit of a boss holds for
// the former; the latter is held to it (decision 0268).
const (
	GivenByUser  TaskRole = "user"
	GivenByBoard TaskRole = "board"
)

// Bossy is whether it is a boss speaking, in either of these.
func (r TaskRole) Bossy() bool { return r == RoleBoss || r == RoleBossChat }

// MessageKind is why one task writes to another.
type MessageKind string

const (
	// MessageNote is something its agent wants the other to know or do.
	MessageNote MessageKind = "note"
	// MessageDone, MessageFailed, MessageStopped and MessageGone are riftd's own word on work a task had given away.
	MessageDone    MessageKind = "done"
	MessageFailed  MessageKind = "failed"
	MessageStopped MessageKind = "stopped"
	MessageGone    MessageKind = "gone"
	// MessageCut is that work was cut off and waits for the user; more will come of it.
	MessageCut MessageKind = "cut"
	// MessageAnswer is a task's own answer to the user, on an answer event.
	MessageAnswer MessageKind = "answer"
	// MessageAgreed is no longer sent: what a conversation beside a boss's own passed on to it before it gave work away
	// itself.
	MessageAgreed MessageKind = "agreed"
	// MessageAsked is another boss asking for help, MessageHelped what came of that, MessageUnhelped that nothing will.
	MessageAsked    MessageKind = "asked"
	MessageHelped   MessageKind = "helped"
	MessageUnhelped MessageKind = "unhelped"
	// MessageApproved and MessageDeclined are what the user said of something major a boss had brought up.
	MessageApproved MessageKind = "approved"
	MessageDeclined MessageKind = "declined"
	// MessageLost is riftd's word to a boss that something it had left in the background will not wake it any more; the
	// task is the boss itself (decision 0292).
	MessageLost MessageKind = "lost"
)

// MessageFrom is the task a message comes from, on messages the user did not write.
type MessageFrom struct {
	TaskID string      `json:"task_id"`
	Title  string      `json:"title"`
	Kind   MessageKind `json:"kind"`
	// Steered means that it was said into a turn instead of after it, as the sender wanted (decision 0243).
	Steered bool `json:"steered,omitempty"`
	// DeviceID is the device that task is on when it is another one than where this is read.
	DeviceID string `json:"device_id,omitempty"`
	// AskID is the request for help it is about, and CategoryID that of the boss it comes from.
	AskID      string `json:"ask_id,omitempty"`
	CategoryID string `json:"category_id,omitempty"`
	// Answer is what the user said, on MessageApproved and MessageDeclined.
	Answer *TodoAnswer `json:"answer,omitempty"`
	// Waits is set on MessageDone while commands or sub-agents still run in the background.
	Waits bool `json:"waits,omitempty"`
	// More is set when the task will go on and report again.
	More bool `json:"more,omitempty"`
	// Asks is set on a MessageNote whose sender gets to hear what comes of it (decision 0259).
	Asks bool `json:"asks,omitempty"`
	// Boss is set on a MessageNote of a boss, and Edited on one that waits and the user has changed: it is theirs since.
	Boss   bool `json:"boss,omitempty"`
	Edited bool `json:"edited,omitempty"`
	// Said are the words of the user in a MessageNote that waits, oldest first; nil when it was queued by a Rift from
	// before. riftd keeps them for itself, as the text has them too (decision 0291).
	Said []string `json:"said,omitzero"`
	// Report is the same on each copy of a report that goes to several conversations.
	Report string `json:"report,omitempty"`
	// AskedBy is the conversation that had asked for what this tells of, when another stands in for it.
	AskedBy string `json:"asked_by,omitempty"`
	// Next is whose turn it is now by the board of the device this comes from; empty when that is not known, as from an
	// earlier Rift (decision 0290).
	Next NextTurn `json:"next,omitempty"`
}

// NextTurn is who has something to do about work that came to rest.
type NextTurn string

const (
	// NextBoss means that the user has nothing to do about it yet.
	NextBoss NextTurn = "boss"
	NextUser NextTurn = "user"
	// NextLook is that it is nothing on the board and changed no code: the user is to read of it if they had asked for it.
	NextLook NextTurn = "look"
)

// Asker is a conversation that is to hear what comes of a turn; DeviceID is set when it is on another device than where
// this is read.
type Asker struct {
	TaskID   string `json:"task_id"`
	DeviceID string `json:"device_id,omitempty"`
}

// AskedFor is which words of the user led to the work of a task. One given away only once the user approves is known by
// the thing on the board until then. Without words nobody knows of any.
type AskedFor struct {
	TaskID string       `json:"task_id,omitempty"`
	TodoID string       `json:"todo_id,omitempty"`
	Words  []AskedWords `json:"words,omitempty"`
}

// AskedWords is a message the user wrote to a boss: where it is and what it says.
type AskedWords struct {
	Seq  int64  `json:"seq"`
	TS   string `json:"ts"`
	Text string `json:"text"`
	// Chars is how long it is, when Text is only the beginning.
	Chars int `json:"chars,omitempty"`
	// ChatID and Chat are the conversation it is in, when that is another one.
	ChatID string `json:"chat_id,omitempty"`
	Chat   string `json:"chat,omitempty"`
}

// TaskCard is what a task's agent says about its work, for the user and for other agents. riftd does not check it.
type TaskCard struct {
	// Did lists what is finished, oldest first.
	Did     []string `json:"did,omitempty"`
	Doing   string   `json:"doing,omitempty"`
	Next    string   `json:"next,omitempty"`
	Blocked string   `json:"blocked,omitempty"`
	// UpdatedAt is when the agent last wrote it.
	UpdatedAt string `json:"updated_at,omitempty"`
}

// HubAction is one of the tools with which an agent sees and reaches other tasks.
type HubAction string

const (
	HubList    HubAction = "list"
	HubRead    HubAction = "read"
	HubStart   HubAction = "start"
	HubMessage HubAction = "message"
	HubStop    HubAction = "stop"
	HubStatus  HubAction = "status"
	// HubClaim takes the turn at what a project has only one of, such as merging; HubRelease ends it.
	HubClaim   HubAction = "claim"
	HubRelease HubAction = "release"
	// HubWays reads or changes how the calling boss works.
	HubWays HubAction = "ways"
	// HubMemory looks into the memories of the projects in HubCall.Places.
	HubMemory HubAction = "memory"
	// HubAsk has another task answer the user.
	HubAsk HubAction = "ask"
	// HubTodos, HubTodoAdd, HubTodoChange and HubTodoTake are for the board: list it, add to it, change one, do one.
	HubTodos      HubAction = "todos"
	HubTodoAdd    HubAction = "todo_add"
	HubTodoChange HubAction = "todo_change"
	HubTodoTake   HubAction = "todo_take"
	// HubDevices tells what the user's devices have; HubCopy gives one a skill or an MCP server of another.
	HubDevices HubAction = "devices"
	HubCopy    HubAction = "copy"
	// HubAskBoss asks another boss for help; HubAnswerBoss sends back what came of it.
	HubAskBoss    HubAction = "ask_boss"
	HubAnswerBoss HubAction = "answer_boss"
	// HubMakeBoss makes a boss the user asked for, or without a name lists those there are.
	HubMakeBoss HubAction = "make_boss"
	// HubMakeProject makes a new project for a boss to look after (decision 0261).
	HubMakeProject HubAction = "make_project"
	// HubClean looks at what a boss's tasks are done with, and cleans up what loses nothing.
	HubClean HubAction = "clean"
	// HubTell says why the turn that goes on is for the user to hear of (decision 0290).
	HubTell HubAction = "tell"
	// HubMakeWork puts a few projects in one work, HubStartInWork has a new task work there, and HubChangeWork changes what is
	// written of it (decision 0296). A Rift from before refuses them: it would take a field on another call for nothing.
	HubMakeWork    HubAction = "make_work"
	HubStartInWork HubAction = "start_in_work"
	HubChangeWork  HubAction = "change_work"
)

// AgentHubRequest is a call of such a tool (POST /v1/agent/hub); which fields apply depends on Action.
type AgentHubRequest struct {
	Action HubAction `json:"action"`
	// TaskID is the task to read, write to or stop.
	TaskID string `json:"task_id,omitempty"`
	// Query and Project narrow list down; Project also says where start works.
	Query   string `json:"query,omitempty"`
	Project string `json:"project,omitempty"`
	// Brief has list, read and todos give what matters now and say how to get the rest, All list everything by name, and
	// Part give one part of a task in full, on Page (decision 0295). riftd says so, from what the agent wrote in the others.
	Brief bool   `json:"brief,omitempty"`
	All   bool   `json:"all,omitempty"`
	Part  string `json:"part,omitempty"`
	Page  int    `json:"page,omitempty"`
	// Why is what the user is to be told for: WordDecide, WordStuck or WordAsked.
	Why TurnWord `json:"why,omitempty"`
	// Text is the message, what the new task is to do, or what the turn is for.
	Text string `json:"text,omitempty"`
	// Steer has a boss's message said into the turn that is going on (decision 0243), and Withdraw has a message take the
	// place of what its sender wrote before that was not seen yet.
	Steer    bool `json:"steer,omitempty"`
	Withdraw bool `json:"withdraw,omitempty"`
	// Apart has a message wait behind those before it, which has nothing to do with them (decision 0291).
	Apart bool `json:"apart,omitempty"`
	// Images are the attachments of the calling task that go along with Text: riftd says which, never the agent.
	Images []string  `json:"images,omitempty"`
	Agent  AgentKind `json:"agent,omitempty"`
	Model  string    `json:"model,omitempty"`
	// Branch has the new task work on a new branch in a worktree of its own, started from Base.
	Branch string `json:"branch,omitempty"`
	Base   string `json:"base,omitempty"`
	// Did adds one line to the finished part of the card; the others replace what is there.
	Did     string  `json:"did,omitempty"`
	Doing   *string `json:"doing,omitempty"`
	Next    *string `json:"next,omitempty"`
	Blocked *string `json:"blocked,omitempty"`
	// First has the new task go before all others that wait for room (decision 0270).
	First bool `json:"first,omitempty"`
	// NewID is the id the new task is to have, so that it is not made twice: riftd says so, never the agent.
	NewID string `json:"new_id,omitempty"`
	// TodoID is the thing on the board to change, take or have the new task do; Todo is what to add or change.
	TodoID string      `json:"todo_id,omitempty"`
	Todo   *TodoChange `json:"todo,omitempty"`
	// TodoIDs are several things that the same words of the user, Todo.Said, take from the board.
	TodoIDs []string `json:"todo_ids,omitempty"`
	// Title says on the board, for the user, what a new task is to do; OffBoard keeps it off, as for a check or a merge.
	Title    string `json:"title,omitempty"`
	OffBoard bool   `json:"off_board,omitempty"`
	// Device is where a new task or a copy goes, by name or ID. Needs is what the new task cannot do without, such as
	// mcp:docs; Extension is what to copy, written the same way.
	Device    string   `json:"device,omitempty"`
	Needs     []string `json:"needs,omitempty"`
	Extension string   `json:"extension,omitempty"`
	// To is the other boss, by name; AskID the request to answer, and Cannot that nothing comes of it, without saying more.
	To     string `json:"to,omitempty"`
	AskID  string `json:"ask_id,omitempty"`
	Cannot bool   `json:"cannot,omitempty"`
	// Ways is what a boss changes about itself; nil only reads.
	Ways *WaysChange `json:"ways,omitempty"`
	// Boss is the one to make.
	Boss *NewBoss `json:"boss,omitempty"`
	// NewProject is the project to make, on Device if that is given.
	NewProject *NewProject `json:"new_project,omitempty"`
	// Memory is what a boss looks for in the memories of projects that are not where it lives; it never changes any.
	Memory *AgentMemoryRequest `json:"memory,omitempty"`
	// Clean cleans up, all that may go or only TaskIDs; without it nothing changes. Asked means the user's own words led
	// to it: riftd says so, never the agent.
	Clean   bool     `json:"clean,omitempty"`
	TaskIDs []string `json:"task_ids,omitempty"`
	Asked   bool     `json:"asked,omitempty"`
	// Shown means that the user has read these very words and let them go to a model outside the boss's limit: riftd says
	// so, never the agent.
	Shown bool `json:"shown,omitempty"`
	// Work is what the call wants of a work, or of a task in one.
	Work *WorkAsk `json:"work,omitempty"`
}

// NewBoss is a boss an agent makes for the user: what it is called, what it looks after in a line, and which projects.
type NewBoss struct {
	Name     string   `json:"name,omitempty"`
	Duty     string   `json:"duty,omitempty"`
	Projects []string `json:"projects,omitempty"`
}

// NewProject is an empty repository a boss makes for the user.
type NewProject struct {
	Name string `json:"name,omitempty"`
	// Folder is what its folder is called when Name will not do, and Parent where that goes when not to the usual place.
	Folder string `json:"folder,omitempty"`
	Parent string `json:"parent,omitempty"`
	// Note says in a line what it is.
	Note string `json:"note,omitempty"`
	// Path is where the user agreed to have it: riftd says so, never the agent.
	Path string `json:"path,omitempty"`
}

// ProjectPlan is where riftd would make a project: what the user agrees to.
type ProjectPlan struct {
	Name string `json:"name"`
	Path string `json:"path"`
	// Place is Path as the user reads it, from their home.
	Place    string `json:"place"`
	DeviceID string `json:"device_id,omitempty"`
	Device   string `json:"device"`
	// Boss is who will look after it.
	Boss string `json:"boss"`
}

// AgentHubResponse is what the agent reads.
type AgentHubResponse struct {
	Text string `json:"text"`
}

// HubCaller is the task on whose behalf a device calls another.
type HubCaller struct {
	TaskID     string         `json:"task_id"`
	Title      string         `json:"title"`
	Role       TaskRole       `json:"role,omitempty"`
	CategoryID string         `json:"category_id,omitempty"`
	Agent      AgentKind      `json:"agent"`
	Model      string         `json:"model,omitempty"`
	ProviderID string         `json:"provider_id,omitempty"`
	Effort     Effort         `json:"effort,omitempty"`
	Mode       PermissionMode `json:"mode"`
	// Said is what the user said that led to this, when it was the user.
	Said string `json:"said,omitempty"`
	// Users means that no boss had it do this: the user began it, or the task it helps. Left out by a Rift that cannot tell.
	Users bool `json:"users,omitempty"`
	// Merges means that its agent can be handed back what it wrote before, to make one message of it (decision 0291).
	Merges bool `json:"merges,omitempty"`
}

// HubPlace is a project as another device can tell it: by its repository, or else by its name.
type HubPlace struct {
	Repo    string `json:"repo,omitempty"`
	RepoDir string `json:"repo_dir,omitempty"`
	Name    string `json:"name,omitempty"`
	// Path is set when it can only be the project at that path there; a Rift from before goes by the rest.
	Path string `json:"path,omitempty"`
}

// HubCall has another device do what a task's agent asked for (POST /v1/hub/calls). The same ID is done once.
type HubCall struct {
	ID     string    `json:"id"`
	Caller HubCaller `json:"caller"`
	// Find only asks whether the task or the thing on the board with this ID is there; Check only whether Request could
	// be done there.
	Find  string `json:"find,omitempty"`
	Check bool   `json:"check,omitempty"`
	// Projects only asks a device whose Info says it tells them for its projects, as far as the calling boss may know.
	Projects bool `json:"projects,omitempty"`
	// Read only asks a device whose Info says that it settles how the user heard what came of these tasks, which its boss
	// gave the device that calls.
	Read []string `json:"read,omitempty"`
	// AtWork only asks a device whose Info says it tells that which of these tasks it is still at (decision 0284).
	AtWork []string `json:"at_work,omitempty"`
	// Cleaned only tells the device where the boss is, when its Info says that it hears of that, what the user had cleaned
	// on the one that calls (decision 0289).
	Cleaned *CleanedNote `json:"cleaned,omitempty"`
	// Place is the project Request is about, for a device where it goes by another name.
	Place *HubPlace `json:"place,omitempty"`
	// Places are the projects a boss looks into the memories of.
	Places  []HubPlace      `json:"places,omitempty"`
	Request AgentHubRequest `json:"request"`
	// Words are those Request names as what the user said, as found by the device that calls. It never takes them from an
	// agent.
	Words *TodoWords `json:"words,omitempty"`
	// FromDeviceID and ExtensionID say what a copy is to be made of.
	FromDeviceID string `json:"from_device_id,omitempty"`
	ExtensionID  string `json:"extension_id,omitempty"`
	// Handover is about a thing on the board that goes from one of the two to the other.
	Handover *TodoHandover `json:"handover,omitempty"`
	// Ref is what is done instead of the thing Request is about, when another device than the one that is asked keeps it: as
	// the device that calls found it, never as an agent wrote it.
	Ref *TodoRef `json:"ref,omitempty"`
	// WorksLined are the works for which something still waits in line on the device that calls: they are not done yet.
	WorksLined []string `json:"works_lined,omitempty"`
}

// HubAnswer is what came of a HubCall.
type HubAnswer struct {
	Text string `json:"text,omitempty"`
	// Brief means that Text is as short as Request.Brief asked for; a Rift from before does not do that.
	Brief bool `json:"brief,omitempty"`
	// Found answers Find; TaskID is the task that was started, or that does the thing that was found. Title is that of
	// either.
	Found  bool   `json:"found,omitempty"`
	TaskID string `json:"task_id,omitempty"`
	Title  string `json:"title,omitempty"`
	// ReplaceAsk goes with a thing that was found while the user is asked whether that may be done instead.
	ReplaceAsk *TodoRef `json:"replace_ask,omitempty"`
	// Why says what keeps this device from doing what was checked, empty when nothing does; Busy is how many tasks are
	// at work there.
	Why  string `json:"why,omitempty"`
	Busy int    `json:"busy,omitempty"`
	// Held means that a message waits there for the user to have the task go on.
	Held bool `json:"held,omitempty"`
	// Tools is what the device has, for what is about devices.
	Tools *DeviceTools `json:"tools,omitempty"`
	// Images is how many of the request's images were taken along; a Rift from before takes none and does not say so.
	Images int `json:"images,omitempty"`
	// Handover answers HubCall.Handover.
	Handover *TodoHanded `json:"handover,omitempty"`
	// Projects answers HubCall.Projects.
	Projects []BossProject `json:"projects,omitempty"`
	// Read answers HubCall.Read, without those nobody there knows anything of.
	Read []ReadOf `json:"read,omitempty"`
	// AtWork answers HubCall.AtWork with those that are. AtWait are the ones among them that only wait for a folder of a work,
	// and take no place meanwhile; also the task that was just started, if it does (decision 0296).
	AtWork []string `json:"at_work,omitempty"`
	AtWait []string `json:"at_wait,omitempty"`
	// Project is the project that would be made, or was. Taken says which one here already goes by its name.
	Project *ProjectPlan `json:"project,omitempty"`
	Taken   string       `json:"taken,omitempty"`
	// Memories answers HubMemory: without their text unless one was asked for by its id. More is how many did not fit.
	Memories []Memory `json:"memories,omitempty"`
	More     int      `json:"more,omitempty"`
	// Work is the one that was made or changed.
	Work *Work `json:"work,omitempty"`
}

// ProjectHold is what a boss has to do with a project.
type ProjectHold string

const (
	// HoldMain is that it belongs to the boss, HoldAlso that it belongs to another and this one looks after it as well,
	// HoldNone that it has no boss.
	HoldMain ProjectHold = "main"
	HoldAlso ProjectHold = "also"
	HoldNone ProjectHold = "none"
)

// BossProject is a project as a device tells a boss of it (decision 0260): never its scripts or variables.
type BossProject struct {
	Path string      `json:"path"`
	Name string      `json:"name"`
	Hold ProjectHold `json:"hold"`
	// ByAddress means that it belongs to the boss only for the address of its repository.
	ByAddress bool `json:"by_address,omitempty"`
	// Repo, RepoDir and Group tell whether projects of two devices are one, as in Project.
	Repo    string       `json:"repo,omitempty"`
	RepoDir string       `json:"repo_dir,omitempty"`
	Group   ProjectGroup `json:"group"`
}

// HubReport is word on work done for a task of another device (POST /v1/hub/reports), sent until it is taken.
type HubReport struct {
	ID           string      `json:"id"`
	ParentTaskID string      `json:"parent_task_id"`
	From         MessageFrom `json:"from"`
	Text         string      `json:"text"`
	// CategoryID is that of the work: its boss stands in for a ParentTaskID that is gone.
	CategoryID string `json:"category_id,omitempty"`
}

// ToolKind is what a DeviceTool is.
type ToolKind string

const (
	ToolSkill   ToolKind = "skill"
	ToolMCP     ToolKind = "mcp"
	ToolCommand ToolKind = "command"
	ToolSystem  ToolKind = "system"
	// ToolOther is what the user says of a device, such as being in the company's network.
	ToolOther ToolKind = "other"
)

// DeviceTool is something a task may need that a device has.
type DeviceTool struct {
	Kind ToolKind `json:"kind"`
	Name string   `json:"name"`
	Note string   `json:"note,omitempty"`
	// Agents are those that can use it, nil for all; Off means none until the user switches it on.
	Agents []AgentKind `json:"agents,omitempty"`
	Off    bool        `json:"off,omitempty"`
	// ID names it in the library it can be copied from.
	ID string `json:"id,omitempty"`
}

// DeviceTools is what a device has (GET /v1/capabilities): names only, never how to reach an MCP server.
type DeviceTools struct {
	Tools []DeviceTool `json:"tools"`
}

// OwnTool is something the user says a device has.
type OwnTool struct {
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
}
