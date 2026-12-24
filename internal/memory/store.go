// Package memory keeps what agents remember, on this device and on the devices the user shares it with.
package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"rift/internal/protocol"
	"rift/internal/store"
)

const (
	maxTitle    = 60
	maxSummary  = 150
	maxBody     = 8000
	maxVersions = 10
	keepFor     = 30 * 24 * time.Hour

	// Every digit is written, so times sort as text.
	timeFormat = "2006-01-02T15:04:05.000Z"
)

var ErrNotFound = errors.New("没有这条记忆，可能已经删除")

// migrations are append-only: entry i moves the schema from user_version i to i+1.
var migrations = []string{
	`CREATE TABLE memories (
		id TEXT PRIMARY KEY, scope TEXT NOT NULL, title TEXT NOT NULL, summary TEXT NOT NULL, body TEXT NOT NULL,
		deleted INTEGER NOT NULL, clock TEXT NOT NULL, n INTEGER NOT NULL, by_device TEXT NOT NULL,
		updated_at TEXT NOT NULL, task_id TEXT NOT NULL, task_title TEXT NOT NULL);
	CREATE INDEX memories_scope ON memories (scope, deleted, updated_at);
	CREATE TABLE memory_versions (
		memory_id TEXT NOT NULL REFERENCES memories (id) ON DELETE CASCADE,
		n INTEGER NOT NULL, by_device TEXT NOT NULL, data TEXT NOT NULL, conflict INTEGER NOT NULL, saved_at TEXT NOT NULL,
		PRIMARY KEY (memory_id, n, by_device));
	CREATE TABLE legacy_done (dir TEXT PRIMARY KEY);
	CREATE TABLE local (id TEXT NOT NULL);
	INSERT INTO local (id) VALUES ('local_' || lower(hex(randomblob(9))));`,
}

type Store struct {
	db  *sql.DB
	now func() time.Time
}

func Open(ctx context.Context, path string) (*Store, error) {
	// SQLite gives its side files the mode of the database, so that has to be right before it opens.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open memory: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("open memory: %w", err)
	}
	db, err := store.OpenSQLite(ctx, path, migrations, "riftd", "secure_delete(1)")
	if err != nil {
		return nil, err
	}
	return &Store{db: db, now: time.Now}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Validate checks the lengths the user was promised; the texts themselves are checked by Secret.
func Validate(m protocol.Memory) error {
	if strings.TrimSpace(m.Title) == "" {
		return errors.New("记忆要有标题")
	}
	for _, f := range []struct {
		name, text string
		max        int
	}{{"标题", m.Title, maxTitle}, {"摘要", m.Summary, maxSummary}, {"正文", m.Body, maxBody}} {
		if n := utf8.RuneCountInString(f.text); n > f.max {
			return fmt.Errorf("%s有 %d 字，最长 %d 字，请精简或拆成几条", f.name, n, f.max)
		}
	}
	return nil
}

const selectMemory = `SELECT id, scope, title, summary, body, deleted, clock, n, by_device, updated_at, task_id, task_title,
	EXISTS (SELECT 1 FROM memory_versions v WHERE v.memory_id = memories.id AND v.conflict = 1) FROM memories `

func scanMemory(row interface{ Scan(...any) error }) (protocol.Memory, error) {
	var m protocol.Memory
	var clock string
	if err := row.Scan(&m.ID, &m.Scope, &m.Title, &m.Summary, &m.Body, &m.Deleted, &clock, &m.N, &m.By, &m.UpdatedAt,
		&m.TaskID, &m.TaskTitle, &m.Conflict); err != nil {
		return m, err
	}
	if err := json.Unmarshal([]byte(clock), &m.Clock); err != nil {
		return m, fmt.Errorf("decode clock of memory %s: %w", m.ID, err)
	}
	return m, nil
}

// Get returns a deleted memory too: its marker.
func (s *Store) Get(ctx context.Context, id string) (protocol.Memory, error) {
	m, err := scanMemory(s.db.QueryRowContext(ctx, selectMemory+"WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	if err != nil {
		return m, fmt.Errorf("read memory: %w", err)
	}
	return m, nil
}

// List returns the memories of a scope, or with deleted the markers of those that are gone, newest change first.
func (s *Store) List(ctx context.Context, scope string, deleted bool) ([]protocol.Memory, error) {
	rows, err := s.db.QueryContext(ctx, selectMemory+"WHERE scope = ? AND deleted = ? ORDER BY updated_at DESC, id", scope, deleted)
	if err != nil {
		return nil, fmt.Errorf("list memories: %w", err)
	}
	defer rows.Close()
	out := []protocol.Memory{}
	for rows.Next() {
		m, err := scanMemory(rows)
		if err != nil {
			return nil, fmt.Errorf("list memories: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Put makes m the current version and keeps prev, when it has any text, among the old ones. A conflict stays there
// until the user has looked at it.
func (s *Store) Put(ctx context.Context, m protocol.Memory, prev *protocol.Memory, conflict bool) error {
	clock, err := json.Marshal(m.Clock)
	if err != nil {
		return fmt.Errorf("encode clock: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("save memory: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO memories
		(id, scope, title, summary, body, deleted, clock, n, by_device, updated_at, task_id, task_title)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET scope = excluded.scope, title = excluded.title, summary = excluded.summary,
			body = excluded.body, deleted = excluded.deleted, clock = excluded.clock, n = excluded.n,
			by_device = excluded.by_device, updated_at = excluded.updated_at, task_id = excluded.task_id,
			task_title = excluded.task_title`,
		m.ID, m.Scope, m.Title, m.Summary, m.Body, m.Deleted, string(clock), m.N, m.By, m.UpdatedAt, m.TaskID, m.TaskTitle); err != nil {
		return fmt.Errorf("save memory: %w", err)
	}
	now := s.now().UTC()
	if prev != nil && !prev.Deleted {
		old := *prev
		old.Conflict = false
		data, err := json.Marshal(old)
		if err != nil {
			return fmt.Errorf("encode old version: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO memory_versions (memory_id, n, by_device, data, conflict, saved_at)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT DO UPDATE SET conflict = max(conflict, excluded.conflict), saved_at = excluded.saved_at`,
			m.ID, old.N, old.By, string(data), conflict, now.Format(timeFormat)); err != nil {
			return fmt.Errorf("save old version: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM memory_versions WHERE conflict = 0 AND (saved_at < ? OR
		(memory_id = ? AND (n, by_device) NOT IN (SELECT n, by_device FROM memory_versions
			WHERE memory_id = ? AND conflict = 0 ORDER BY saved_at DESC, n DESC LIMIT ?)))`,
		now.Add(-keepFor).Format(timeFormat), m.ID, m.ID, maxVersions); err != nil {
		return fmt.Errorf("clean old versions: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("save memory: %w", err)
	}
	return nil
}

// Versions returns what a memory said before, newest first.
func (s *Store) Versions(ctx context.Context, id string) ([]protocol.MemoryVersion, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT data, conflict, saved_at FROM memory_versions
		WHERE memory_id = ? ORDER BY saved_at DESC, n DESC`, id)
	if err != nil {
		return nil, fmt.Errorf("list old versions: %w", err)
	}
	defer rows.Close()
	out := []protocol.MemoryVersion{}
	for rows.Next() {
		var v protocol.MemoryVersion
		var data string
		if err := rows.Scan(&data, &v.Conflict, &v.SavedAt); err != nil {
			return nil, fmt.Errorf("list old versions: %w", err)
		}
		if err := json.Unmarshal([]byte(data), &v.Memory); err != nil {
			return nil, fmt.Errorf("decode old version of %s: %w", id, err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Wipe removes a scope from this device, markers and old versions included, as if it had never been here.
func (s *Store) Wipe(ctx context.Context, scope string) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM memories WHERE scope = ?", scope); err != nil {
		return fmt.Errorf("wipe memories: %w", err)
	}
	return nil
}

// Rescope moves what a folder remembered to the repository it has become part of.
func (s *Store) Rescope(ctx context.Context, from, to string) error {
	if _, err := s.db.ExecContext(ctx, "UPDATE memories SET scope = ? WHERE scope = ?", to, from); err != nil {
		return fmt.Errorf("move memories: %w", err)
	}
	return nil
}

// LegacyDone is whether the user has decided about what Claude Code keeps in dir.
func (s *Store) LegacyDone(ctx context.Context, dir string) (bool, error) {
	var done bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM legacy_done WHERE dir = ?)", dir).Scan(&done); err != nil {
		return false, fmt.Errorf("read imported memories: %w", err)
	}
	return done, nil
}

func (s *Store) SettleLegacy(ctx context.Context, dir string) error {
	if _, err := s.db.ExecContext(ctx, "INSERT OR IGNORE INTO legacy_done (dir) VALUES (?)", dir); err != nil {
		return fmt.Errorf("note imported memories: %w", err)
	}
	return nil
}

// LocalID stands for this device where it has no account to name it. It is random, so no two devices share one.
func (s *Store) LocalID(ctx context.Context) (string, error) {
	var id string
	if err := s.db.QueryRowContext(ctx, "SELECT id FROM local").Scan(&id); err != nil {
		return "", fmt.Errorf("read local id: %w", err)
	}
	return id, nil
}

func (s *Store) DeleteAll(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM memories; DELETE FROM legacy_done"); err != nil {
		return fmt.Errorf("delete memories: %w", err)
	}
	return nil
}
