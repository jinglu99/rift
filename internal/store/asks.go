package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"rift/internal/protocol"
)

// Ask is a request for help from one boss to another (decision 0214). Out is one made here.
type Ask struct {
	ID  string
	Out bool
	// Category is that of the boss here, Other that of the other one.
	Category, Other string
	// TaskID is the conversation that asked, and DeviceID the device that is on, empty for this one.
	TaskID, DeviceID string
	// Title is how the other boss is called.
	Title string
	Open  bool
}

const askCols = `id, out, category, other, task_id, device_id, title, open`

func scanAsk(row interface{ Scan(...any) error }) (a Ask, err error) {
	err = row.Scan(&a.ID, &a.Out, &a.Category, &a.Other, &a.TaskID, &a.DeviceID, &a.Title, &a.Open)
	return a, err
}

// PutAsk notes a request; known is whether it was there already. With a report it is told to task parent at the same
// time.
func (s *Store) PutAsk(ctx context.Context, a Ask, parent string, from protocol.MessageFrom, text string) (known bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("note a request: %w", err)
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO boss_asks (`+askCols+`, created_at) VALUES (?,?,?,?,?,?,?,?,?)`,
		key(a.ID, a.Out), a.Out, a.Category, a.Other, a.TaskID, a.DeviceID, a.Title, a.Open, s.stamp())
	if err != nil {
		return false, fmt.Errorf("note a request: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return true, nil
	}
	if parent != "" {
		if err := s.tellIn(ctx, tx, parent, from, text); err != nil {
			return false, err
		}
	}
	return false, tx.Commit()
}

// key tells apart the two sides of a request between bosses that live on the same device.
func key(id string, out bool) string {
	if out {
		return id + ">"
	}
	return id + "<"
}

// Tell keeps word for task parent that nobody owed it.
func (s *Store) Tell(ctx context.Context, parent string, from protocol.MessageFrom, text string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("tell a task: %w", err)
	}
	defer tx.Rollback()
	if err := s.tellIn(ctx, tx, parent, from, text); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) tellIn(ctx context.Context, tx *sql.Tx, parent string, from protocol.MessageFrom, text string) error {
	sender, err := json.Marshal(from)
	if err != nil {
		return fmt.Errorf("tell of a request: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO hub_reports (parent_id, sender, text, created_at) SELECT id, ?, ?, ? FROM tasks WHERE id=?`, string(sender), text, s.stamp(), parent); err != nil {
		return fmt.Errorf("tell of a request: %w", err)
	}
	return nil
}

// Ask is the request with id as seen from the side that made it (out) or got it.
func (s *Store) Ask(ctx context.Context, id string, out bool) (a Ask, ok bool, err error) {
	a, err = scanAsk(s.db.QueryRowContext(ctx, `SELECT `+askCols+` FROM boss_asks WHERE id=?`, key(id, out)))
	if errors.Is(err, sql.ErrNoRows) {
		return a, false, nil
	}
	if err != nil {
		return a, false, fmt.Errorf("read a request: %w", err)
	}
	a.ID = id
	return a, true, nil
}

// OpenAsks lists those without an answer that a boss here made, or got.
func (s *Store) OpenAsks(ctx context.Context, category string, out bool) ([]Ask, error) {
	return s.asks(ctx, `WHERE open=1 AND category=? AND out=? ORDER BY rowid`, category, out)
}

// OldAsks lists those made here that nobody answered for keep.
func (s *Store) OldAsks(ctx context.Context, keep time.Duration) ([]Ask, error) {
	return s.asks(ctx, `WHERE open=1 AND out=1 AND created_at<? ORDER BY rowid`, s.now().Add(-keep).UTC().Format(time.RFC3339Nano))
}

func (s *Store) asks(ctx context.Context, where string, args ...any) ([]Ask, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+askCols+` FROM boss_asks `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("list requests: %w", err)
	}
	defer rows.Close()
	var out []Ask
	for rows.Next() {
		a, err := scanAsk(rows)
		if err != nil {
			return nil, fmt.Errorf("scan a request: %w", err)
		}
		a.ID = a.ID[:len(a.ID)-1]
		out = append(out, a)
	}
	return out, rows.Err()
}

// EndAsk closes a request and says whether it was open; with parent that task is told at the same time.
func (s *Store) EndAsk(ctx context.Context, id string, out bool, parent string, from protocol.MessageFrom, text string) (was bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("end a request: %w", err)
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE boss_asks SET open=0 WHERE id=? AND open=1`, key(id, out))
	if err != nil {
		return false, fmt.Errorf("end a request: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	if parent != "" {
		if err := s.tellIn(ctx, tx, parent, from, text); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}
