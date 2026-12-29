package store

import (
	"context"
	"encoding/json"
	"fmt"

	"rift/internal/protocol"
)

// Mentions are the messages, answers and tool results of a task's conversation with text in them, oldest first.
func (s *Store) Mentions(ctx context.Context, taskID, text string) ([]protocol.Event, error) {
	return s.mentions(ctx, taskID, text, `json_extract(data, '$.type') IN ('user_message', 'assistant_text', 'answer', 'tool_result')`)
}

// AskedOf are the events of a boss's conversation that tell what the user asked of a task or of a thing on the board, by
// its id, and what came of that, oldest first.
func (s *Store) AskedOf(ctx context.Context, taskID, id string) ([]protocol.Event, error) {
	return s.mentions(ctx, taskID, id, `(json_extract(data, '$.type') = 'asked'
		OR json_extract(data, '$.type') IN ('user_message', 'notice') AND json_extract(data, '$.from') IS NOT NULL)`)
}

func (s *Store) mentions(ctx context.Context, taskID, text, which string) ([]protocol.Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT data FROM events WHERE task_id=? AND instr(data, ?) AND `+which+` ORDER BY seq`, taskID, text)
	if err != nil {
		return nil, fmt.Errorf("look for a mention: %w", err)
	}
	defer rows.Close()
	var out []protocol.Event
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, fmt.Errorf("look for a mention: %w", err)
		}
		var ev protocol.Event
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return nil, fmt.Errorf("look for a mention: %w", err)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// AttachmentCount is how many files a task has been given.
func (s *Store) AttachmentCount(ctx context.Context, taskID string) (int, error) {
	n := 0
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM attachments WHERE task_id=?`, taskID).Scan(&n); err != nil {
		return 0, fmt.Errorf("count attachments: %w", err)
	}
	return n, nil
}
