package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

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

// mostShown is how many replies of a task are kept as shown: what is older is over by then.
const mostShown = 200

// AddShown notes that the replies which ended with the events seqs were on the user's screen as a whole. It is kept with
// the card of the task, which every Rift that can open this database has a place for.
func (s *Store) AddShown(ctx context.Context, id string, seqs []int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("note what was shown: %w", err)
	}
	defer tx.Rollback()
	was, err := shownOf(ctx, tx, id)
	if err != nil {
		return err
	}
	now := slices.Compact(slices.Sorted(slices.Values(append(was, seqs...))))
	if len(now) == len(was) {
		return nil
	}
	data, err := json.Marshal(now[max(0, len(now)-mostShown):])
	if err != nil {
		return fmt.Errorf("encode what was shown: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO task_cards (task_id, data) VALUES (?1, json_set('{}', '$.shown', json(?2)))
		ON CONFLICT (task_id) DO UPDATE SET data=json_set(data, '$.shown', json(?2))`, id, string(data)); err != nil {
		return fmt.Errorf("note what was shown: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("note what was shown: %w", err)
	}
	return nil
}

// Shown are the replies of a task that were on the user's screen as a whole.
func (s *Store) Shown(ctx context.Context, id string) ([]int64, error) { return shownOf(ctx, s.db, id) }

func shownOf(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id string) ([]int64, error) {
	var data sql.NullString
	err := q.QueryRowContext(ctx, `SELECT json_extract(data, '$.shown') FROM task_cards WHERE task_id=?`, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !data.Valid {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read what was shown: %w", err)
	}
	var out []int64
	if err := json.Unmarshal([]byte(data.String), &out); err != nil {
		return nil, fmt.Errorf("decode what was shown: %w", err)
	}
	return out, nil
}
