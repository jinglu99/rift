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
	searchMaxWorkdirs  = 100
)

// Search finds tasks whose title or conversation contains q, in the given projects and their worktrees or, without any,
// in every project; limit 0 means the default.
func (m *Manager) Search(ctx context.Context, by Creator, q string, workdirs []string, limit int) ([]protocol.TaskSearchHit, error) {
	q = strings.TrimSpace(q)
	switch {
	case q == "":
		return nil, &UserError{"请输入要搜索的内容"}
	case utf8.RuneCountInString(q) > searchMaxQuery:
		return nil, &UserError{"搜索内容太长，最多 200 个字"}
	case limit < 0 || limit > SearchMaxLimit:
		return nil, &UserError{"limit 必须在 1 到 100 之间"}
	case len(workdirs) > searchMaxWorkdirs:
		return nil, &UserError{"一次最多搜 100 个项目"}
	case limit == 0:
		limit = SearchDefaultLimit
	}
	return m.opt.Store.SearchTasks(ctx, by.UserID, q, workdirs, limit)
}
