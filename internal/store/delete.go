package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"

	"rift/internal/protocol"
)

// KeptDir is a folder a deleted task left behind: shared users still must not reach it, and Maker is the chat riftd made
// a chat folder for, so the last chat to use it can delete it (decision 0129).
type KeptDir struct {
	Path  string
	Maker string
}

// DeleteTask removes a task and everything stored about it. It writes keep down in the same step; the caller drops it
// again once the folder is really gone.
func (s *Store) DeleteTask(ctx context.Context, id string, keep KeptDir) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("delete task: %w", err)
	}
	defer tx.Rollback()
	for _, q := range []string{
		`DELETE FROM events WHERE task_id=?`,
		`DELETE FROM event_text WHERE task_id=?`,
		`DELETE FROM client_msgs WHERE task_id=?`,
		`DELETE FROM queued_msgs WHERE task_id=?`,
		`DELETE FROM side_questions WHERE task_id=?`,
		`DELETE FROM attachments WHERE task_id=?`,
		`DELETE FROM boss_asks WHERE task_id=?`,
	} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return fmt.Errorf("delete task: %w", err)
		}
	}
	if err := freeTodos(ctx, tx, id); err != nil {
		return err
	}
	var workdir string
	err = tx.QueryRowContext(ctx, `DELETE FROM tasks WHERE id=? RETURNING workdir`, id).Scan(&workdir)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("delete task: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tasks SET fork_init=1 WHERE forked_from_task_id=? AND worktree_of<>'' AND workdir<>?`, id, workdir); err != nil {
		return fmt.Errorf("delete task: mark its forks: %w", err)
	}
	if keep.Path != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO kept_dirs (path, maker) VALUES (?,?)
			ON CONFLICT (path) DO UPDATE SET maker=excluded.maker WHERE excluded.maker<>''`, keep.Path, keep.Maker); err != nil {
			return fmt.Errorf("delete task: keep its folder in mind: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("delete task: %w", err)
	}
	s.wipeWAL(ctx)
	return nil
}

// wipeWAL makes a deletion reach the files: until a checkpoint the database file still holds the deleted rows, and the
// WAL older copies of them. They are deleted either way, so this cannot fail the request.
func (s *Store) wipeWAL(ctx context.Context) {
	if _, err := s.db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		log.Printf("store: deleted, but the WAL could not be truncated: %v", err)
	}
}

// KeptDirs lists the folders deleted tasks left behind.
func (s *Store) KeptDirs(ctx context.Context) ([]KeptDir, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path, maker FROM kept_dirs ORDER BY path`)
	if err != nil {
		return nil, fmt.Errorf("list kept folders: %w", err)
	}
	defer rows.Close()
	var out []KeptDir
	for rows.Next() {
		var d KeptDir
		if err := rows.Scan(&d.Path, &d.Maker); err != nil {
			return nil, fmt.Errorf("scan kept folder: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DropKeptDir forgets a folder that is gone.
func (s *Store) DropKeptDir(ctx context.Context, path string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM kept_dirs WHERE path=?`, path); err != nil {
		return fmt.Errorf("forget kept folder: %w", err)
	}
	s.wipeWAL(ctx)
	return nil
}

// ForkInit reports whether a fork whose source was deleted got a worktree of its own, where the project's init script
// has to run before its first message.
func (s *Store) ForkInit(ctx context.Context, id string) (bool, error) {
	var own bool
	err := s.db.QueryRowContext(ctx, `SELECT fork_init FROM tasks WHERE id=?`, id).Scan(&own)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("read fork init: %w", err)
	}
	return own, nil
}

// SetPinned pins the task now or unpins it, leaving updated_at alone so it keeps its place in every other list.
func (s *Store) SetPinned(ctx context.Context, id string, pinned bool) (protocol.Task, error) {
	at := ""
	if pinned {
		at = s.stamp()
	}
	res, err := s.db.ExecContext(ctx, `UPDATE tasks SET pinned_at=? WHERE id=?`, at, id)
	if err != nil {
		return protocol.Task{}, fmt.Errorf("pin task: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return protocol.Task{}, ErrNotFound
	}
	return s.Task(ctx, id)
}

// SetSeen records what the task's creator has looked at, leaving updated_at alone so the task keeps its place.
func (s *Store) SetSeen(ctx context.Context, id, seenAt, openedAt string) (protocol.Task, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE tasks SET seen_at=?, opened_at=? WHERE id=?`, seenAt, openedAt, id)
	if err != nil {
		return protocol.Task{}, fmt.Errorf("mark task seen: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return protocol.Task{}, ErrNotFound
	}
	return s.Task(ctx, id)
}
