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

var (
	ErrNoTodo = errors.New("这件事不在了")
	// ErrTodoMoved means it was changed since it was read.
	ErrTodoMoved = errors.New("它刚被改过，看一下最新的再改")
)

type scanner interface{ Scan(dest ...any) error }

func scanTodo(r scanner) (protocol.Todo, error) {
	var t protocol.Todo
	var data string
	var version int64
	if err := r.Scan(&data, &version); err != nil {
		return t, err
	}
	if err := json.Unmarshal([]byte(data), &t); err != nil {
		return t, fmt.Errorf("decode todo: %w", err)
	}
	t.Version = version
	return t, nil
}

func (s *Store) todos(ctx context.Context, query string, args ...any) ([]protocol.Todo, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT data, version FROM todos `+query, args...)
	if err != nil {
		return nil, fmt.Errorf("list todos: %w", err)
	}
	defer rows.Close()
	out := []protocol.Todo{}
	for rows.Next() {
		t, err := scanTodo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// OpenTodos lists what is neither done nor dropped.
func (s *Store) OpenTodos(ctx context.Context) ([]protocol.Todo, error) {
	return s.todos(ctx, `WHERE state NOT IN ('done','dropped') ORDER BY rowid`)
}

// OverTodos lists what is done, or dropped, the latest first; words has to be in it.
func (s *Store) OverTodos(ctx context.Context, state protocol.TodoState, words string, limit int) ([]protocol.Todo, error) {
	return s.todos(ctx, `WHERE state=? AND data LIKE ? ESCAPE '\' ORDER BY done_at DESC, rowid DESC LIMIT ?`, string(state), likeWords(words), limit)
}

// EndedTodos is OverTodos for what is done and what is dropped together.
func (s *Store) EndedTodos(ctx context.Context, words string, limit int) ([]protocol.Todo, error) {
	return s.todos(ctx, `WHERE state IN ('done','dropped') AND data LIKE ? ESCAPE '\' ORDER BY done_at DESC, rowid DESC LIMIT ?`, likeWords(words), limit)
}

func likeWords(words string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(words) + "%"
}

// Todo is the one with id.
func (s *Store) Todo(ctx context.Context, id string) (protocol.Todo, error) {
	t, err := scanTodo(s.db.QueryRowContext(ctx, `SELECT data, version FROM todos WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNoTodo
	}
	if err != nil {
		return t, fmt.Errorf("read todo: %w", err)
	}
	return t, nil
}

// TodoOf is what task id is doing; ErrNoTodo when it is nothing on the board.
func (s *Store) TodoOf(ctx context.Context, task string) (protocol.Todo, error) {
	list, err := s.todos(ctx, `WHERE task_id=? ORDER BY state='doing' DESC, rowid DESC LIMIT 1`, task)
	if err != nil {
		return protocol.Todo{}, err
	}
	if len(list) == 0 {
		return protocol.Todo{}, ErrNoTodo
	}
	return list[0], nil
}

func (s *Store) AddTodo(ctx context.Context, t protocol.Todo) (protocol.Todo, error) {
	t.CreatedAt = s.stamp()
	t.UpdatedAt, t.Version = t.CreatedAt, 1
	data, err := json.Marshal(t)
	if err != nil {
		return t, fmt.Errorf("encode todo: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO todos (id, state, task_id, data, done_at, version) VALUES (?,?,?,?,?,1)`,
		t.ID, string(t.State), t.TaskID, string(data), t.DoneAt); err != nil {
		return t, fmt.Errorf("add todo: %w", err)
	}
	return t, nil
}

// ChangeTodo has change edit the one with id and stores it, all in one step, so that of two who take it at once one
// fails. version, unless 0, has to be what it is at. change has the only connection to the database: it must neither use
// that nor wait for a lock whose holder may.
func (s *Store) ChangeTodo(ctx context.Context, id string, version int64, change func(*protocol.Todo) error) (protocol.Todo, error) {
	return s.changeTodo(ctx, id, version, func(t *protocol.Todo) error {
		if t.Moving != nil {
			return ErrTodoMoving
		}
		return change(t)
	})
}

func (s *Store) changeTodo(ctx context.Context, id string, version int64, change func(*protocol.Todo) error) (protocol.Todo, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return protocol.Todo{}, fmt.Errorf("change todo: %w", err)
	}
	defer tx.Rollback()
	t, err := scanTodo(tx.QueryRowContext(ctx, `SELECT data, version FROM todos WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNoTodo
	}
	if err != nil {
		return t, fmt.Errorf("read todo: %w", err)
	}
	if version != 0 && version != t.Version {
		return t, ErrTodoMoved
	}
	was := t.Version
	if err := change(&t); err != nil {
		return t, err
	}
	t.UpdatedAt, t.Version = s.stamp(), was+1
	switch over := t.State == protocol.TodoDone || t.State == protocol.TodoDropped; {
	case !over:
		t.DoneAt = ""
	case t.DoneAt == "":
		t.DoneAt = t.UpdatedAt
	}
	data, err := json.Marshal(t)
	if err != nil {
		return t, fmt.Errorf("encode todo: %w", err)
	}
	res, err := tx.ExecContext(ctx, `UPDATE todos SET state=?, task_id=?, data=?, done_at=?, version=? WHERE id=? AND version=?`,
		string(t.State), t.TaskID, string(data), t.DoneAt, t.Version, id, was)
	if err != nil {
		return t, fmt.Errorf("change todo: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return t, ErrTodoMoved
	}
	if err := tx.Commit(); err != nil {
		return t, fmt.Errorf("change todo: %w", err)
	}
	return t, nil
}

func (s *Store) DeleteTodo(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM todos WHERE id=? AND json_extract(data, '$.moving') IS NULL`, id)
	if err != nil {
		return fmt.Errorf("delete todo: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return s.notMoving(ctx, id)
	}
	return nil
}

// AddTalk stores a question about a thing and returns it with its number.
func (s *Store) AddTalk(ctx context.Context, todo string, t protocol.TodoTalk) (protocol.TodoTalk, error) {
	t.At = s.stamp()
	data, err := json.Marshal(t)
	if err != nil {
		return t, fmt.Errorf("encode talk: %w", err)
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO todo_talk (todo_id, data) SELECT id, ? FROM todos WHERE id=?`, string(data), todo)
	if err != nil {
		return t, fmt.Errorf("add talk: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return t, ErrNoTodo
	}
	t.Seq, err = res.LastInsertId()
	return t, err
}

// SetTalk stores the answer to t.
func (s *Store) SetTalk(ctx context.Context, t protocol.TodoTalk) error {
	data, err := json.Marshal(t)
	if err != nil {
		return fmt.Errorf("encode talk: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE todo_talk SET data=? WHERE seq=?`, string(data), t.Seq); err != nil {
		return fmt.Errorf("store talk: %w", err)
	}
	return nil
}

// TodoTalks lists what was asked about a thing, oldest first.
func (s *Store) TodoTalks(ctx context.Context, todo string) ([]protocol.TodoTalk, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT seq, data FROM todo_talk WHERE todo_id=? ORDER BY seq`, todo)
	if err != nil {
		return nil, fmt.Errorf("list talk: %w", err)
	}
	defer rows.Close()
	out := []protocol.TodoTalk{}
	for rows.Next() {
		var t protocol.TodoTalk
		var data string
		var seq int64
		if err := rows.Scan(&seq, &data); err != nil {
			return nil, fmt.Errorf("scan talk: %w", err)
		}
		if err := json.Unmarshal([]byte(data), &t); err != nil {
			return nil, fmt.Errorf("decode talk: %w", err)
		}
		t.Seq = seq
		out = append(out, t)
	}
	return out, rows.Err()
}

// ForgetUnanswered gives up on questions whose answer a stop of riftd cut off.
func (s *Store) ForgetUnanswered(ctx context.Context, why string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE todo_talk SET data=json_set(data, '$.failed', json('true'), '$.answer', ?) WHERE coalesce(json_extract(data, '$.answer'), '')=''`, why); err != nil {
		return fmt.Errorf("give up on questions: %w", err)
	}
	return nil
}

// freeTodos takes a task that is about to be deleted from what it did: what was not over is to be done again, what was
// stays with what came of it.
func freeTodos(ctx context.Context, tx *sql.Tx, task string) error {
	rows, err := tx.QueryContext(ctx, `SELECT data, version FROM todos WHERE task_id=?`, task)
	if err != nil {
		return fmt.Errorf("free todos: %w", err)
	}
	defer rows.Close()
	var list []protocol.Todo
	for rows.Next() {
		t, err := scanTodo(rows)
		if err != nil {
			return err
		}
		list = append(list, t)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("free todos: %w", err)
	}
	for _, t := range list {
		if t.Title == "" {
			if err := tx.QueryRowContext(ctx, `SELECT title FROM tasks WHERE id=?`, task).Scan(&t.Title); err != nil {
				return fmt.Errorf("free todos: %w", err)
			}
		}
		if t.TaskID = ""; t.State == protocol.TodoDoing {
			t.State, t.Rested = protocol.TodoNext, false
		}
		if t.State != protocol.TodoDone && t.State != protocol.TodoDropped {
			t.Ready, t.Result = "", ""
		}
		data, err := json.Marshal(t)
		if err != nil {
			return fmt.Errorf("encode todo: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE todos SET state=?, task_id='', data=?, version=version+1 WHERE id=?`, string(t.State), string(data), t.ID); err != nil {
			return fmt.Errorf("free todos: %w", err)
		}
	}
	return nil
}

// TodosOf is all that task id does or did on the board.
func (s *Store) TodosOf(ctx context.Context, task string) ([]protocol.Todo, error) {
	return s.todos(ctx, `WHERE task_id=? ORDER BY rowid`, task)
}
