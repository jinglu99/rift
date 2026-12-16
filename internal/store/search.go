package store

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"rift/internal/protocol"
)

// searchable is what counts as the conversation: the user's messages and the main agent's answers,
// not commands, their output or a sub-agent's text (decision 0054).
func searchable(ev protocol.Event) bool {
	return (ev.Type == protocol.EventUserMessage || ev.Type == protocol.EventAssistantText) &&
		ev.ParentToolUseID == "" && ev.Text != ""
}

// likePattern matches q as a literal substring; an ESCAPE clause stops the trigram index from
// serving the query, so it is only added when q has a wildcard character to escape.
func likePattern(q string) (pattern, escape string) {
	if !strings.ContainsAny(q, `%_\`) {
		return "%" + q + "%", ""
	}
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(q) + "%", ` ESCAPE '\'`
}

// SearchTasks finds tasks whose title or conversation contains q, newest first; workdir "" means every project.
func (s *Store) SearchTasks(ctx context.Context, createdBy, q, workdir string, limit int) ([]protocol.TaskSearchHit, error) {
	pattern, esc := likePattern(q)
	cols := "t." + strings.ReplaceAll(taskCols, ", ", ", t.")
	rows, err := s.db.QueryContext(ctx, `SELECT `+cols+`, t.title LIKE ?1`+esc+`, coalesce(h.seq, 0), coalesce(h.text, ''), coalesce(h.n, 0)
		FROM tasks t LEFT JOIN (
			SELECT task_id, min(seq) AS seq, text, count(*) AS n FROM event_text WHERE text LIKE ?1`+esc+` GROUP BY task_id
		) h ON h.task_id = t.id
		WHERE (t.title LIKE ?1`+esc+` OR h.task_id IS NOT NULL) AND (?2 = '' OR t.workdir = ?2) AND t.created_by = ?4
		ORDER BY t.updated_at DESC, t.id LIMIT ?3`, pattern, workdir, limit, createdBy)
	if err != nil {
		return nil, fmt.Errorf("search tasks: %w", err)
	}
	defer rows.Close()
	out := []protocol.TaskSearchHit{}
	for rows.Next() {
		var h protocol.TaskSearchHit
		var text string
		t := &h.Task
		if err := rows.Scan(&t.ID, &t.Title, &t.Agent, &t.Workdir, &t.PermissionMode, &t.Status, &t.AgentSessionID,
			&t.Model, &t.CreatedAt, &t.UpdatedAt, &t.LastSeq, &t.LastError, &t.Archived, &t.PlanMode, &t.CreatedBy, &t.CreatedByName, &t.Chat,
			&t.AgentDeviceID, &t.ProviderID, &t.Effort, &t.ProfileID, &h.TitleMatch, &h.Seq, &text, &h.Matches); err != nil {
			return nil, fmt.Errorf("scan search hit: %w", err)
		}
		if text != "" {
			h.Snippet = snippet(text, q)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

const (
	snippetBefore = 30
	snippetLen    = 80
)

// snippet cuts the part of text around the first q, on one line, marking cuts with "…".
func snippet(text, q string) string {
	rs := []rune(strings.Join(strings.Fields(text), " "))
	at := index(rs, []rune(q))
	start := max(0, at-snippetBefore)
	end := min(len(rs), start+snippetLen)
	if end-start < snippetLen {
		start = max(0, end-snippetLen)
	}
	out := string(rs[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(rs) {
		out += "…"
	}
	return out
}

// index finds sub in rs ignoring case, rune by rune so positions stay rune offsets; -1 counts as 0.
func index(rs, sub []rune) int {
	if len(sub) == 0 {
		return 0
	}
	for i := 0; i+len(sub) <= len(rs); i++ {
		match := true
		for j, r := range sub {
			if unicode.ToLower(rs[i+j]) != unicode.ToLower(r) {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return 0
}
