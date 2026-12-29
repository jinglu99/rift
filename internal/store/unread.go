package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"rift/internal/protocol"
)

// SetRead records up to when the user has read task id and counts what came after, leaving updated_at alone so the task
// keeps its place.
func (s *Store) SetRead(ctx context.Context, id, readTo string) (protocol.Task, error) {
	n, err := s.unread(ctx, id, readTo)
	if err != nil {
		return protocol.Task{}, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE tasks SET read_to=?, unread=? WHERE id=?`, readTo, n, id)
	if err != nil {
		return protocol.Task{}, fmt.Errorf("mark task read: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return protocol.Task{}, ErrNotFound
	}
	return s.Task(ctx, id)
}

// unread is how many turns that are over had the agent say something after readTo: however much it says in one, that is
// one answer. Times are compared as such, as RFC3339Nano leaves out trailing zeros.
func (s *Store) unread(ctx context.Context, id, readTo string) (int, error) {
	read, _ := time.Parse(time.RFC3339Nano, readTo)
	// The newest first, so that only what is new is looked at however long the conversation is.
	rows, err := s.db.QueryContext(ctx, `SELECT json_extract(data, '$.type'), json_extract(data, '$.ts'), coalesce(json_extract(data, '$.text'), '')
		FROM events WHERE task_id=? AND json_extract(data, '$.type') IN ('assistant_text', 'turn_done')
		AND coalesce(json_extract(data, '$.parent_tool_use_id'), '') = '' ORDER BY seq DESC`, id)
	if err != nil {
		return 0, fmt.Errorf("count unread: %w", err)
	}
	defer rows.Close()
	n, over, said := 0, false, false
	for rows.Next() {
		var kind, ts, text string
		if err := rows.Scan(&kind, &ts, &text); err != nil {
			return 0, fmt.Errorf("count unread: %w", err)
		}
		if at, err := time.Parse(time.RFC3339Nano, ts); err == nil && !at.After(read) {
			break
		}
		if protocol.EventType(kind) == protocol.EventAssistantText {
			said = said || strings.TrimSpace(text) != ""
			continue
		}
		if over && said {
			n++
		}
		over, said = true, false
	}
	if over && said {
		n++
	}
	return n, rows.Err()
}
