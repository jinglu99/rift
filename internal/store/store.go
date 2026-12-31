// Package store persists tasks and their event logs in SQLite.
package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"reflect"
	"strings"
	"time"

	"rift/internal/protocol"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")

// migrations are append-only: entry i moves the schema from user_version i to i+1.
var migrations = []string{
	`CREATE TABLE tasks (
		id TEXT PRIMARY KEY, title TEXT NOT NULL, agent TEXT NOT NULL, workdir TEXT NOT NULL,
		permission_mode TEXT NOT NULL, status TEXT NOT NULL, agent_session_id TEXT NOT NULL,
		model TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
		last_seq INTEGER NOT NULL DEFAULT 0, last_error TEXT NOT NULL DEFAULT '');
	CREATE TABLE events (
		task_id TEXT NOT NULL, seq INTEGER NOT NULL, data TEXT NOT NULL, PRIMARY KEY (task_id, seq));
	CREATE TABLE client_msgs (
		task_id TEXT NOT NULL, client_msg_id TEXT NOT NULL, PRIMARY KEY (task_id, client_msg_id));`,
	`CREATE TABLE queued_msgs (
		seq INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL UNIQUE, task_id TEXT NOT NULL,
		text TEXT NOT NULL, created_at TEXT NOT NULL);
	CREATE INDEX queued_msgs_task ON queued_msgs (task_id, seq);`,
	`CREATE TABLE side_questions (
		seq INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL UNIQUE,
		task_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
		question TEXT NOT NULL, answer TEXT NOT NULL DEFAULT '', status TEXT NOT NULL,
		error TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, answered_at TEXT NOT NULL DEFAULT '');
	CREATE INDEX side_questions_task ON side_questions (task_id, seq);`,
	`ALTER TABLE tasks ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;`,
	// Search index of conversation text (decision 0054); rows are derived from events, so the backfill can always be redone.
	newEventText + `
	INSERT INTO event_text (text, task_id, seq)
		SELECT json_extract(data, '$.text'), task_id, seq FROM events
		WHERE json_extract(data, '$.type') IN ('user_message', 'assistant_text')
			AND coalesce(json_extract(data, '$.parent_tool_use_id'), '') = ''
			AND coalesce(json_extract(data, '$.text'), '') <> '';`,
	`ALTER TABLE tasks ADD COLUMN plan_mode INTEGER NOT NULL DEFAULT 0;`,
	`ALTER TABLE tasks ADD COLUMN created_by TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN created_by_name TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE queued_msgs ADD COLUMN attachments TEXT NOT NULL DEFAULT '';
	CREATE TABLE attachments (
		id TEXT PRIMARY KEY,
		task_id TEXT NOT NULL DEFAULT '',
		owner_key TEXT NOT NULL DEFAULT '',
		name TEXT NOT NULL,
		mime TEXT NOT NULL,
		size INTEGER NOT NULL,
		kind TEXT NOT NULL,
		disk_name TEXT NOT NULL,
		created_at TEXT NOT NULL
	);
	CREATE INDEX attachments_task ON attachments (task_id);
	CREATE INDEX attachments_staging ON attachments (task_id, created_at);`,
	`ALTER TABLE tasks ADD COLUMN chat INTEGER NOT NULL DEFAULT 0;`,
	`ALTER TABLE tasks ADD COLUMN agent_device_id TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN provider_id TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE tasks ADD COLUMN effort TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN profile_id TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE tasks ADD COLUMN forked_from_task_id TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN forked_from_seq INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE tasks ADD COLUMN worktree_of TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN branch TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN context_tokens INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE tasks ADD COLUMN context_max_tokens INTEGER NOT NULL DEFAULT 0;
	ALTER TABLE tasks ADD COLUMN fork_session_id TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN fork_at TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE tasks ADD COLUMN agent_home TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE tasks ADD COLUMN pinned_at TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN fork_init INTEGER NOT NULL DEFAULT 0;
	CREATE TABLE kept_dirs (path TEXT PRIMARY KEY, maker TEXT NOT NULL DEFAULT '');`,
	secureEventText,
	`ALTER TABLE tasks ADD COLUMN worktree_base TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN worktree_repos TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE tasks ADD COLUMN active_at TEXT NOT NULL DEFAULT '';
	UPDATE tasks SET active_at = coalesce((
		SELECT json_extract(data, '$.ts') FROM events
		WHERE task_id = tasks.id AND json_extract(data, '$.type') IN ('user_message', 'turn_done')
			AND coalesce(json_extract(data, '$.parent_tool_use_id'), '') = ''
		ORDER BY seq DESC LIMIT 1), updated_at);`,
	`ALTER TABLE tasks ADD COLUMN seen_at TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN opened_at TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE tasks ADD COLUMN parent_task_id TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN role TEXT NOT NULL DEFAULT '';
	ALTER TABLE queued_msgs ADD COLUMN sender TEXT NOT NULL DEFAULT '';
	CREATE TABLE task_cards (task_id TEXT PRIMARY KEY REFERENCES tasks (id) ON DELETE CASCADE, data TEXT NOT NULL);
	CREATE TABLE hub_owed (task_id TEXT PRIMARY KEY REFERENCES tasks (id) ON DELETE CASCADE);
	CREATE TABLE hub_reports (
		seq INTEGER PRIMARY KEY AUTOINCREMENT, parent_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
		sender TEXT NOT NULL, text TEXT NOT NULL, created_at TEXT NOT NULL);
	CREATE INDEX hub_reports_parent ON hub_reports (parent_id, seq);`,
	`ALTER TABLE tasks ADD COLUMN category_id TEXT NOT NULL DEFAULT '';`,
	`CREATE TABLE todos (
		id TEXT PRIMARY KEY, state TEXT NOT NULL, task_id TEXT NOT NULL DEFAULT '', data TEXT NOT NULL,
		done_at TEXT NOT NULL DEFAULT '', version INTEGER NOT NULL);
	CREATE INDEX todos_task ON todos (task_id) WHERE task_id != '';
	CREATE TABLE todo_talk (
		seq INTEGER PRIMARY KEY AUTOINCREMENT, todo_id TEXT NOT NULL REFERENCES todos (id) ON DELETE CASCADE, data TEXT NOT NULL);
	CREATE INDEX todo_talk_todo ON todo_talk (todo_id, seq);`,
	`ALTER TABLE tasks ADD COLUMN parent_device_id TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN parent_role TEXT NOT NULL DEFAULT '';
	CREATE TABLE hub_away (
		task_id TEXT PRIMARY KEY, parent_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE, device_id TEXT NOT NULL,
		title TEXT NOT NULL, busy INTEGER NOT NULL, last_report TEXT NOT NULL DEFAULT '');
	CREATE INDEX hub_away_parent ON hub_away (parent_id);
	CREATE TABLE hub_out (
		id TEXT PRIMARY KEY, device_id TEXT NOT NULL, parent_id TEXT NOT NULL, sender TEXT NOT NULL, text TEXT NOT NULL,
		created_at TEXT NOT NULL);`,
	`CREATE TABLE boss_asks (
		id TEXT PRIMARY KEY, out INTEGER NOT NULL, category TEXT NOT NULL, other TEXT NOT NULL, task_id TEXT NOT NULL,
		device_id TEXT NOT NULL, title TEXT NOT NULL, open INTEGER NOT NULL, created_at TEXT NOT NULL);`,
	`ALTER TABLE tasks ADD COLUMN cut_off TEXT NOT NULL DEFAULT '';`,
	`CREATE TABLE task_stops (
		task_id TEXT PRIMARY KEY REFERENCES tasks (id) ON DELETE CASCADE, by_task TEXT NOT NULL, title TEXT NOT NULL,
		category TEXT NOT NULL, wanted INTEGER NOT NULL);`,
	`ALTER TABLE hub_owed ADD COLUMN since TEXT NOT NULL DEFAULT '';`,
	// What was said before this was kept counts as read.
	`ALTER TABLE tasks ADD COLUMN read_to TEXT NOT NULL DEFAULT '';
	ALTER TABLE tasks ADD COLUMN unread INTEGER NOT NULL DEFAULT 0;
	UPDATE tasks SET read_to = updated_at WHERE role IN ('boss', 'boss_chat');`,
}

const (
	newEventText = `CREATE VIRTUAL TABLE event_text USING fts5(text, task_id UNINDEXED, seq UNINDEXED, tokenize='trigram');`
	// Without this a deleted row leaves its words in the index, next to a marker saying they are gone (decision 0129).
	secureEventText = `INSERT INTO event_text (event_text, rank) VALUES ('secure-delete', 1);`
)

type Store struct {
	db  *sql.DB
	now func() time.Time
}

func Open(ctx context.Context, path string) (*Store, error) {
	keepPrivate(path)
	// Conversations are deleted for good, so SQLite must overwrite what it frees (decision 0129).
	db, err := OpenSQLite(ctx, path, migrations, "riftd", "secure_delete(1)")
	if err != nil {
		return nil, err
	}
	return &Store{db: db, now: time.Now}, nil
}

// keepPrivate has the database at path open to its user alone. SQLite gives its side files the mode of the database, so
// that has to be right before it opens; those from before get it here. Whatever goes wrong is no reason not to start.
func keepPrivate(path string) {
	// SQLite itself says what is wrong when it cannot be made.
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600); err == nil {
		_ = f.Close()
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(p, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("store: %s stays open to others on this computer: %v", p, err)
		}
	}
}

func (s *Store) Close() error { return s.db.Close() }

// OpenSQLite opens a WAL database, with pragmas such as "secure_delete(1)" set on every connection, and applies
// FileURI names the database at path; written as it is, a # or ? in a folder's name would cut it short.
func FileURI(path string) string { return "file:" + (&url.URL{Path: path}).EscapedPath() }

// append-only migrations tracked by user_version.
func OpenSQLite(ctx context.Context, path string, migrations []string, program string, pragmas ...string) (*sql.DB, error) {
	dsn := FileURI(path) + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	for _, p := range pragmas {
		dsn += "&_pragma=" + p
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	// One connection serialises writers; the load is a handful of requests at a time.
	db.SetMaxOpenConns(1)
	if err := migrate(ctx, db, migrations, program); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func migrate(ctx context.Context, db *sql.DB, migrations []string, program string) error {
	var v int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if v > len(migrations) {
		return fmt.Errorf("数据库版本 %d 比这个 %s 支持的 %d 新，请升级 %s", v, program, len(migrations), program)
	}
	for i := v; i < len(migrations); i++ {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return fmt.Errorf("set schema version: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", i+1, err)
		}
	}
	return nil
}

func (s *Store) stamp() string { return s.now().UTC().Format(time.RFC3339Nano) }

const taskCols = `id, title, agent, workdir, permission_mode, status, agent_session_id, model, created_at, updated_at, last_seq, last_error, archived, plan_mode, created_by, created_by_name, chat, agent_device_id, provider_id, effort, forked_from_task_id, forked_from_seq, worktree_of, branch, context_tokens, context_max_tokens, agent_home, pinned_at, worktree_base, worktree_repos, active_at, seen_at, opened_at, parent_task_id, role, category_id, parent_device_id, parent_role, cut_off, read_to, unread`

// taskFields are t's fields in taskCols order, for scanning and inserting.
func taskFields(t *protocol.Task) []any {
	return []any{&t.ID, &t.Title, &t.Agent, &t.Workdir, &t.PermissionMode, &t.Status, &t.AgentSessionID,
		&t.Model, &t.CreatedAt, &t.UpdatedAt, &t.LastSeq, &t.LastError, &t.Archived, &t.PlanMode, &t.CreatedBy, &t.CreatedByName, &t.Chat,
		&t.AgentDeviceID, &t.ProviderID, &t.Effort, &t.ForkedFromTaskID, &t.ForkedFromSeq, &t.WorktreeOf, &t.Branch,
		&t.ContextTokens, &t.ContextMaxTokens, &t.AgentHome, &t.PinnedAt,
		&t.WorktreeBase, &taskRepos{&t.WorktreeRepos}, &t.ActiveAt, &t.SeenAt, &t.OpenedAt, &t.ParentTaskID, &t.Role, &t.CategoryID,
		&t.ParentDeviceID, &t.ParentRole, &cutOff{&t.CutOff}, &t.ReadTo, &t.Unread}
}

// taskRepos stores a task's repositories as JSON in one column, empty when it has none.
type taskRepos struct{ list *[]protocol.TaskRepo }

func (r taskRepos) Value() (driver.Value, error) {
	if len(*r.list) == 0 {
		return "", nil
	}
	b, err := json.Marshal(*r.list)
	return string(b), err
}

func (r *taskRepos) Scan(v any) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("worktree_repos is a %T", v)
	}
	if s == "" {
		return nil
	}
	return json.Unmarshal([]byte(s), r.list)
}

// cutOff stores a task's CutOff as JSON in one column, empty when it has none.
type cutOff struct{ c **protocol.CutOff }

func (r cutOff) Value() (driver.Value, error) {
	if *r.c == nil {
		return "", nil
	}
	b, err := json.Marshal(*r.c)
	return string(b), err
}

func (r *cutOff) Scan(v any) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("cut_off is a %T", v)
	}
	*r.c = nil
	if s == "" {
		return nil
	}
	return json.Unmarshal([]byte(s), r.c)
}

func scanTask(row interface{ Scan(...any) error }) (protocol.Task, error) {
	var t protocol.Task
	err := row.Scan(taskFields(&t)...)
	return t, err
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func insertTask(ctx context.Context, db execer, t protocol.Task) error {
	f := taskFields(&t)
	args := make([]any, len(f))
	for i, p := range f {
		args[i] = reflect.ValueOf(p).Elem().Interface()
	}
	_, err := db.ExecContext(ctx, `INSERT INTO tasks (`+taskCols+`) VALUES (?`+strings.Repeat(",?", len(f)-1)+`)`, args...)
	if err != nil {
		return fmt.Errorf("insert task: %w", err)
	}
	return nil
}

// CreateTask inserts t, filling in the timestamps; LastSeq starts at 0.
func (s *Store) CreateTask(ctx context.Context, t protocol.Task) (protocol.Task, error) {
	t.CreatedAt, t.UpdatedAt, t.LastSeq = s.stamp(), s.stamp(), 0
	t.ActiveAt = t.CreatedAt
	if err := insertTask(ctx, s.db, t); err != nil {
		return protocol.Task{}, err
	}
	return t, nil
}

// SetContext records the context the agent used, leaving updated_at alone so the task keeps its place.
func (s *Store) SetContext(ctx context.Context, id string, tokens, max int64) (protocol.Task, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE tasks SET context_tokens=?, context_max_tokens=? WHERE id=?`, tokens, max, id)
	if err != nil {
		return protocol.Task{}, fmt.Errorf("set context: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return protocol.Task{}, ErrNotFound
	}
	return s.Task(ctx, id)
}

// UpdateTask writes the mutable fields; id, timestamps of creation and last_seq are owned by the store.
func (s *Store) UpdateTask(ctx context.Context, t protocol.Task) (protocol.Task, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE tasks SET title=?, permission_mode=?, status=?, model=?, provider_id=?, effort=?, last_error=?, archived=?, plan_mode=?, agent_session_id=?, agent_home=?, cut_off=?, updated_at=? WHERE id=?`,
		t.Title, t.PermissionMode, t.Status, t.Model, t.ProviderID, t.Effort, t.LastError, t.Archived, t.PlanMode, t.AgentSessionID, t.AgentHome, cutOff{&t.CutOff}, s.stamp(), t.ID)
	if err != nil {
		return protocol.Task{}, fmt.Errorf("update task: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return protocol.Task{}, ErrNotFound
	}
	return s.Task(ctx, t.ID)
}

// SetTitle changes only the title: a title riftd finds itself must not make a task the user has looked at look new.
func (s *Store) SetTitle(ctx context.Context, id, title string) (protocol.Task, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE tasks SET title=? WHERE id=?`, title, id)
	if err != nil {
		return protocol.Task{}, fmt.Errorf("set title: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return protocol.Task{}, ErrNotFound
	}
	return s.Task(ctx, id)
}

// SetCutOff changes only what a task was cut off by, leaving updated_at alone: what the user does about it is no news.
func (s *Store) SetCutOff(ctx context.Context, id string, c *protocol.CutOff) (protocol.Task, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE tasks SET cut_off=? WHERE id=?`, cutOff{&c}, id)
	if err != nil {
		return protocol.Task{}, fmt.Errorf("set cut off: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return protocol.Task{}, ErrNotFound
	}
	return s.Task(ctx, id)
}

// SetArchived changes only the archive flag, leaving updated_at alone so an unarchived task returns to its place.
func (s *Store) SetArchived(ctx context.Context, id string, archived bool) (protocol.Task, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE tasks SET archived=? WHERE id=?`, archived, id)
	if err != nil {
		return protocol.Task{}, fmt.Errorf("archive task: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return protocol.Task{}, ErrNotFound
	}
	return s.Task(ctx, id)
}

func (s *Store) Task(ctx context.Context, id string) (protocol.Task, error) {
	t, err := scanTask(s.db.QueryRowContext(ctx, `SELECT `+taskCols+` FROM tasks WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.Task{}, ErrNotFound
	}
	if err != nil {
		return protocol.Task{}, fmt.Errorf("read task: %w", err)
	}
	return t, nil
}

// DeleteAll removes every task with its events, for an account switch.
func (s *Store) DeleteAll(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("delete tasks: %w", err)
	}
	defer tx.Rollback()
	// Emptying the search index row by row takes seconds per megabyte, longer than a login may take.
	for _, q := range []string{`DELETE FROM events`, `DROP TABLE event_text`, newEventText, secureEventText, `DELETE FROM client_msgs`, `DELETE FROM queued_msgs`, `DELETE FROM attachments`, `DELETE FROM todos`, `DELETE FROM hub_out`, `DELETE FROM boss_asks`, `DELETE FROM tasks`} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("delete tasks: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("delete tasks: %w", err)
	}
	s.wipeWAL(ctx)
	return nil
}

func (s *Store) Tasks(ctx context.Context) ([]protocol.Task, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+taskCols+` FROM tasks ORDER BY updated_at DESC, id`)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	defer rows.Close()
	out := []protocol.Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, fmt.Errorf("scan task: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// AppendEvent assigns the task's next seq and a timestamp, stores the event and returns it.
func (s *Store) AppendEvent(ctx context.Context, ev protocol.Event) (protocol.Event, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return protocol.Event{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()
	ev.TS = s.stamp()
	if err := tx.QueryRowContext(ctx, `UPDATE tasks SET last_seq = last_seq + 1, updated_at = ?, active_at = max(active_at, ?) WHERE id = ? RETURNING last_seq`,
		ev.TS, ev.ActiveAt(), ev.TaskID).Scan(&ev.Seq); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return protocol.Event{}, ErrNotFound
		}
		return protocol.Event{}, fmt.Errorf("next seq: %w", err)
	}
	if err := insertEvent(ctx, tx, ev); err != nil {
		return protocol.Event{}, err
	}
	if err := tx.Commit(); err != nil {
		return protocol.Event{}, fmt.Errorf("commit event: %w", err)
	}
	return ev, nil
}

// Events returns the task's events with seq > since, oldest first; limit <= 0 means all.
func (s *Store) Events(ctx context.Context, taskID string, since int64, limit int) ([]protocol.Event, error) {
	return s.events(ctx, `SELECT data FROM events WHERE task_id=? AND seq>? ORDER BY seq LIMIT ?`, taskID, since, limit)
}

// Talk returns what a task's conversation is told by, oldest first: messages, answers, the ends of turns and rewinds.
func (s *Store) Talk(ctx context.Context, taskID string) ([]protocol.Event, error) {
	return s.events(ctx, `SELECT data FROM events WHERE task_id=? AND seq>?
		AND json_extract(data, '$.type') IN ('user_message', 'assistant_text', 'turn_done', 'rewound') ORDER BY seq LIMIT ?`, taskID, 0, 0)
}

// AgentSpoke is whether the agent of a task ever did anything in it: said something, used a tool or finished a turn.
func (s *Store) AgentSpoke(ctx context.Context, taskID string) (bool, error) {
	var yes bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM events WHERE task_id=?
		AND (json_extract(data, '$.type') IN ('assistant_text', 'thinking', 'tool_call', 'tool_result', 'permission_request', 'task_started')
			OR json_extract(data, '$.type') = 'turn_done' AND NOT coalesce(json_extract(data, '$.is_error'), 0)))`, taskID).Scan(&yes)
	if err != nil {
		return false, fmt.Errorf("look for what the agent said: %w", err)
	}
	return yes, nil
}

// ReportTalk returns what a task's own agent said, the tools it called with what came of them, and rewinds, oldest first.
func (s *Store) ReportTalk(ctx context.Context, taskID string) ([]protocol.Event, error) {
	return s.events(ctx, `SELECT data FROM events WHERE task_id=? AND seq>?
		AND json_extract(data, '$.type') IN ('assistant_text', 'tool_call', 'tool_result', 'rewound')
		AND coalesce(json_extract(data, '$.parent_tool_use_id'), '') = '' ORDER BY seq LIMIT ?`, taskID, 0, 0)
}

// Renamed says whether the user ever named the task: only that writes a title event (decision 0193).
func (s *Store) Renamed(ctx context.Context, taskID string) (bool, error) {
	var yes bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM events WHERE task_id=? AND json_extract(data, '$.type') = 'title')`, taskID).Scan(&yes)
	if err != nil {
		return false, fmt.Errorf("look for a rename: %w", err)
	}
	return yes, nil
}

// ToolCalls are the calls of tools the agent of a task and its sub-agents made, in order, with what they were given.
func (s *Store) ToolCalls(ctx context.Context, taskID string) ([]protocol.Event, error) {
	var out []protocol.Event
	err := s.eachEvent(ctx, `SELECT data FROM events WHERE task_id=? AND seq>? AND json_extract(data, '$.type') = 'tool_call' ORDER BY seq LIMIT ?`, taskID, 0, -1, func(e protocol.Event) { out = append(out, e) })
	return out, err
}

// ToolsUsed names the tools a task's agent called, each once.
func (s *Store) ToolsUsed(ctx context.Context, taskID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT coalesce(json_extract(data, '$.tool'), '') FROM events WHERE task_id=? AND json_extract(data, '$.type') = 'tool_call'`, taskID)
	if err != nil {
		return nil, fmt.Errorf("list tools: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("list tools: %w", err)
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// ClientEvents is Events without what no client needs: raw agent output (decision 0093) and the pieces of a reply or
// thought whose whole text follows (decision 0135). limit counts what is left.
func (s *Store) ClientEvents(ctx context.Context, taskID string, since int64, limit int) ([]protocol.Event, error) {
	var h history
	err := s.eachEvent(ctx, `SELECT data FROM events WHERE task_id=? AND seq>? AND json_extract(data, '$.type') != 'raw' ORDER BY seq LIMIT ?`, taskID, since, -1, h.add)
	if err != nil {
		return nil, err
	}
	return h.events(limit), nil
}

// ClientEventsBefore returns the latest limit client-visible events before seq (no upper bound when before <= 0), oldest first;
// a run of deltas counts as one of them. With carry, what still holds from before them comes first. It filters the whole task first, because a reply's whole text after the page still replaces the deltas in it.
func (s *Store) ClientEventsBefore(ctx context.Context, taskID string, before int64, limit int, carry bool) ([]protocol.Event, error) {
	var h history
	err := s.eachEvent(ctx, `SELECT data FROM events WHERE task_id=? AND seq>=? AND json_extract(data, '$.type') != 'raw' ORDER BY seq LIMIT ?`, taskID, 0, -1, h.add)
	if err != nil {
		return nil, err
	}
	page := h.tailBefore(before, limit)
	if !carry || len(page) == 0 {
		return page, nil
	}
	return append(h.carried(page[0].Seq), page...), nil
}

func (s *Store) events(ctx context.Context, query, taskID string, since int64, limit int) ([]protocol.Event, error) {
	if limit <= 0 {
		limit = -1
	}
	out := []protocol.Event{}
	err := s.eachEvent(ctx, query, taskID, since, limit, func(ev protocol.Event) { out = append(out, ev) })
	return out, err
}

func (s *Store) eachEvent(ctx context.Context, query, taskID string, since int64, limit int, f func(protocol.Event), more ...any) error {
	rows, err := s.db.QueryContext(ctx, query, append([]any{taskID, since, limit}, more...)...)
	if err != nil {
		return fmt.Errorf("list events: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return fmt.Errorf("scan event: %w", err)
		}
		var ev protocol.Event
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return fmt.Errorf("decode event: %w", err)
		}
		f(ev)
	}
	return rows.Err()
}

// ClaimClientMsg records a client message id; false means it was already seen.
func (s *Store) ClaimClientMsg(ctx context.Context, taskID, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO client_msgs (task_id, client_msg_id) VALUES (?,?)`, taskID, id)
	if err != nil {
		return false, fmt.Errorf("record client message: %w", err)
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// SawClientMsg is whether a client message id is claimed.
func (s *Store) SawClientMsg(ctx context.Context, taskID, id string) (bool, error) {
	var saw bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM client_msgs WHERE task_id=? AND client_msg_id=?)`, taskID, id).Scan(&saw); err != nil {
		return false, fmt.Errorf("look for client message: %w", err)
	}
	return saw, nil
}

// ReleaseClientMsg forgets a client message id whose request did not go through, so it can be retried.
func (s *Store) ReleaseClientMsg(ctx context.Context, taskID, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM client_msgs WHERE task_id=? AND client_msg_id=?`, taskID, id); err != nil {
		return fmt.Errorf("release client message: %w", err)
	}
	return nil
}

// Enqueue appends a message to the end of the task's queue.
func (s *Store) Enqueue(ctx context.Context, taskID, id, text string, attachments ...protocol.AttachmentRef) (protocol.QueuedMessage, error) {
	return s.EnqueueFrom(ctx, taskID, id, text, nil, attachments...)
}

// EnqueueFrom is Enqueue for a message that comes from other tasks.
func (s *Store) EnqueueFrom(ctx context.Context, taskID, id, text string, from []protocol.MessageFrom, attachments ...protocol.AttachmentRef) (protocol.QueuedMessage, error) {
	q := protocol.QueuedMessage{ID: id, Text: text, CreatedAt: s.stamp(), Attachments: append([]protocol.AttachmentRef(nil), attachments...), From: from}
	return q, enqueue(ctx, s.db, taskID, q)
}

func enqueue(ctx context.Context, db execer, taskID string, q protocol.QueuedMessage) error {
	atts, err := jsonList(q.Attachments)
	if err != nil {
		return fmt.Errorf("marshal queue attachments: %w", err)
	}
	sender, err := jsonList(q.From)
	if err != nil {
		return fmt.Errorf("marshal queue sender: %w", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO queued_msgs (id, task_id, text, created_at, attachments, sender) VALUES (?,?,?,?,?,?)`,
		q.ID, taskID, q.Text, q.CreatedAt, atts, sender); err != nil {
		return fmt.Errorf("enqueue: %w", err)
	}
	return nil
}

// jsonList is how a list is kept in one column: empty when there is nothing in it.
func jsonList[T any](list []T) (string, error) {
	if len(list) == 0 {
		return "", nil
	}
	b, err := json.Marshal(list)
	return string(b), err
}

const queueCols = `id, text, created_at, attachments, sender`

func scanQueued(row interface{ Scan(...any) error }) (protocol.QueuedMessage, error) {
	var q protocol.QueuedMessage
	var atts, sender string
	if err := row.Scan(&q.ID, &q.Text, &q.CreatedAt, &atts, &sender); err != nil {
		return protocol.QueuedMessage{}, err
	}
	if atts != "" {
		if err := json.Unmarshal([]byte(atts), &q.Attachments); err != nil {
			return protocol.QueuedMessage{}, fmt.Errorf("decode queue attachments: %w", err)
		}
	}
	if sender != "" {
		if err := json.Unmarshal([]byte(sender), &q.From); err != nil {
			return protocol.QueuedMessage{}, fmt.Errorf("decode queue sender: %w", err)
		}
	}
	return q, nil
}

// Queue lists the task's queued messages, first to be sent first.
func (s *Store) Queue(ctx context.Context, taskID string) ([]protocol.QueuedMessage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+queueCols+` FROM queued_msgs WHERE task_id=? ORDER BY seq`, taskID)
	if err != nil {
		return nil, fmt.Errorf("list queue: %w", err)
	}
	defer rows.Close()
	out := []protocol.QueuedMessage{}
	for rows.Next() {
		q, err := scanQueued(rows)
		if err != nil {
			return nil, fmt.Errorf("scan queue: %w", err)
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// Queued returns one queued message by id; ErrNotFound means it is no longer queued.
func (s *Store) Queued(ctx context.Context, taskID, id string) (protocol.QueuedMessage, error) {
	q, err := scanQueued(s.db.QueryRowContext(ctx, `SELECT `+queueCols+` FROM queued_msgs WHERE task_id=? AND id=?`, taskID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.QueuedMessage{}, ErrNotFound
	}
	if err != nil {
		return protocol.QueuedMessage{}, fmt.Errorf("read queued: %w", err)
	}
	return q, nil
}

// ReplaceQueued puts q where the first of the queued messages ids is and drops them all, in one step; ErrNotFound means
// that one of them is no longer queued, and that nothing changed.
func (s *Store) ReplaceQueued(ctx context.Context, taskID string, ids []string, q protocol.QueuedMessage) error {
	atts, err := jsonList(q.Attachments)
	if err != nil {
		return fmt.Errorf("marshal queue attachments: %w", err)
	}
	sender, err := jsonList(q.From)
	if err != nil {
		return fmt.Errorf("marshal queue sender: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("replace queued: %w", err)
	}
	defer tx.Rollback()
	for i, id := range ids {
		var res sql.Result
		if i == 0 {
			res, err = tx.ExecContext(ctx, `UPDATE queued_msgs SET id=?, text=?, created_at=?, attachments=?, sender=? WHERE task_id=? AND id=?`,
				q.ID, q.Text, s.stamp(), atts, sender, taskID, id)
		} else {
			res, err = tx.ExecContext(ctx, `DELETE FROM queued_msgs WHERE task_id=? AND id=?`, taskID, id)
		}
		if err != nil {
			return fmt.Errorf("replace queued: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("replace queued: %w", err)
	}
	return nil
}

// EditQueued replaces a queued message's text and what is known of its sender in place; ErrNotFound means it is no longer
// queued.
func (s *Store) EditQueued(ctx context.Context, taskID, id, text string, from ...protocol.MessageFrom) error {
	sender, err := jsonList(from)
	if err != nil {
		return fmt.Errorf("marshal queue sender: %w", err)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE queued_msgs SET text=?, sender=? WHERE task_id=? AND id=?`, text, sender, taskID, id)
	if err != nil {
		return fmt.Errorf("edit queued: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Dequeue removes a queued message and returns it; ErrNotFound means it is no longer queued.
func (s *Store) Dequeue(ctx context.Context, taskID, id string) (protocol.QueuedMessage, error) {
	q, err := scanQueued(s.db.QueryRowContext(ctx, `DELETE FROM queued_msgs WHERE task_id=? AND id=? RETURNING `+queueCols, taskID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.QueuedMessage{}, ErrNotFound
	}
	if err != nil {
		return protocol.QueuedMessage{}, fmt.Errorf("dequeue: %w", err)
	}
	return q, nil
}

// AddSideQuestion stores a new pending side question of the task.
func (s *Store) AddSideQuestion(ctx context.Context, taskID, id, question string) (protocol.SideQuestion, error) {
	q := protocol.SideQuestion{ID: id, Question: question, Status: protocol.SideQuestionPending, CreatedAt: s.stamp()}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO side_questions (id, task_id, question, status, created_at) VALUES (?,?,?,?,?)`,
		q.ID, taskID, q.Question, q.Status, q.CreatedAt); err != nil {
		return protocol.SideQuestion{}, fmt.Errorf("add side question: %w", err)
	}
	return q, nil
}

// FinishSideQuestion settles a pending question with an answer, or as failed when errText is set; ErrNotFound if it is not pending.
func (s *Store) FinishSideQuestion(ctx context.Context, id, answer, errText string) error {
	status := protocol.SideQuestionAnswered
	if errText != "" {
		status = protocol.SideQuestionFailed
	}
	res, err := s.db.ExecContext(ctx, `UPDATE side_questions SET answer=?, error=?, status=?, answered_at=? WHERE id=? AND status=?`,
		answer, errText, status, s.stamp(), id, protocol.SideQuestionPending)
	if err != nil {
		return fmt.Errorf("finish side question: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// FailPendingSideQuestions marks every pending question failed; nobody is waiting for them after a restart.
func (s *Store) FailPendingSideQuestions(ctx context.Context, errText string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE side_questions SET error=?, status=?, answered_at=? WHERE status=?`,
		errText, protocol.SideQuestionFailed, s.stamp(), protocol.SideQuestionPending)
	if err != nil {
		return 0, fmt.Errorf("fail side questions: %w", err)
	}
	return res.RowsAffected()
}

// SideQuestions lists the task's side questions, oldest first.
func (s *Store) SideQuestions(ctx context.Context, taskID string) ([]protocol.SideQuestion, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, question, answer, status, error, created_at, answered_at FROM side_questions
		WHERE task_id=? ORDER BY seq`, taskID)
	if err != nil {
		return nil, fmt.Errorf("list side questions: %w", err)
	}
	defer rows.Close()
	out := []protocol.SideQuestion{}
	for rows.Next() {
		var q protocol.SideQuestion
		if err := rows.Scan(&q.ID, &q.Question, &q.Answer, &q.Status, &q.Error, &q.CreatedAt, &q.AnsweredAt); err != nil {
			return nil, fmt.Errorf("scan side question: %w", err)
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// AttachmentRecord is one uploaded file stored on disk and tracked in SQLite.
type AttachmentRecord struct {
	protocol.AttachmentRef
	TaskID    string
	OwnerKey  string
	DiskName  string
	CreatedAt string
}

// CreateAttachment records an uploaded attachment in staging (TaskID == "") or in a task; ErrNotFound means the task was
// deleted while the file was on its way.
func (s *Store) CreateAttachment(ctx context.Context, r AttachmentRecord) (AttachmentRecord, error) {
	if r.CreatedAt == "" {
		r.CreatedAt = s.stamp()
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO attachments (id, task_id, owner_key, name, mime, size, kind, disk_name, created_at)
		SELECT ?1,?2,?3,?4,?5,?6,?7,?8,?9 WHERE ?2='' OR EXISTS (SELECT 1 FROM tasks WHERE id=?2)`,
		r.ID, r.TaskID, r.OwnerKey, r.Name, r.MIME, r.Size, r.Kind, r.DiskName, r.CreatedAt)
	if err != nil {
		return AttachmentRecord{}, fmt.Errorf("insert attachment: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return AttachmentRecord{}, ErrNotFound
	}
	return r, nil
}

// Attachment loads one attachment record by id.
func (s *Store) Attachment(ctx context.Context, id string) (AttachmentRecord, error) {
	var r AttachmentRecord
	err := s.db.QueryRowContext(ctx, `SELECT id, task_id, owner_key, name, mime, size, kind, disk_name, created_at FROM attachments WHERE id=?`, id).
		Scan(&r.ID, &r.TaskID, &r.OwnerKey, &r.Name, &r.MIME, &r.Size, &r.Kind, &r.DiskName, &r.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AttachmentRecord{}, ErrNotFound
	}
	if err != nil {
		return AttachmentRecord{}, fmt.Errorf("read attachment: %w", err)
	}
	return r, nil
}

// AssignAttachments moves staged attachment records into taskID in one transaction.
func (s *Store) AssignAttachments(ctx context.Context, ids []string, taskID string) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin assign attachments: %w", err)
	}
	defer tx.Rollback()
	for _, id := range ids {
		res, err := tx.ExecContext(ctx, `UPDATE attachments SET task_id=? WHERE id=? AND task_id=''`, taskID, id)
		if err != nil {
			return fmt.Errorf("assign attachment %s: %w", id, err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
	}
	return tx.Commit()
}

// DeleteAttachment removes one attachment record; deleting an absent id is a no-op.
func (s *Store) DeleteAttachment(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM attachments WHERE id=?`, id); err != nil {
		return fmt.Errorf("delete attachment %s: %w", id, err)
	}
	return nil
}

// ExpiredStagingAttachments lists staging attachments created before cutoff.
func (s *Store) ExpiredStagingAttachments(ctx context.Context, before time.Time) ([]AttachmentRecord, error) {
	cutoff := before.UTC().Format(time.RFC3339Nano)
	rows, err := s.db.QueryContext(ctx, `SELECT id, task_id, owner_key, name, mime, size, kind, disk_name, created_at
		FROM attachments WHERE task_id='' AND created_at < ?`, cutoff)
	if err != nil {
		return nil, fmt.Errorf("list expired staging attachments: %w", err)
	}
	defer rows.Close()
	out := []AttachmentRecord{}
	for rows.Next() {
		var r AttachmentRecord
		if err := rows.Scan(&r.ID, &r.TaskID, &r.OwnerKey, &r.Name, &r.MIME, &r.Size, &r.Kind, &r.DiskName, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan expired attachment: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AttachmentReferenced reports whether attID appears in any stored event or remaining queued message of taskID.
func (s *Store) AttachmentReferenced(ctx context.Context, taskID, attID string) (bool, error) {
	evs, err := s.Events(ctx, taskID, 0, 0)
	if err != nil {
		return false, err
	}
	for _, ev := range evs {
		for _, a := range ev.Attachments {
			if a.ID == attID {
				return true, nil
			}
		}
	}
	q, err := s.Queue(ctx, taskID)
	if err != nil {
		return false, err
	}
	for _, m := range q {
		for _, a := range m.Attachments {
			if a.ID == attID {
				return true, nil
			}
		}
	}
	return false, nil
}
