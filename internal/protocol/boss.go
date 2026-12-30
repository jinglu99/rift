package protocol

// BossStyle is how much a boss settles by itself.
type BossStyle string

const (
	// StyleQuiet settles what is ordinary and sums up once a day; StyleSteady tells of each batch and asks when unsure;
	// StyleClose asks before it hands out work or merges.
	StyleQuiet  BossStyle = "quiet"
	StyleSteady BossStyle = "steady"
	StyleClose  BossStyle = "close"
)

// BossWays is how the boss of a category works. It belongs to the category, so another boss goes on the same way.
type BossWays struct {
	Name  string    `json:"name"`
	Style BossStyle `json:"style"`
	// Talk says how to write to the user; Batch how much to gather before checking and merging it at once.
	Talk  string `json:"talk"`
	Batch string `json:"batch"`
	// Worker is the agent work goes to when nobody said which.
	Worker AgentKind `json:"worker"`
	// WorkerMode is what the tasks it gives work to may do without asking the user.
	WorkerMode PermissionMode `json:"worker_mode"`
	// Hands is how many tasks may be at work at a time.
	Hands int `json:"hands"`
	// QuietFrom and QuietTo, such as 22:00 and 09:00, are when only what is major may disturb the user; empty means never.
	QuietFrom string `json:"quiet_from,omitempty"`
	QuietTo   string `json:"quiet_to,omitempty"`
	// Wishes are the user's own words, one each.
	Wishes []string `json:"wishes"`
}

// WaysChange changes some of a boss's ways; what is missing stays.
type WaysChange struct {
	Name       *string         `json:"name,omitempty"`
	Style      *BossStyle      `json:"style,omitempty"`
	Talk       *string         `json:"talk,omitempty"`
	Batch      *string         `json:"batch,omitempty"`
	Worker     *AgentKind      `json:"worker,omitempty"`
	WorkerMode *PermissionMode `json:"worker_mode,omitempty"`
	Hands      *int            `json:"hands,omitempty"`
	// Quiet is the time as 22:00-09:00; empty ends it.
	Quiet   *string `json:"quiet,omitempty"`
	AddWish string  `json:"add_wish,omitempty"`
	// WishAsksLess means that with AddWish the boss will no longer ask about something it asks about now.
	WishAsksLess bool   `json:"wish_asks_less,omitempty"`
	DropWish     string `json:"drop_wish,omitempty"`
	// AddProject has the boss look after a project, by its path: as well, when that belongs to another.
	AddProject string `json:"add_project,omitempty"`
	// Queue has what waits for room go on beginning by itself, or stand still (decision 0270).
	Queue *bool `json:"queue,omitempty"`
}

// Avatar is how a boss looks: a picture, else a character or two or an emoji on a color. With none of them it is the last
// character of its name.
type Avatar struct {
	Text  string `json:"text,omitempty"`
	Color string `json:"color,omitempty"`
	// Image is a square JPEG; a PNG will do in a change.
	Image []byte `json:"image,omitempty"`
}

// AvatarRule is what the user's devices tell each other of it; the one with the higher N counts.
type AvatarRule struct {
	N    int64  `json:"n"`
	Look Avatar `json:"look"`
}

// Category is what one boss looks after and keeps apart from the others: its projects on this device and how it works.
// Users know it only by the boss (decision 0214).
type Category struct {
	ID string `json:"id"`
	// Name is what the boss is in charge of, in the user's words; the same as its own name when they said nothing.
	Name     string   `json:"name"`
	Projects []string `json:"projects"`
	// Also are the projects here that belong to another boss, which this one looks after as well.
	Also   []string `json:"also"`
	Ways   BossWays `json:"ways"`
	Avatar Avatar   `json:"avatar"`
	// BossTaskID is the boss's own conversation and HomeDeviceID the device that is on; empty until there is one. While
	// there are several, these are of the one on this device, if any.
	BossTaskID   string `json:"boss_task_id,omitempty"`
	HomeDeviceID string `json:"home_device_id,omitempty"`
	// Bosses are all there are: more than one only until the user picked which to keep.
	Bosses []BossAt `json:"bosses"`
	// CanUndo means the last change can be taken back.
	CanUndo bool `json:"can_undo,omitempty"`
	// Matched are the projects here that belong to it by the address of their repository.
	Matched []string `json:"matched"`
	// Repos are how the addresses of its repositories begin, such as code.example.com/team; the longest match counts.
	// Devices are the only ones its work may be done on, empty for any. Extensions are the skills and MCP servers only
	// its tasks load, as skill:name and mcp:name. Those three and Name are the same on all of the user's devices.
	Repos      []string `json:"repos"`
	Devices    []string `json:"devices"`
	Extensions []string `json:"extensions"`
	// Auto is whether this device begins what is next for it by itself.
	Auto AutoStart `json:"auto"`
	// Off means the user does without this boss: there is none at work, and its projects count as nobody's. What it knew,
	// its ways and Devices stay in force.
	Off bool `json:"off,omitempty"`
	// Reach is how its boss may ask others for help, by their category; without a word on one the user is asked, unless
	// both can use the same devices.
	Reach map[string]BossReach `json:"reach"`
	// Clean is whether what its tasks are done with is put away by itself; missing from a riftd that cannot.
	Clean *AutoClean `json:"clean,omitempty"`
	// CleanMore is what is cleaned beyond the usual; missing from a riftd that knows no such rules.
	CleanMore *CleanMore `json:"clean_more,omitempty"`
	// Models is which models its work may use, and WorkerModel what it is given to when nobody said which; without an
	// agent that is what the boss uses itself (decision 0268). Missing from a riftd that knows no such limit.
	Models      *ModelLimit  `json:"models,omitempty"`
	WorkerModel *ModelChoice `json:"worker_model,omitempty"`
	// QueueOff means the user has what waits for room not begin by itself (decision 0270).
	QueueOff bool `json:"queue_off,omitempty"`
	// Clash means two devices changed those at the same time and the stricter is in force until the user has looked.
	Clash bool `json:"clash,omitempty"`
}

// AutoStart has a device begin what is next on the board, one thing at a time, while it has nothing to do.
type AutoStart struct {
	On     bool `json:"on"`
	PerDay int  `json:"per_day"`
	// Today is how many were begun today.
	Today int `json:"today,omitempty"`
}

// CategoryRule is what the user's devices tell each other of a category; of two, the one with the higher N counts.
type CategoryRule struct {
	ID         string   `json:"id"`
	N          int64    `json:"n"`
	Name       string   `json:"name"`
	Repos      []string `json:"repos"`
	Devices    []string `json:"devices"`
	Extensions []string `json:"extensions"`
}

// BossAt is a boss at work: its conversation and the device that is on. Ways are what it goes by while there is another
// one, N how often its device changed them.
type BossAt struct {
	TaskID   string   `json:"task_id"`
	DeviceID string   `json:"device_id"`
	N        int64    `json:"n"`
	Ways     BossWays `json:"ways"`
}

// BossRule is what the user's devices tell each other of a category's boss (decision 0213). Of two Ways, those with the
// higher N count. Living and Gone only ever come together: a boss is at work while nobody knows it to have handed over.
type BossRule struct {
	ID     string   `json:"id"`
	N      int64    `json:"n"`
	Ways   BossWays `json:"ways"`
	Living []BossAt `json:"living"`
	Gone   []string `json:"gone"`
	// Avatar is missing until the user picked one.
	Avatar *AvatarRule `json:"avatar,omitempty"`
	// Off is missing until the user once did without it.
	Off *OffRule `json:"off,omitempty"`
	// Reach is missing until the user said something of it.
	Reach *ReachRule `json:"reach,omitempty"`
	// Clean is missing until the user once turned it on.
	Clean *CleanRule `json:"clean,omitempty"`
	// CleanMore is missing until the user once changed it.
	CleanMore *CleanMoreRule `json:"clean_more,omitempty"`
	// Models and WorkerModel are missing until the user once set them.
	Models      *ModelLimitRule  `json:"models,omitempty"`
	WorkerModel *WorkerModelRule `json:"worker_model,omitempty"`
	// Queue is missing until the user once stopped the line.
	Queue *QueueRule `json:"queue,omitempty"`
}

// ReachMode is what happens before a boss writes to another.
type ReachMode string

const (
	// ReachAsk shows the user the words each time; ReachFree sends them; ReachNever does not.
	ReachAsk   ReachMode = "ask"
	ReachFree  ReachMode = "free"
	ReachNever ReachMode = "never"
)

// BossReach is the user's word on one direction. Devices are those the other could use when they said free, none for any:
// with more the user is asked again.
type BossReach struct {
	Mode    ReachMode `json:"mode"`
	Devices []string  `json:"devices"`
	// Models are the ones the other could use then; missing from before there were limits.
	Models *ModelLimit `json:"models,omitempty"`
}

// ReachRule is what the user's devices tell each other of that; the one with the higher N counts.
type ReachRule struct {
	N  int64                `json:"n"`
	To map[string]BossReach `json:"to"`
}

// OffRule says whether the user does without a boss; the one with the higher N counts.
type OffRule struct {
	N  int64 `json:"n"`
	On bool  `json:"on"`
}

// CategorySync is what one device knows of the categories (POST /v1/category-sync); the answer is what the other knew.
type CategorySync struct {
	Rules []CategoryRule `json:"rules"`
	// Bosses is null from a device from before there was one boss for all of them.
	Bosses []BossRule `json:"bosses"`
}

// CategoryChange changes a category (PUT /v1/categories/{id}) or makes one (POST /v1/categories); Projects, when set,
// replaces the list.
type CategoryChange struct {
	Name     *string   `json:"name,omitempty"`
	Projects *[]string `json:"projects,omitempty"`
	// Also replaces what it looks after as well.
	Also *[]string `json:"also,omitempty"`
	// ProjectsWere and AlsoWere are those two as the client read them: only what differs from them is changed.
	ProjectsWere *[]string   `json:"projects_were,omitempty"`
	AlsoWere     *[]string   `json:"also_were,omitempty"`
	Ways         *WaysChange `json:"ways,omitempty"`
	// Avatar replaces the one there is.
	Avatar *Avatar `json:"avatar,omitempty"`
	// Repos, Devices and Extensions replace what there is.
	Repos      *[]string `json:"repos,omitempty"`
	Devices    *[]string `json:"devices,omitempty"`
	Extensions *[]string `json:"extensions,omitempty"`
	// Auto replaces what there is.
	Auto *AutoStart `json:"auto,omitempty"`
	// Settled ends a clash: what is in force is right.
	Settled bool `json:"settled,omitempty"`
	// KeepBoss is the conversation of the boss to keep where there are several; the others hand over to it.
	KeepBoss string `json:"keep_boss,omitempty"`
	// Off does without the boss, or with false has it back, to be started anew.
	Off *bool `json:"off,omitempty"`
	// Reach changes how its boss may ask the others it names.
	Reach map[string]ReachMode `json:"reach,omitempty"`
	// Clean changes whether what is done is put away by itself.
	Clean *CleanChange `json:"clean,omitempty"`
	// CleanMore changes what is cleaned beyond the usual.
	CleanMore *CleanMoreChange `json:"clean_more,omitempty"`
	// Models replaces the limit there is; a source without a host is allowed for the server it has now. WorkerModel
	// replaces what work is given to.
	Models      *ModelLimit  `json:"models,omitempty"`
	WorkerModel *ModelChoice `json:"worker_model,omitempty"`
}

// StartBossRequest opens the conversation of a category's boss (POST /v1/categories/{id}/boss). Fresh has a new one
// take over from the one there is. ProviderID, Model and Effort are for a new one; without them it goes on with those of
// the old one, or the agent's own login.
type StartBossRequest struct {
	Fresh      bool   `json:"fresh,omitempty"`
	ProviderID string `json:"provider_id,omitempty"`
	Model      string `json:"model,omitempty"`
	Effort     Effort `json:"effort,omitempty"`
}
