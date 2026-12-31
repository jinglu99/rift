package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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
// one answer. Those with nothing for the user in them do not count (decision 0290). Times are compared as such, as RFC3339Nano leaves out trailing zeros.
func (s *Store) unread(ctx context.Context, id, readTo string) (int, error) {
	read, _ := time.Parse(time.RFC3339Nano, readTo)
	// The newest first, so that only what is new is looked at however long the conversation is.
	rows, err := s.db.QueryContext(ctx, `SELECT json_extract(data, '$.type'), json_extract(data, '$.ts'), coalesce(json_extract(data, '$.text'), ''), coalesce(json_extract(data, '$.word'), '')
		FROM events WHERE task_id=? AND json_extract(data, '$.type') IN ('assistant_text', 'turn_done')
		AND coalesce(json_extract(data, '$.parent_tool_use_id'), '') = '' ORDER BY seq DESC`, id)
	if err != nil {
		return 0, fmt.Errorf("count unread: %w", err)
	}
	defer rows.Close()
	n, over, said, passing := 0, false, false, false
	for rows.Next() {
		var kind, ts, text, word string
		if err := rows.Scan(&kind, &ts, &text, &word); err != nil {
			return 0, fmt.Errorf("count unread: %w", err)
		}
		if at, err := time.Parse(time.RFC3339Nano, ts); err == nil && !at.After(read) {
			break
		}
		if protocol.EventType(kind) == protocol.EventAssistantText {
			said = said || strings.TrimSpace(text) != ""
			continue
		}
		if over && said && !passing {
			n++
		}
		over, said, passing = true, false, protocol.TurnWord(word) == protocol.WordProgress
	}
	if over && said && !passing {
		n++
	}
	return n, rows.Err()
}

// LastWord is how the last turn of task id that is over reaches the user.
func (s *Store) LastWord(ctx context.Context, id string) (protocol.TurnWord, error) {
	var word string
	err := s.db.QueryRowContext(ctx, `SELECT coalesce(json_extract(data, '$.word'), '') FROM events WHERE task_id=? AND json_extract(data, '$.type')='turn_done'
		AND coalesce(json_extract(data, '$.parent_tool_use_id'), '') = '' ORDER BY seq DESC LIMIT 1`, id).Scan(&word)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("read how a turn ended: %w", err)
	}
	return protocol.TurnWord(word), nil
}

// BackgroundTurns lists, oldest first, what began and ended of task id's own steps in the background, with what tells
// whether its agent heard of that: what it was told, what it said and did itself, and the ends of its turns. Only as much of
// each is read as that takes. It goes back to since, but at least to the last message; an empty since is all of it.
func (s *Store) BackgroundTurns(ctx context.Context, id, since string) ([]protocol.Event, error) {
	// The newest first, so that only what is new is looked at however long the conversation is.
	rows, err := s.db.QueryContext(ctx, `SELECT json_extract(data, '$.type'), json_extract(data, '$.ts'), coalesce(json_extract(data, '$.tool_use_id'), ''),
		coalesce(json_extract(data, '$.agent_task_id'), ''), coalesce(json_extract(data, '$.step_status'), ''), coalesce(json_extract(data, '$.background'), 0),
		coalesce(json_extract(data, '$.cut'), 0), CASE json_extract(data, '$.type') WHEN 'task_finished' THEN coalesce(json_extract(data, '$.text'), '') ELSE '' END
		FROM events WHERE task_id=? AND (json_extract(data, '$.type') IN ('user_message', 'assistant_text', 'thinking', 'tool_call', 'task_started', 'task_finished', 'turn_done')
			OR json_extract(data, '$.type')='rewound' AND json_extract(data, '$.rewind.conversation'))
		AND coalesce(json_extract(data, '$.parent_tool_use_id'), '') = '' ORDER BY seq DESC`, id)
	if err != nil {
		return nil, fmt.Errorf("list steps in the background: %w", err)
	}
	defer rows.Close()
	from, _ := time.Parse(time.RFC3339Nano, since)
	var out []protocol.Event
	told := false
	for rows.Next() {
		var ev protocol.Event
		if err := rows.Scan(&ev.Type, &ev.TS, &ev.ToolUseID, &ev.AgentTaskID, &ev.StepStatus, &ev.Background, &ev.Cut, &ev.Text); err != nil {
			return nil, fmt.Errorf("list steps in the background: %w", err)
		}
		if at, err := time.Parse(time.RFC3339Nano, ev.TS); err == nil && at.Before(from) && told {
			break
		}
		told = told || ev.Type == protocol.EventUserMessage
		if ev.Type != protocol.EventTaskStarted || ev.Background {
			out = append(out, ev)
		}
	}
	slices.Reverse(out)
	return out, rows.Err()
}

// StepCall is the call that began step toolUseID of task id; ErrNotFound when there is none.
func (s *Store) StepCall(ctx context.Context, id, toolUseID string) (protocol.Event, error) {
	var data string
	var ev protocol.Event
	err := s.db.QueryRowContext(ctx, `SELECT data FROM events WHERE task_id=? AND json_extract(data, '$.type')='tool_call' AND json_extract(data, '$.tool_use_id')=? ORDER BY seq DESC LIMIT 1`, id, toolUseID).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return ev, ErrNotFound
	}
	if err == nil {
		err = json.Unmarshal([]byte(data), &ev)
	}
	if err != nil {
		return ev, fmt.Errorf("read the call of a step: %w", err)
	}
	return ev, nil
}

// SinceAsked lists, oldest first, what task id was told, of what kind, since the user last had it do something, with what
// began and ended of its own steps in the background and the ends of its turns. Only as much of each is read as that takes.
func (s *Store) SinceAsked(ctx context.Context, id string) ([]protocol.Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT json_extract(data, '$.type'), coalesce(json_extract(data, '$.from[0].kind'), ''), coalesce(json_extract(data, '$.tool_use_id'), ''),
		coalesce(json_extract(data, '$.agent_task_id'), ''), coalesce(json_extract(data, '$.step_status'), ''), coalesce(json_extract(data, '$.cut'), 0)
		FROM events WHERE task_id=? AND (json_extract(data, '$.type') IN ('user_message', 'task_finished', 'turn_done')
			OR json_extract(data, '$.type')='task_started' AND json_extract(data, '$.background'))
		AND coalesce(json_extract(data, '$.parent_tool_use_id'), '') = '' ORDER BY seq DESC`, id)
	if err != nil {
		return nil, fmt.Errorf("list what was not asked for: %w", err)
	}
	defer rows.Close()
	var out []protocol.Event
	for rows.Next() {
		var ev protocol.Event
		var kind protocol.MessageKind
		if err := rows.Scan(&ev.Type, &kind, &ev.ToolUseID, &ev.AgentTaskID, &ev.StepStatus, &ev.Cut); err != nil {
			return nil, fmt.Errorf("list what was not asked for: %w", err)
		}
		if ev.Type == protocol.EventUserMessage {
			if kind == "" {
				break
			}
			ev.From = []protocol.MessageFrom{{Kind: kind}}
		}
		out = append(out, ev)
	}
	slices.Reverse(out)
	return out, rows.Err()
}
