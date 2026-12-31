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

// Away is work a task here gave to another device.
type Away struct {
	TaskID, ParentID, DeviceID, Title string
	// Busy is until the last word on it has come back, or that device says that it is over.
	Busy bool
}

// PutAway notes work given to another device. Word that it is over may have been faster.
func (s *Store) PutAway(ctx context.Context, a Away) error {
	if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO hub_away (task_id, parent_id, device_id, title, busy) VALUES (?,?,?,?,1)`,
		a.TaskID, a.ParentID, a.DeviceID, a.Title); err != nil {
		return fmt.Errorf("note work given to another device: %w", err)
	}
	return nil
}

// AwayBusy notes that a task on another device was given more to do.
func (s *Store) AwayBusy(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE hub_away SET busy=1 WHERE task_id=?`, id); err != nil {
		return fmt.Errorf("note work given to another device: %w", err)
	}
	return nil
}

// AwayRests notes that a task on another device is at rest although no word of that came.
func (s *Store) AwayRests(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE hub_away SET busy=0 WHERE task_id=?`, id); err != nil {
		return fmt.Errorf("note work on another device is over: %w", err)
	}
	return nil
}

// AwayTask is the note on one such task; ok is false when there is none.
func (s *Store) AwayTask(ctx context.Context, id string) (a Away, ok bool, err error) {
	list, err := s.away(ctx, `WHERE task_id=?`, id)
	if err != nil || len(list) == 0 {
		return a, false, err
	}
	return list[0], true, nil
}

// AwayOf lists the work a task gave to other devices.
func (s *Store) AwayOf(ctx context.Context, parent string) ([]Away, error) {
	return s.away(ctx, `WHERE parent_id=? ORDER BY rowid`, parent)
}

// AwayAtWork lists all such work whose end has not been heard of.
func (s *Store) AwayAtWork(ctx context.Context) ([]Away, error) {
	return s.away(ctx, `WHERE busy=1 ORDER BY rowid`)
}

func (s *Store) away(ctx context.Context, where string, args ...any) ([]Away, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT task_id, parent_id, device_id, title, busy FROM hub_away `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("list work given to other devices: %w", err)
	}
	defer rows.Close()
	var out []Away
	for rows.Next() {
		var a Away
		if err := rows.Scan(&a.TaskID, &a.ParentID, &a.DeviceID, &a.Title, &a.Busy); err != nil {
			return nil, fmt.Errorf("scan work given to another device: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Take keeps a report another device sent under id for giver, and returns who gets it: giver, or when that is gone whoever
// has the work now. It is empty when both are gone, or the report was taken before.
func (s *Store) Take(ctx context.Context, id, giver string, from protocol.MessageFrom, text string) (parent string, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("take report: %w", err)
	}
	defer tx.Rollback()
	var last string
	err = tx.QueryRowContext(ctx, `SELECT parent_id, last_report FROM hub_away WHERE task_id=? AND device_id=?`, from.TaskID, from.DeviceID).Scan(&parent, &last)
	switch {
	case err == nil && last == id:
		return "", nil
	case err == nil:
		if parent, err = there(ctx, tx, giver, parent); err != nil {
			return "", fmt.Errorf("take report: %w", err)
		}
	case errors.Is(err, sql.ErrNoRows):
		// The call that made it may have been cut off before its answer came.
		res, err := tx.ExecContext(ctx, `INSERT INTO hub_away (task_id, parent_id, device_id, title, busy) SELECT ?, id, ?, ?, 1 FROM tasks WHERE id=?`,
			from.TaskID, from.DeviceID, from.Title, giver)
		if err != nil {
			return "", fmt.Errorf("take report: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return "", nil
		}
		parent = giver
	default:
		return "", fmt.Errorf("take report: %w", err)
	}
	sender, err := json.Marshal(from)
	if err != nil {
		return "", fmt.Errorf("take report: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO hub_reports (parent_id, sender, text, created_at) VALUES (?,?,?,?)`, parent, string(sender), text, s.stamp()); err != nil {
		return "", fmt.Errorf("take report: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE hub_away SET busy=0, last_report=?, title=? WHERE task_id=?`, id, from.Title, from.TaskID); err != nil {
		return "", fmt.Errorf("take report: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("take report: %w", err)
	}
	return parent, nil
}

// TakeCut notes that work on another device was cut off, so that it does nothing for now, and returns who is to
// know, as Take does.
func (s *Store) TakeCut(ctx context.Context, id, giver string, from protocol.MessageFrom) (parent string, err error) {
	var last string
	err = s.db.QueryRowContext(ctx, `SELECT parent_id, last_report FROM hub_away WHERE task_id=? AND device_id=?`, from.TaskID, from.DeviceID).Scan(&parent, &last)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// The call that made it may have been cut off before its answer came.
		res, err := s.db.ExecContext(ctx, `INSERT INTO hub_away (task_id, parent_id, device_id, title, busy, last_report) SELECT ?, id, ?, ?, 0, ? FROM tasks WHERE id=?`,
			from.TaskID, from.DeviceID, from.Title, id, giver)
		if err != nil {
			return "", fmt.Errorf("note work that was cut off: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return "", nil
		}
		return giver, nil
	case err != nil:
		return "", fmt.Errorf("note work that was cut off: %w", err)
	case last == id:
		return "", nil
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE hub_away SET busy=0, last_report=? WHERE task_id=?`, id, from.TaskID); err != nil {
		return "", fmt.Errorf("note work that was cut off: %w", err)
	}
	if parent, err = there(ctx, s.db, giver, parent); err != nil {
		return "", fmt.Errorf("note work that was cut off: %w", err)
	}
	return parent, nil
}

type rower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// there is id if there is such a task, and else other.
func there(ctx context.Context, db rower, id, other string) (string, error) {
	var ok bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM tasks WHERE id=?)`, id).Scan(&ok); err != nil || !ok {
		return other, err
	}
	return id, nil
}

// Outgoing is a report to be sent to another device.
type Outgoing struct {
	DeviceID string
	protocol.HubReport
}

// Out lists what is to be sent to other devices, oldest first; what nobody took for keep is given up.
func (s *Store) Out(ctx context.Context, keep time.Duration) ([]Outgoing, error) {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM hub_out WHERE created_at<?`, s.now().Add(-keep).UTC().Format(time.RFC3339Nano)); err != nil {
		return nil, fmt.Errorf("give up reports: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, device_id, parent_id, sender, text FROM hub_out ORDER BY rowid`)
	if err != nil {
		return nil, fmt.Errorf("list reports to send: %w", err)
	}
	defer rows.Close()
	var out []Outgoing
	for rows.Next() {
		var o Outgoing
		var sender string
		if err := rows.Scan(&o.ID, &o.DeviceID, &o.ParentTaskID, &sender, &o.Text); err != nil {
			return nil, fmt.Errorf("scan report to send: %w", err)
		}
		if err := json.Unmarshal([]byte(sender), &o.From); err != nil {
			return nil, fmt.Errorf("decode report to send: %w", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// Sent drops a report the other device has taken.
func (s *Store) Sent(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM hub_out WHERE id=?`, id); err != nil {
		return fmt.Errorf("drop a sent report: %w", err)
	}
	return nil
}

// PassOn keeps a report that came for a task here, for the one on another device that took its place.
func (s *Store) PassOn(ctx context.Context, id, device, parent string, from protocol.MessageFrom, text string) error {
	sender, err := json.Marshal(from)
	if err != nil {
		return fmt.Errorf("pass on a report: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO hub_out (id, device_id, parent_id, sender, text, created_at) VALUES (?,?,?,?,?,?)`,
		id, device, parent, string(sender), text, s.stamp()); err != nil {
		return fmt.Errorf("pass on a report: %w", err)
	}
	return nil
}

// MoveReportsAway has what waits to be told to task from told to one on another device that took its place.
func (s *Store) MoveReportsAway(ctx context.Context, from, device, to string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("move reports: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO hub_out (id, device_id, parent_id, sender, text, created_at)
		SELECT 'm_' || ? || '_' || seq, ?, ?, sender, text, ? FROM hub_reports WHERE parent_id=? ORDER BY seq`, from, device, to, s.stamp(), from); err != nil {
		return fmt.Errorf("move reports: %w", err)
	}
	for _, q := range []string{`DELETE FROM hub_reports WHERE parent_id=?`, `DELETE FROM hub_away WHERE parent_id=?`} {
		if _, err := tx.ExecContext(ctx, q, from); err != nil {
			return fmt.Errorf("move reports: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("move reports: %w", err)
	}
	return nil
}

// Home has a report that waits for another device told to task here instead.
func (s *Store) Home(ctx context.Context, id, task string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("keep a report: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO hub_reports (parent_id, sender, text, created_at) SELECT ?, sender, text, created_at FROM hub_out WHERE id=?`, task, id); err != nil {
		return fmt.Errorf("keep a report: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM hub_out WHERE id=?`, id); err != nil {
		return fmt.Errorf("keep a report: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("keep a report: %w", err)
	}
	return nil
}
