package tasks

import (
	"context"
	"strings"
	"unicode/utf8"

	"rift/internal/protocol"
)

const (
	SearchDefaultLimit = 50
	SearchMaxLimit     = 100
	searchMaxQuery     = 200
)

// Search finds tasks whose title or conversation contains q; workdir "" searches every project, limit 0 means the default.
func (m *Manager) Search(ctx context.Context, by Creator, q, workdir string, limit int) ([]protocol.TaskSearchHit, error) {
	q = strings.TrimSpace(q)
	switch {
	case q == "":
		return nil, &UserError{"请输入要搜索的内容"}
	case utf8.RuneCountInString(q) > searchMaxQuery:
		return nil, &UserError{"搜索内容太长，最多 200 个字"}
	case limit < 0 || limit > SearchMaxLimit:
		return nil, &UserError{"limit 必须在 1 到 100 之间"}
	case limit == 0:
		limit = SearchDefaultLimit
	}
	return m.opt.Store.SearchTasks(ctx, by.UserID, q, workdir, limit)
}
