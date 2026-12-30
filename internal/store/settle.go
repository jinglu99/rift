package store

import (
	"context"

	"rift/internal/protocol"
)

// BossTalk returns what tells in the conversation of a boss what the user was told and said: the messages, what the boss
// said, its calls of tool with what came of them, and what it took from the board, oldest first.
func (s *Store) BossTalk(ctx context.Context, taskID, tool string) ([]protocol.Event, error) {
	var out []protocol.Event
	err := s.eachEvent(ctx, `SELECT data FROM events WHERE task_id=?1 AND seq>?2
		AND (json_extract(data, '$.type') IN ('user_message', 'assistant_text', 'rewound', 'settled')
			AND coalesce(json_extract(data, '$.parent_tool_use_id'), '') = ''
		OR json_extract(data, '$.type') = 'tool_call' AND json_extract(data, '$.tool') = ?4
		OR json_extract(data, '$.type') = 'tool_result' AND json_extract(data, '$.tool_use_id') IN
			(SELECT json_extract(data, '$.tool_use_id') FROM events WHERE task_id=?1
				AND json_extract(data, '$.type') = 'tool_call' AND json_extract(data, '$.tool') = ?4))
		ORDER BY seq LIMIT ?3`, taskID, 0, -1, func(ev protocol.Event) { out = append(out, ev) }, tool)
	return out, err
}

// QueueBefore is what waited in the conversation of a task right before the event seq.
func (s *Store) QueueBefore(ctx context.Context, taskID string, seq int64) ([]protocol.QueuedMessage, error) {
	evs, err := s.events(ctx, `SELECT data FROM events WHERE task_id=? AND seq<? AND json_extract(data, '$.type') = 'queue'
		ORDER BY seq DESC LIMIT ?`, taskID, seq, 1)
	if err != nil || len(evs) == 0 {
		return nil, err
	}
	return evs[0].Queue, nil
}
