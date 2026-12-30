package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"rift/internal/protocol"
)

// ErrTodoMoving keeps everybody from what is on its way to another device.
var ErrTodoMoving = errors.New("这件事正在交给另一台设备，还没核对清它接到没有。先等一下，不要改，也不要另外开始")

// ChangeMoving is ChangeTodo for what is on its way to another device; ErrNoTodo when it is not.
func (s *Store) ChangeMoving(ctx context.Context, id string, version int64, change func(*protocol.Todo) error) (protocol.Todo, error) {
	return s.changeTodo(ctx, id, version, func(t *protocol.Todo) error {
		if t.Moving == nil {
			return ErrNoTodo
		}
		return change(t)
	})
}

// DropMoving forgets what has arrived on another device.
func (s *Store) DropMoving(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM todos WHERE id=? AND json_extract(data, '$.moving') IS NOT NULL`, id); err != nil {
		return fmt.Errorf("drop todo: %w", err)
	}
	return nil
}

// TakeTodo keeps a thing from another device with the talk about it, both at once. What is on its way there under the
// same id has come back with it.
func (s *Store) TakeTodo(ctx context.Context, t protocol.Todo, talk []protocol.TodoTalk) (protocol.Todo, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return t, fmt.Errorf("take todo: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM todos WHERE id=? AND json_extract(data, '$.moving') IS NOT NULL`, t.ID); err != nil {
		return t, fmt.Errorf("take todo: %w", err)
	}
	t.UpdatedAt = s.stamp()
	data, err := json.Marshal(t)
	if err != nil {
		return t, fmt.Errorf("encode todo: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO todos (id, state, task_id, data, done_at, version) VALUES (?,?,?,?,?,?)`,
		t.ID, string(t.State), t.TaskID, string(data), t.DoneAt, t.Version); err != nil {
		return t, fmt.Errorf("take todo: %w", err)
	}
	for _, x := range talk {
		data, err := json.Marshal(x)
		if err != nil {
			return t, fmt.Errorf("encode talk: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO todo_talk (todo_id, data) VALUES (?,?)`, t.ID, string(data)); err != nil {
			return t, fmt.Errorf("take talk: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return t, fmt.Errorf("take todo: %w", err)
	}
	return t, nil
}

// UntakeTodo undoes TakeTodo when no task came of it; false when somebody has changed it since.
func (s *Store) UntakeTodo(ctx context.Context, t protocol.Todo) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM todos WHERE id=? AND version=?`, t.ID, t.Version)
	if err != nil {
		return false, fmt.Errorf("untake todo: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// notMoving tells what is not there from what may not be touched now.
func (s *Store) notMoving(ctx context.Context, id string) error {
	t, err := scanTodo(s.db.QueryRowContext(ctx, `SELECT data, version FROM todos WHERE id=?`, id))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrNoTodo
	case err != nil:
		return fmt.Errorf("read todo: %w", err)
	case t.Moving != nil:
		return ErrTodoMoving
	}
	return ErrNoTodo
}
