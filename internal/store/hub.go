package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"rift/internal/protocol"
)

// HubReport is word on work a task gave away, waiting to be told to it.
type HubReport struct {
	Seq  int64
	From protocol.MessageFrom
	Text string
}

// SetOwed notes that task id owes the one that gave it its work a report once it is done with it, from now on.
func (s *Store) SetOwed(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO hub_owed (task_id, since) VALUES (?, ?) ON CONFLICT (task_id) DO UPDATE SET since = CASE WHEN hub_owed.since='' THEN excluded.since ELSE hub_owed.since END`, id, s.stamp()); err != nil {
		return fmt.Errorf("note a report is owed: %w", err)
	}
	return nil
}

// Owes is whether task id owes a report.
func (s *Store) Owes(ctx context.Context, id string) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM hub_owed WHERE task_id=?`, id).Scan(&n); err != nil {
		return false, fmt.Errorf("look whether a report is owed: %w", err)
	}
	return n > 0, nil
}

// OwesSince is whether task id owes a report, and since when.
func (s *Store) OwesSince(ctx context.Context, id string) (string, bool, error) {
	var since string
	err := s.db.QueryRowContext(ctx, `SELECT since FROM hub_owed WHERE task_id=?`, id).Scan(&since)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("look whether a report is owed: %w", err)
	}
	return since, true, nil
}

// Owed lists the tasks that owe a report.
func (s *Store) Owed(ctx context.Context) ([]string, error) {
	return s.strings(ctx, `SELECT task_id FROM hub_owed ORDER BY task_id`)
}

// Report settles what from.TaskID owes with a report for parent, or keeps it owed from now on when more is set. ok is
// false, and nothing is written, when it owes none; a parent that is gone is told nothing.
func (s *Store) Report(ctx context.Context, parent string, from protocol.MessageFrom, text string, more bool) (ok bool, err error) {
	return s.report(ctx, from, more, func(tx *sql.Tx, sender string) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO hub_reports (parent_id, sender, text, created_at) SELECT id, ?, ?, ? FROM tasks WHERE id=?`,
			sender, text, s.stamp(), parent)
		return err
	})
}

// ReportAway is Report for a parent on another device: it is kept under id until that has taken it.
func (s *Store) ReportAway(ctx context.Context, id, device, parent string, from protocol.MessageFrom, text string, more bool) (ok bool, err error) {
	return s.report(ctx, from, more, func(tx *sql.Tx, sender string) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO hub_out (id, device_id, parent_id, sender, text, created_at) VALUES (?,?,?,?,?,?)`,
			id, device, parent, sender, text, s.stamp())
		return err
	})
}

func (s *Store) report(ctx context.Context, from protocol.MessageFrom, more bool, write func(tx *sql.Tx, sender string) error) (ok bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("report: %w", err)
	}
	defer tx.Rollback()
	var res sql.Result
	if more {
		res, err = tx.ExecContext(ctx, `UPDATE hub_owed SET since=? WHERE task_id=?`, s.stamp(), from.TaskID)
	} else {
		res, err = tx.ExecContext(ctx, `DELETE FROM hub_owed WHERE task_id=?`, from.TaskID)
	}
	if err != nil {
		return false, fmt.Errorf("report: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	sender, err := json.Marshal(from)
	if err != nil {
		return false, fmt.Errorf("report: %w", err)
	}
	if err := write(tx, string(sender)); err != nil {
		return false, fmt.Errorf("report: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("report: %w", err)
	}
	return true, nil
}

// Reports lists what is waiting to be told to parent, oldest first.
func (s *Store) Reports(ctx context.Context, parent string) ([]HubReport, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT seq, sender, text FROM hub_reports WHERE parent_id=? ORDER BY seq`, parent)
	if err != nil {
		return nil, fmt.Errorf("list reports: %w", err)
	}
	defer rows.Close()
	var out []HubReport
	for rows.Next() {
		var r HubReport
		var sender string
		if err := rows.Scan(&r.Seq, &sender, &r.Text); err != nil {
			return nil, fmt.Errorf("scan report: %w", err)
		}
		if err := json.Unmarshal([]byte(sender), &r.From); err != nil {
			return nil, fmt.Errorf("decode report: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReportedTo lists the tasks something is waiting to be told to.
func (s *Store) ReportedTo(ctx context.Context) ([]string, error) {
	return s.strings(ctx, `SELECT DISTINCT parent_id FROM hub_reports ORDER BY parent_id`)
}

// QueueReports turns the reports for parent up to seq last into one queued message, in one step: a stop in between
// neither loses nor repeats one.
func (s *Store) QueueReports(ctx context.Context, parent string, last int64, id, text string, from []protocol.MessageFrom) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("queue reports: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM hub_reports WHERE parent_id=? AND seq<=?`, parent, last); err != nil {
		return fmt.Errorf("queue reports: %w", err)
	}
	if err := enqueue(ctx, tx, parent, protocol.QueuedMessage{ID: id, Text: text, CreatedAt: s.stamp(), From: from}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("queue reports: %w", err)
	}
	return nil
}

// Card is what the agent of task id last said about its work; the zero card when it has said nothing.
func (s *Store) Card(ctx context.Context, id string) (protocol.TaskCard, error) {
	var c protocol.TaskCard
	var data string
	err := s.db.QueryRowContext(ctx, `SELECT data FROM task_cards WHERE task_id=?`, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return c, fmt.Errorf("read card: %w", err)
	}
	if err := json.Unmarshal([]byte(data), &c); err != nil {
		return c, fmt.Errorf("decode card: %w", err)
	}
	return c, nil
}

// SetCard stores the card of task id and returns it with the time.
func (s *Store) SetCard(ctx context.Context, id string, c protocol.TaskCard) (protocol.TaskCard, error) {
	c.UpdatedAt = s.stamp()
	data, err := json.Marshal(c)
	if err != nil {
		return c, fmt.Errorf("encode card: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO task_cards (task_id, data) VALUES (?,?) ON CONFLICT (task_id) DO UPDATE SET data=excluded.data`, id, string(data)); err != nil {
		return c, fmt.Errorf("store card: %w", err)
	}
	return c, nil
}

func (s *Store) strings(ctx context.Context, query string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list ids: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan id: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// MoveReports has what is waiting to be told to one task told to another instead, and what is still to come of work it
// gave to other devices.
func (s *Store) MoveReports(ctx context.Context, from, to string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE hub_reports SET parent_id=? WHERE parent_id=?`, to, from); err != nil {
		return fmt.Errorf("move reports: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE hub_away SET parent_id=? WHERE parent_id=?`, to, from); err != nil {
		return fmt.Errorf("move work given to other devices: %w", err)
	}
	return nil
}
