package store

import (
	"context"
	"fmt"
)

// Stop is who last stopped a task, kept until it is given something to do again.
type Stop struct {
	// ByTask is the task whose agent did it and Title what that is called, Category being set for a boss; without
	// ByTask it was the user.
	ByTask, Title, Category string
	// Wanted means that whoever stopped it had more for it to do before it had come to rest.
	Wanted bool
}

func (s *Store) SetStop(ctx context.Context, taskID string, by Stop) error {
	if _, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO task_stops (task_id, by_task, title, category, wanted) VALUES (?,?,?,?,?)`,
		taskID, by.ByTask, by.Title, by.Category, by.Wanted); err != nil {
		return fmt.Errorf("note who stopped a task: %w", err)
	}
	return nil
}

func (s *Store) ClearStop(ctx context.Context, taskID string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM task_stops WHERE task_id=?`, taskID); err != nil {
		return fmt.Errorf("forget who stopped a task: %w", err)
	}
	return nil
}

// Stops are all of them by task.
func (s *Store) Stops(ctx context.Context) (map[string]Stop, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT task_id, by_task, title, category, wanted FROM task_stops`)
	if err != nil {
		return nil, fmt.Errorf("list who stopped tasks: %w", err)
	}
	defer rows.Close()
	out := map[string]Stop{}
	for rows.Next() {
		var id string
		var by Stop
		if err := rows.Scan(&id, &by.ByTask, &by.Title, &by.Category, &by.Wanted); err != nil {
			return nil, fmt.Errorf("scan who stopped a task: %w", err)
		}
		out[id] = by
	}
	return out, rows.Err()
}

// QueueShownPaused is whether the newest queue event of a task says that its queue is paused.
func (s *Store) QueueShownPaused(ctx context.Context, taskID string) (bool, error) {
	var paused bool
	err := s.db.QueryRowContext(ctx, `SELECT coalesce((SELECT json_extract(data, '$.queue_paused') FROM events
		WHERE task_id=? AND json_extract(data, '$.type') = 'queue' ORDER BY seq DESC LIMIT 1), 0)`, taskID).Scan(&paused)
	if err != nil {
		return false, fmt.Errorf("read how the queue is shown: %w", err)
	}
	return paused, nil
}
