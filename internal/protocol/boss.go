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
	// AddProject puts a project, by its path, into the category.
	AddProject string `json:"add_project,omitempty"`
}

// Category is one kind of business the user keeps apart from others, such as work: its projects on this device and how
// its boss works.
type Category struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Projects []string `json:"projects"`
	Ways     BossWays `json:"ways"`
	// BossTaskID is the boss's own conversation; empty until there is one.
	BossTaskID string `json:"boss_task_id,omitempty"`
	// CanUndo means the last change of Ways or Projects can be taken back.
	CanUndo bool `json:"can_undo,omitempty"`
}

// CategoryChange changes a category (PUT /v1/categories/{id}) or makes one (POST /v1/categories); Projects, when set,
// replaces the list.
type CategoryChange struct {
	Name     *string     `json:"name,omitempty"`
	Projects *[]string   `json:"projects,omitempty"`
	Ways     *WaysChange `json:"ways,omitempty"`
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
