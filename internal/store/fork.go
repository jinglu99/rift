package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"rift/internal/protocol"
)

// Fork describes the history a forked task copies and the conversation its agent resumes.
type Fork struct {
	SourceID string
	// UpTo is the last source event copied: the turn_done the fork starts after.
	UpTo int64
	// SessionID and At are the source agent session and its message the first start resumes at.
	SessionID string
	At        string
	// Attachments maps every attachment the copied events use to the id of its copy.
	Attachments map[string]string
	// Note is the text of the forked event that closes the copied history.
	Note string
	// Turns is the number of source turns before the fork, recorded on the forked event.
	Turns int
}

// CreateFork inserts t with a copy of the source's events up to f.UpTo, its attachment records under
// new ids, and a forked event, all or nothing. Attachment files are the caller's to copy.
func (s *Store) CreateFork(ctx context.Context, t protocol.Task, f Fork) (protocol.Task, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return protocol.Task{}, fmt.Errorf("begin fork: %w", err)
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM events WHERE task_id=? AND seq=?`, f.SourceID, f.UpTo).Scan(&n); err != nil {
		return protocol.Task{}, fmt.Errorf("find fork point: %w", err)
	}
	if n == 0 {
		return protocol.Task{}, ErrNotFound
	}
	t.CreatedAt, t.UpdatedAt, t.LastSeq = s.stamp(), s.stamp(), 0
	t.ActiveAt = t.CreatedAt
	if err := insertTask(ctx, tx, t); err != nil {
		return protocol.Task{}, err
	}
	events, err := sourceEvents(ctx, tx, f.SourceID, f.UpTo)
	if err != nil {
		return protocol.Task{}, err
	}
	for _, ev := range events {
		ev.TaskID = t.ID
		for i, a := range ev.Attachments {
			id, ok := f.Attachments[a.ID]
			if !ok {
				return protocol.Task{}, fmt.Errorf("fork: attachment %s has no copy", a.ID)
			}
			ev.Attachments[i].ID = id
		}
		for old, id := range f.Attachments {
			ev.Text = strings.ReplaceAll(ev.Text, protocol.AttachmentURLPrefix+old, protocol.AttachmentURLPrefix+id)
		}
		if err := insertEvent(ctx, tx, ev); err != nil {
			return protocol.Task{}, err
		}
	}
	for old, id := range f.Attachments {
		res, err := tx.ExecContext(ctx, `INSERT INTO attachments (id, task_id, owner_key, name, mime, size, kind, disk_name, created_at)
			SELECT ?, ?, owner_key, name, mime, size, kind, disk_name, created_at FROM attachments WHERE id=? AND task_id=?`,
			id, t.ID, old, f.SourceID)
		if err != nil {
			return protocol.Task{}, fmt.Errorf("copy attachment %s: %w", old, err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return protocol.Task{}, fmt.Errorf("copy attachment %s: %w", old, ErrNotFound)
		}
	}
	mark := protocol.Event{TaskID: t.ID, Seq: f.UpTo + 1, TS: s.stamp(), Type: protocol.EventForked, Text: f.Note, ForkedTurns: f.Turns}
	if err := insertEvent(ctx, tx, mark); err != nil {
		return protocol.Task{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tasks SET last_seq=?, fork_session_id=?, fork_at=? WHERE id=?`,
		mark.Seq, f.SessionID, f.At, t.ID); err != nil {
		return protocol.Task{}, fmt.Errorf("finish fork: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return protocol.Task{}, fmt.Errorf("commit fork: %w", err)
	}
	return s.Task(ctx, t.ID)
}

func sourceEvents(ctx context.Context, tx *sql.Tx, taskID string, upTo int64) ([]protocol.Event, error) {
	rows, err := tx.QueryContext(ctx, `SELECT data FROM events WHERE task_id=? AND seq<=? ORDER BY seq`, taskID, upTo)
	if err != nil {
		return nil, fmt.Errorf("read source events: %w", err)
	}
	defer rows.Close()
	var out []protocol.Event
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, fmt.Errorf("scan source event: %w", err)
		}
		var ev protocol.Event
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return nil, fmt.Errorf("decode source event: %w", err)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func insertEvent(ctx context.Context, tx *sql.Tx, ev protocol.Event) error {
	data, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("marshal event: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO events (task_id, seq, data) VALUES (?,?,?)`, ev.TaskID, ev.Seq, string(data)); err != nil {
		return fmt.Errorf("insert event: %w", err)
	}
	if searchable(ev) {
		if _, err := tx.ExecContext(ctx, `INSERT INTO event_text (text, task_id, seq) VALUES (?,?,?)`, ev.Text, ev.TaskID, ev.Seq); err != nil {
			return fmt.Errorf("index event: %w", err)
		}
	}
	return nil
}

// PendingFork returns the session and message a forked task's first start resumes at; empty once started.
func (s *Store) PendingFork(ctx context.Context, id string) (sessionID, at string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT fork_session_id, fork_at FROM tasks WHERE id=?`, id).Scan(&sessionID, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNotFound
	}
	if err != nil {
		return "", "", fmt.Errorf("read pending fork: %w", err)
	}
	return sessionID, at, nil
}

// SetPendingFork makes the task's next start continue sessionID after its message at, or start afresh when at is empty.
func (s *Store) SetPendingFork(ctx context.Context, id, sessionID, at string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE tasks SET fork_session_id=?, fork_at=? WHERE id=?`, sessionID, at, id)
	if err != nil {
		return fmt.Errorf("set pending fork: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ClearPendingFork marks a forked task's agent as started on its own session.
func (s *Store) ClearPendingFork(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE tasks SET fork_session_id='', fork_at='' WHERE id=?`, id); err != nil {
		return fmt.Errorf("clear pending fork: %w", err)
	}
	return nil
}
