package store

import (
	"context"
	"fmt"
	"regexp"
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

// SearchTasks finds tasks whose title or conversation contains q, newest first. With workdirs it looks only at tasks in
// one of them, or in a worktree of one of them; empty ones do not count.
func (s *Store) SearchTasks(ctx context.Context, createdBy, q string, workdirs []string, limit int) ([]protocol.TaskSearchHit, error) {
	pattern, esc := likePattern(q)
	args := []any{pattern, limit, createdBy}
	in := ""
	for _, dir := range workdirs {
		if dir == "" {
			continue // every task outside a worktree has an empty worktree_of, so this would match them all
		}
		args = append(args, dir)
		in += fmt.Sprintf(",?%d", len(args))
	}
	where := ""
	if in != "" {
		where = ` AND (t.workdir IN (` + in[1:] + `) OR t.worktree_of IN (` + in[1:] + `))`
	}
	cols := "t." + strings.ReplaceAll(taskCols, ", ", ", t.")
	rows, err := s.db.QueryContext(ctx, `SELECT `+cols+`, t.title LIKE ?1`+esc+`, coalesce(h.seq, 0), coalesce(h.text, ''), coalesce(h.n, 0)
		FROM tasks t LEFT JOIN (
			SELECT task_id, min(seq) AS seq, text, count(*) AS n FROM event_text WHERE text LIKE ?1`+esc+` GROUP BY task_id
		) h ON h.task_id = t.id
		WHERE (t.title LIKE ?1`+esc+` OR h.task_id IS NOT NULL)`+where+` AND t.created_by = ?3
		ORDER BY t.updated_at DESC, t.id LIMIT ?2`, args...)
	if err != nil {
		return nil, fmt.Errorf("search tasks: %w", err)
	}
	defer rows.Close()
	out := []protocol.TaskSearchHit{}
	for rows.Next() {
		var h protocol.TaskSearchHit
		var text string
		t := &h.Task
		if err := rows.Scan(append(taskFields(t), &h.TitleMatch, &h.Seq, &text, &h.Matches)...); err != nil {
			return nil, fmt.Errorf("scan search hit: %w", err)
		}
		if text != "" {
			said, pastes := protocol.SplitMessage(text)
			parts := append([]string{said}, pastes...)
			for _, quote := range protocol.Quotes(text) {
				parts = append(parts, quote.Text)
			}
			h.Snippet = snippet(withoutTasks(strings.Join(parts, "\n")), q)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

var (
	taskLink = regexp.MustCompile(`\[((?:[^\[\]\n]|\[[^\[\]\n]*\])*)\]\(\s*<?rift-task:[^)\n]*\)`)
	taskID   = regexp.MustCompile(`\s*[（(<]?rift-task:[\w-]*[)）>]?`)
)

// withoutTasks leaves of a heading that names its task only the words, as shared/bossreply.ts does where it is read
// (decision 0239). It goes before the cut, which could leave half a link.
func withoutTasks(text string) string {
	return taskID.ReplaceAllString(taskLink.ReplaceAllString(text, "$1"), "")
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
