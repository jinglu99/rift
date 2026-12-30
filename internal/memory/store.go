// Package memory keeps what agents remember, on this device and on the devices the user shares it with.
package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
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

var ErrNotFound = errors.New("这台设备上没有这条记忆：可能记在没和它共用记忆的别的设备上，也可能已经删除")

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
	CREATE TABLE shares (scope TEXT PRIMARY KEY, group_id TEXT NOT NULL);
	CREATE TABLE share_members (
		scope TEXT NOT NULL REFERENCES shares (scope) ON DELETE CASCADE, device_id TEXT NOT NULL, key_hash TEXT NOT NULL,
		is_in INTEGER NOT NULL, n INTEGER NOT NULL, gone INTEGER NOT NULL, agreed TEXT NOT NULL,
		PRIMARY KEY (scope, device_id));
	CREATE TABLE legacy_done (dir TEXT NOT NULL, project TEXT NOT NULL, PRIMARY KEY (dir, project));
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
	s := &Store{db: db, now: time.Now}
	if err := s.clean(ctx, db, ""); err != nil {
		db.Close()
		return nil, err
	}
	s.wipeWAL(ctx)
	return s, nil
}

// clean drops the old versions that are past their time, and beyond their number those of memory id.
func (s *Store) clean(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, id string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM memory_versions WHERE conflict = 0 AND (saved_at < ? OR
		(memory_id = ? AND (n, by_device) NOT IN (SELECT n, by_device FROM memory_versions
			WHERE memory_id = ? AND conflict = 0 ORDER BY saved_at DESC, n DESC LIMIT ?)))`,
		s.now().UTC().Add(-keepFor).Format(timeFormat), id, id, maxVersions); err != nil {
		return fmt.Errorf("clean old versions: %w", err)
	}
	return nil
}

// wipeWAL takes what was deleted out of SQLite's log too (decision 0129). What it cannot do now is done by a later one.
func (s *Store) wipeWAL(ctx context.Context) {
	if _, err := s.db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		log.Printf("memory: deleted text stays in the log for now: %v", err)
	}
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
	if err := s.clean(ctx, tx, m.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("save memory: %w", err)
	}
	s.wipeWAL(ctx)
	return nil
}

// Settle has nothing about a memory wait for the user any more.
func (s *Store) Settle(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, "UPDATE memory_versions SET conflict = 0 WHERE memory_id = ?", id); err != nil {
		return fmt.Errorf("settle a conflict: %w", err)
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

// Wipe removes a scope from this device, markers, old versions and who shares it included, as if it had never been here.
func (s *Store) Wipe(ctx context.Context, scope string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("wipe memories: %w", err)
	}
	defer tx.Rollback()
	for _, q := range []string{"DELETE FROM memories WHERE scope = ?", "DELETE FROM shares WHERE scope = ?"} {
		if _, err := tx.ExecContext(ctx, q, scope); err != nil {
			return fmt.Errorf("wipe memories: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("wipe memories: %w", err)
	}
	s.wipeWAL(ctx)
	return nil
}

// Untouched is whether scope never held a memory and never was shared on this device.
func (s *Store) Untouched(ctx context.Context, scope string) (bool, error) {
	var none bool
	if err := s.db.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT 1 FROM memories WHERE scope = ?)
		AND NOT EXISTS (SELECT 1 FROM shares WHERE scope = ?)`, scope, scope).Scan(&none); err != nil {
		return false, fmt.Errorf("look for memories: %w", err)
	}
	return none, nil
}

// Scopes are those with a memory, or that are shared.
func (s *Store) Scopes(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT scope FROM memories WHERE deleted = 0 UNION
		SELECT scope FROM shares WHERE EXISTS (SELECT 1 FROM share_members m WHERE m.scope = shares.scope AND m.is_in = 1) ORDER BY 1`)
	if err != nil {
		return nil, fmt.Errorf("list scopes: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var scope string
		if err := rows.Scan(&scope); err != nil {
			return nil, fmt.Errorf("list scopes: %w", err)
		}
		out = append(out, scope)
	}
	return out, rows.Err()
}

// Rescope moves what a folder remembered to the repository it has become part of.
func (s *Store) Rescope(ctx context.Context, from, to string) (moved bool, err error) {
	res, err := s.db.ExecContext(ctx, "UPDATE memories SET scope = ? WHERE scope = ?", to, from)
	if err != nil {
		return false, fmt.Errorf("move memories: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// member is one device of a share as kept here. agreed is only this device's: the devices, separated by spaces, that its
// user knew of when agreeing to mix what the two have; empty when that never came up.
type member struct {
	protocol.MemoryMember
	agreed string
}

// share is who has a scope; one without members is only here.
type share struct {
	group   string
	members map[string]member
}

func (sh share) shared() bool { return len(sh.members) > 0 }

// Shares are the scopes that are not only here.
func (s *Store) Shares(ctx context.Context) (map[string]share, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.scope, s.group_id, m.device_id, m.key_hash, m.is_in, m.n, m.gone, m.agreed
		FROM shares s JOIN share_members m ON m.scope = s.scope`)
	if err != nil {
		return nil, fmt.Errorf("list shares: %w", err)
	}
	defer rows.Close()
	out := map[string]share{}
	for rows.Next() {
		var scope, group string
		var m member
		if err := rows.Scan(&scope, &group, &m.DeviceID, &m.KeyHash, &m.In, &m.N, &m.Gone, &m.agreed); err != nil {
			return nil, fmt.Errorf("list shares: %w", err)
		}
		if out[scope].members == nil {
			out[scope] = share{group, map[string]member{}}
		}
		out[scope].members[m.DeviceID] = m
	}
	return out, rows.Err()
}

func (s *Store) Share(ctx context.Context, scope string) (share, error) {
	all, err := s.Shares(ctx)
	return all[scope], err
}

func (s *Store) PutShare(ctx context.Context, scope string, sh share) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("save share: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM shares WHERE scope = ?", scope); err != nil {
		return fmt.Errorf("save share: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO shares (scope, group_id) VALUES (?, ?)", scope, sh.group); err != nil {
		return fmt.Errorf("save share: %w", err)
	}
	for _, m := range sh.members {
		if _, err := tx.ExecContext(ctx, `INSERT INTO share_members (scope, device_id, key_hash, is_in, n, gone, agreed) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			scope, m.DeviceID, m.KeyHash, m.In, m.N, m.Gone, m.agreed); err != nil {
			return fmt.Errorf("save share: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("save share: %w", err)
	}
	return nil
}

// Everything is a scope's memories and the markers of its deleted ones, by id.
func (s *Store) Everything(ctx context.Context, scope string) (map[string]protocol.Memory, error) {
	out := map[string]protocol.Memory{}
	for _, deleted := range []bool{false, true} {
		ms, err := s.List(ctx, scope, deleted)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			m.Conflict = false
			out[m.ID] = m
		}
	}
	return out, nil
}

// LegacyDone is whether the user has decided, for the project at a path, about what Claude Code keeps in dir: all projects
// of a repository may find the same there.
func (s *Store) LegacyDone(ctx context.Context, dir, project string) (bool, error) {
	var done bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM legacy_done WHERE dir = ? AND project = ?)", dir, project).Scan(&done); err != nil {
		return false, fmt.Errorf("read imported memories: %w", err)
	}
	return done, nil
}

func (s *Store) SettleLegacy(ctx context.Context, dir, project string) error {
	if _, err := s.db.ExecContext(ctx, "INSERT OR IGNORE INTO legacy_done (dir, project) VALUES (?, ?)", dir, project); err != nil {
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
	if _, err := s.db.ExecContext(ctx, "DELETE FROM memories; DELETE FROM shares; DELETE FROM legacy_done"); err != nil {
		return fmt.Errorf("delete memories: %w", err)
	}
	s.wipeWAL(ctx)
	return nil
}
